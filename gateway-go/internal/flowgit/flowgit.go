// Package flowgit writes the published flows to the installation's Git repository
// (docs/specs/flow-git.md): plain Git over HTTPS with a token, through go-git (pure Go: the
// image needs no git program). It knows nothing of the catalog: it is handed the repository and
// the changes, in order, and answers the commit of each.
package flowgit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/osfs"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/go-git/go-git/v5/storage/memory"
)

// Remote is the repository and the branch the flows are written to.
type Remote struct {
	URL      string
	Branch   string
	Username string
	Token    string
	// CABundle is an authority to trust beside the system's (a server with a private CA)
	CABundle []byte
	// Folder and Writer: the installation that writes the folder (Apply). The folder holds a file
	// naming it; another installation's commits there are refused: two installations writing one
	// folder would remove each other's files
	Folder string
	Writer string
}

// WriterFile is the file that names the installation writing a folder.
const WriterFile = ".tabularia-writer"

// ErrNotOurs says the folder is written by another installation.
var ErrNotOurs = errors.New("the folder is written by another Tabularia installation")

func (r Remote) auth() transport.AuthMethod {
	if r.Token == "" || !strings.HasPrefix(r.URL, "http") {
		return nil
	}
	user := r.Username
	if user == "" {
		user = "git"
	}
	return &githttp.BasicAuth{Username: user, Password: r.Token}
}

func (r Remote) ref() plumbing.ReferenceName { return plumbing.NewBranchReferenceName(r.Branch) }

// Change is one commit to make.
type Change struct {
	Kind    string // write | remove | all
	Path    string // write, remove: the file
	OldPath string // write: where the flow's file was before (removed in the same commit)
	Content []byte // write: the file
	Folder  string // all: Tabularia's folder, made to hold exactly Files
	Files   map[string][]byte
	Message string
	Author  object.Signature
}

// ErrMoved says the branch moved while the commits were made: start again from its new tip.
var ErrMoved = errors.New("the branch moved on the server while the commits were made")

// Committer is who commits: Tabularia, on behalf of the author.
func Committer(at time.Time) object.Signature {
	return object.Signature{Name: "Tabularia", Email: "tabularia@localhost", When: at}
}

// Check connects and reads the branch: its commit, or empty when the repository or the branch
// has none yet (it is made by the first commit).
func Check(ctx context.Context, r Remote) (head string, err error) {
	rem := git.NewRemote(memory.NewStorage(), &config.RemoteConfig{Name: "origin", URLs: []string{r.URL}})
	refs, err := rem.ListContext(ctx, &git.ListOptions{Auth: r.auth(), CABundle: r.CABundle})
	if err != nil {
		if errors.Is(err, transport.ErrEmptyRemoteRepository) {
			return "", nil
		}
		return "", Explain(err)
	}
	for _, ref := range refs {
		if ref.Name() == r.ref() {
			return ref.Hash().String(), nil
		}
	}
	return "", nil
}

// Apply makes one commit per change, in order, on the branch's tip, and pushes them together. A
// change that changes nothing makes no commit: its commit is the tip it found. It answers each
// change's commit. ErrMoved when the push is refused because the branch moved meanwhile.
func Apply(ctx context.Context, r Remote, changes []Change, now time.Time) ([]string, error) {
	repo, fresh, done, err := open(ctx, r, true)
	if err != nil {
		return nil, err
	}
	defer done()
	wt, err := repo.Worktree()
	if err != nil {
		return nil, err
	}
	if r.Writer != "" {
		marker := path.Join(strings.Trim(r.Folder, "/"), WriterFile)
		if f, err := wt.Filesystem.Open(marker); err == nil {
			got, _ := io.ReadAll(f)
			f.Close()
			if strings.TrimSpace(string(got)) != r.Writer {
				return nil, fmt.Errorf("%w: the folder «%s» holds %s naming another one; choose another folder or branch, "+
					"or, if it is this installation (its key changed), remove that file in the repository", ErrNotOurs, r.Folder, WriterFile)
			}
		} else if os.IsNotExist(err) {
			// written with the first commit: the folder is this installation's from then on
			if err := write(wt, marker, []byte(r.Writer+"\n")); err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	}
	shas := make([]string, len(changes))
	head := ""
	if !fresh {
		h, err := repo.Head()
		if err != nil {
			return nil, err
		}
		head = h.Hash().String()
	}
	made := false
	for i, c := range changes {
		if err := apply(wt, c); err != nil {
			return nil, fmt.Errorf("change %d (%s %s): %w", i+1, c.Kind, c.Path+c.Folder, err)
		}
		st, err := wt.Status()
		if err != nil {
			return nil, err
		}
		if st.IsClean() {
			shas[i] = head
			continue
		}
		author := c.Author
		if author.Name == "" {
			author = Committer(now)
		}
		if author.When.IsZero() {
			author.When = now
		}
		committer := Committer(now)
		h, err := wt.Commit(c.Message, &git.CommitOptions{Author: &author, Committer: &committer, AllowEmptyCommits: false})
		if err != nil {
			return nil, err
		}
		head, shas[i], made = h.String(), h.String(), true
	}
	if !made {
		return shas, nil
	}
	spec := config.RefSpec(fmt.Sprintf("%s:%s", r.ref(), r.ref()))
	err = repo.PushContext(ctx, &git.PushOptions{RemoteName: "origin", RefSpecs: []config.RefSpec{spec}, Auth: r.auth(),
		CABundle: r.CABundle})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		if errors.Is(err, git.ErrNonFastForwardUpdate) || strings.Contains(err.Error(), "non-fast-forward") ||
			strings.Contains(err.Error(), "fetch first") {
			return nil, ErrMoved
		}
		return nil, Explain(err)
	}
	return shas, nil
}

// open clones the branch into a folder of its own under the temporary directory (on disk, not in
// memory: a repository shared with other projects may be large), removed by done; a repository
// with no commit, or without that branch, starts a new history on it. checkout: the files are
// written out too (to commit); without, only the objects are fetched (to read).
func open(ctx context.Context, r Remote, checkout bool) (*git.Repository, bool, func(), error) {
	dir, err := os.MkdirTemp("", "tabularia-git-*")
	if err != nil {
		return nil, false, func() {}, err
	}
	done := func() { _ = os.RemoveAll(dir) }
	storage := func(sub string) (*filesystem.Storage, billy.Filesystem) {
		_ = os.RemoveAll(path.Join(dir, sub))
		work := osfs.New(path.Join(dir, sub))
		dot, _ := work.Chroot(".git")
		return filesystem.NewStorage(dot, cache.NewObjectLRUDefault()), work
	}
	attempt := 0
	clone := func(depth int) (*git.Repository, error) {
		attempt++
		st, work := storage(fmt.Sprintf("r%d", attempt))
		return git.CloneContext(ctx, st, work, &git.CloneOptions{
			URL: r.URL, Auth: r.auth(), ReferenceName: r.ref(), SingleBranch: true, Tags: git.NoTags, Depth: depth,
			NoCheckout: !checkout, CABundle: r.CABundle})
	}
	// only the tip: the history stays on the server; a server that cannot give a shallow clone
	// gives the whole branch
	repo, err := clone(1)
	if err != nil && strings.Contains(err.Error(), "shallow") {
		repo, err = clone(0)
	}
	if err == nil {
		return repo, false, done, nil
	}
	missing := errors.Is(err, transport.ErrEmptyRemoteRepository) || errors.Is(err, plumbing.ErrReferenceNotFound) ||
		strings.Contains(err.Error(), "couldn't find remote ref")
	if !missing {
		done()
		return nil, false, func() {}, Explain(err)
	}
	st, work := storage("new")
	repo, err = git.Init(st, work)
	if err != nil {
		done()
		return nil, false, func() {}, err
	}
	if _, err := repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{r.URL}}); err != nil {
		done()
		return nil, false, func() {}, err
	}
	// the new history is on the branch asked, whatever the library's default name is
	if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, r.ref())); err != nil {
		done()
		return nil, false, func() {}, err
	}
	return repo, true, done, nil
}

func apply(wt *git.Worktree, c Change) error {
	fs := wt.Filesystem
	switch c.Kind {
	case "write":
		if c.OldPath != "" && c.OldPath != c.Path {
			if err := remove(wt, c.OldPath); err != nil {
				return err
			}
		}
		return write(wt, c.Path, c.Content)
	case "remove":
		return remove(wt, c.Path)
	case "all":
		folder := strings.Trim(c.Folder, "/")
		var present []string
		if err := walk(fs, folder, &present); err != nil {
			return err
		}
		for _, p := range present {
			if gopathBase(p) == WriterFile {
				continue // the folder's writer stays
			}
			if _, keep := c.Files[p]; !keep {
				if err := remove(wt, p); err != nil {
					return err
				}
			}
		}
		paths := make([]string, 0, len(c.Files))
		for p := range c.Files {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			if err := write(wt, p, c.Files[p]); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("no such change: %q", c.Kind)
}

func write(wt *git.Worktree, p string, content []byte) error {
	fs := wt.Filesystem
	if err := fs.MkdirAll(path.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := fs.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_, err = wt.Add(p)
	return err
}

func remove(wt *git.Worktree, p string) error {
	if _, err := wt.Filesystem.Stat(p); err != nil {
		if os.IsNotExist(err) {
			return nil // already gone
		}
		return err
	}
	_, err := wt.Remove(p)
	return err
}

// walk lists the files under a folder of the worktree.
func walk(fs billy.Filesystem, dir string, out *[]string) error {
	entries, err := fs.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		p := path.Join(dir, e.Name())
		if e.IsDir() {
			if err := walk(fs, p, out); err != nil {
				return err
			}
			continue
		}
		*out = append(*out, p)
	}
	return nil
}

// Read is the content of a file at the branch's tip (for the tests and the panel).
func Read(ctx context.Context, r Remote, p string) ([]byte, error) {
	repo, fresh, done, err := open(ctx, r, true)
	if err != nil {
		return nil, err
	}
	defer done()
	if fresh {
		return nil, nil
	}
	f, err := repo.Worktree()
	if err != nil {
		return nil, err
	}
	file, err := f.Filesystem.Open(p)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

// Explain turns what the server or the network answered into a sentence for the panel.
func Explain(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, transport.ErrAuthenticationRequired), errors.Is(err, transport.ErrAuthorizationFailed):
		return fmt.Errorf("the server refused the user name or the token: %w", err)
	case errors.Is(err, transport.ErrRepositoryNotFound):
		return fmt.Errorf("the server has no such repository, or the token cannot see it: %w", err)
	}
	return err
}

// File is a flow's file at the branch's tip: its Git hash and its content, or why its content
// cannot be read (too large, not text).
type File struct {
	Blob    string
	Content []byte
	Problem string
}

// Snapshot is what the branch holds under a folder at its tip (docs/specs/flow-git-follow.md).
type Snapshot struct {
	Commit  string
	Subject string // the tip commit's first line
	Files   map[string]File
}

// maxFollowedFile is the largest file read (an export file is at most 5 MB).
const maxFollowedFile = 5 << 20

// ErrNoFolder says the folder is not on the branch: never «no file» (that would send every flow
// that came from it to the trash).
var ErrNoFolder = errors.New("the folder is not on the branch")

// Files reads the files ending in suffix under folder at the branch's tip, without writing the
// branch's files out. A branch with no commit, or without the folder, is an error.
func Files(ctx context.Context, r Remote, folder, suffix string) (*Snapshot, error) {
	repo, fresh, done, err := open(ctx, r, false)
	if err != nil {
		return nil, err
	}
	defer done()
	if fresh {
		return nil, fmt.Errorf("the branch «%s» has no commit", r.Branch)
	}
	head, err := repo.Head()
	if err != nil {
		return nil, err
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return nil, err
	}
	snap := &Snapshot{Commit: commit.Hash.String(), Files: map[string]File{}}
	snap.Subject, _, _ = strings.Cut(strings.TrimSpace(commit.Message), "\n")
	snap.Subject = strings.ToValidUTF8(strings.ReplaceAll(snap.Subject, "\x00", ""), "?")
	tree, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	folder = strings.Trim(folder, "/")
	if folder != "" {
		if tree, err = tree.Tree(folder); err != nil {
			if errors.Is(err, object.ErrDirectoryNotFound) {
				return nil, ErrNoFolder
			}
			return nil, err
		}
	}
	err = tree.Files().ForEach(func(f *object.File) error {
		if !strings.HasSuffix(f.Name, suffix) || !f.Mode.IsFile() {
			return nil
		}
		p := f.Name
		if folder != "" {
			p = folder + "/" + f.Name
		}
		if f.Size > maxFollowedFile {
			snap.Files[p] = File{Blob: f.Hash.String(), Problem: "The file is larger than 5 MB: it is not a flow's file"}
			return nil
		}
		body, err := f.Contents()
		if err != nil {
			return err
		}
		if !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
			snap.Files[p] = File{Blob: f.Hash.String(), Problem: "The file is not UTF-8 text: it is not a flow's file"}
			return nil
		}
		snap.Files[p] = File{Blob: f.Hash.String(), Content: []byte(body)}
		return nil
	})
	return snap, err
}

func gopathBase(p string) string { return path.Base(p) }

package flowgit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
)

// The repositories of these tests are bare repositories in a temporary folder, reached through
// go-git's own server in this process (file://): no git program, no network.
func TestMain(m *testing.M) {
	client.InstallProtocol("file", server.NewClient(server.DefaultLoader))
	os.Exit(m.Run())
}

func bare(t *testing.T) Remote {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "flows.git")
	repo, err := git.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	// as a server's: its default branch is main
	if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, plumbing.NewBranchReferenceName("main"))); err != nil {
		t.Fatal(err)
	}
	return Remote{URL: "file://" + dir, Branch: "main"}
}

func log(t *testing.T, r Remote) []*object.Commit {
	t.Helper()
	repo, err := git.PlainOpen(r.URL[len("file://"):])
	if err != nil {
		t.Fatal(err)
	}
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(r.Branch), true)
	if err != nil {
		t.Fatal(err)
	}
	it, err := repo.Log(&git.LogOptions{From: ref.Hash()})
	if err != nil {
		t.Fatal(err)
	}
	var out []*object.Commit
	_ = it.ForEach(func(c *object.Commit) error { out = append(out, c); return nil })
	return out
}

var at = time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)

func ada() object.Signature { return object.Signature{Name: "Ada", Email: "ada@example.com", When: at} }

// An empty repository: the first commits make the branch; each change is its own commit, in
// order, with its author and message; a change that changes nothing makes none.
func TestCommitsAreMadeInOrderOnANewBranch(t *testing.T) {
	ctx := context.Background()
	r := bare(t)
	if head, from, err := Check(ctx, r); err != nil || head != "" || from != "" {
		t.Fatalf("an empty repository: %q %q %v", head, from, err)
	}
	shas, err := Apply(ctx, r, []Change{
		{Kind: "write", Path: "tabularia/Sales/orders.tabularia-flow.json", Content: []byte("{\"v\": 1}\n"), Message: "first", Author: ada()},
		{Kind: "write", Path: "tabularia/Sales/orders.tabularia-flow.json", Content: []byte("{\"v\": 2}\n"), Message: "second", Author: ada()},
		{Kind: "write", Path: "tabularia/Sales/orders.tabularia-flow.json", Content: []byte("{\"v\": 2}\n"), Message: "nothing", Author: ada()},
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	commits := log(t, r)
	if len(commits) != 2 || commits[0].Message != "second" || commits[1].Message != "first" ||
		commits[0].Author.Name != "Ada" || commits[0].Committer.Name != "Tabularia" {
		t.Fatalf("%v", commits)
	}
	if shas[0] != commits[1].Hash.String() || shas[1] != commits[0].Hash.String() || shas[2] != shas[1] {
		t.Fatalf("the commits answered: %v", shas)
	}
	if head, _, err := Check(ctx, r); err != nil || head != shas[1] {
		t.Fatalf("the branch: %q %v", head, err)
	}
	got, err := Read(ctx, r, "tabularia/Sales/orders.tabularia-flow.json")
	if err != nil || string(got) != "{\"v\": 2}\n" {
		t.Fatalf("%q %v", got, err)
	}
}

// A move removes the old file in the same commit; a removal removes; «every flow» leaves the
// folder holding exactly its files, and nothing outside the folder is touched.
func TestAMoveARemovalAndEveryFlow(t *testing.T) {
	ctx := context.Background()
	r := bare(t)
	_, err := Apply(ctx, r, []Change{
		{Kind: "write", Path: "README.md", Content: []byte("not Tabularia's\n"), Message: "readme"},
		{Kind: "write", Path: "tabularia/a.tabularia-flow.json", Content: []byte("a"), Message: "a"},
		{Kind: "write", Path: "tabularia/b.tabularia-flow.json", Content: []byte("b"), Message: "b"},
		{Kind: "write", Path: "tabularia/x/b.tabularia-flow.json", OldPath: "tabularia/b.tabularia-flow.json", Content: []byte("b"), Message: "move b"},
		{Kind: "remove", Path: "tabularia/a.tabularia-flow.json", Message: "remove a"},
		{Kind: "write", Path: "tabularia/stale.tabularia-flow.json", Content: []byte("old"), Message: "stale"},
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Read(ctx, r, "tabularia/b.tabularia-flow.json"); err == nil {
		t.Fatal("the moved file is still at its old path")
	}
	if _, err := Read(ctx, r, "tabularia/a.tabularia-flow.json"); err == nil {
		t.Fatal("the removed file is still there")
	}
	_, err = Apply(ctx, r, []Change{{Kind: "all", Folder: "tabularia", Message: "every flow",
		Files: map[string][]byte{"tabularia/x/b.tabularia-flow.json": []byte("b2"), "tabularia/c.tabularia-flow.json": []byte("c")}}}, at)
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"README.md": "not Tabularia's\n", "tabularia/x/b.tabularia-flow.json": "b2", "tabularia/c.tabularia-flow.json": "c"} {
		if got, err := Read(ctx, r, p); err != nil || string(got) != want {
			t.Errorf("%s: %q %v", p, got, err)
		}
	}
	if _, err := Read(ctx, r, "tabularia/stale.tabularia-flow.json"); err == nil {
		t.Fatal("a stale file is still in the folder")
	}
}

// Someone else pushed to the branch between the clone and the push: ErrMoved, and nothing of
// theirs is lost when the commits are made again on the new tip.
func TestABranchThatMovedIsSaid(t *testing.T) {
	ctx := context.Background()
	r := bare(t)
	if _, err := Apply(ctx, r, []Change{{Kind: "write", Path: "x", Content: []byte("1"), Message: "one"}}, at); err != nil {
		t.Fatal(err)
	}
	// a stale clone: made before someone else's commit
	stale, _, done, err := open(ctx, r, true)
	defer done()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, r, []Change{{Kind: "write", Path: "y", Content: []byte("theirs"), Message: "theirs"}}, at); err != nil {
		t.Fatal(err)
	}
	wt, _ := stale.Worktree()
	if err := apply(wt, Change{Kind: "write", Path: "z", Content: []byte("ours")}); err != nil {
		t.Fatal(err)
	}
	c := Committer(at)
	if _, err := wt.Commit("ours", &git.CommitOptions{Author: &c, Committer: &c}); err != nil {
		t.Fatal(err)
	}
	err = stale.PushContext(ctx, &git.PushOptions{RemoteName: "origin"})
	if err == nil || !errors.Is(err, git.ErrNonFastForwardUpdate) && !isMoved(err) {
		t.Fatalf("a stale push: %v", err)
	}
	// made again, on the tip
	if _, err := Apply(ctx, r, []Change{{Kind: "write", Path: "z", Content: []byte("ours"), Message: "ours"}}, at); err != nil {
		t.Fatal(err)
	}
	if got, _ := Read(ctx, r, "y"); string(got) != "theirs" {
		t.Fatal("their commit is lost")
	}
}

func isMoved(err error) bool {
	return strings.Contains(err.Error(), "non-fast-forward") || strings.Contains(err.Error(), "fetch first")
}

// A repository that is not there is said, and nothing is made.
func TestAnUnreachableRepositoryIsSaid(t *testing.T) {
	r := Remote{URL: "file://" + filepath.Join(t.TempDir(), "nothing.git"), Branch: "main"}
	if _, _, err := Check(context.Background(), r); err == nil {
		t.Fatal("a repository that is not there answers")
	}
}

func TestTwoInstallationsDoNotWriteOneFolder(t *testing.T) {
	ctx := context.Background()
	r := bare(t)
	r.Folder, r.Writer = "tabularia", "dev-one"
	if _, err := Apply(ctx, r, []Change{{Kind: "write", Path: "tabularia/F/a.json", Content: []byte("1"), Message: "one"}}, at); err != nil {
		t.Fatal(err)
	}
	if got, err := Read(ctx, r, "tabularia/"+WriterFile); err != nil || strings.TrimSpace(string(got)) != "dev-one" {
		t.Fatalf("the writer's file: %q %v", got, err)
	}
	// «every flow» keeps the writer's file
	if _, err := Apply(ctx, r, []Change{{Kind: "all", Folder: "tabularia", Files: map[string][]byte{"tabularia/F/b.json": []byte("2")},
		Message: "all"}}, at); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(ctx, r, "tabularia/"+WriterFile); err != nil {
		t.Fatal("«every flow» removed the writer's file")
	}
	other := r
	other.Writer = "staging"
	if _, err := Apply(ctx, other, []Change{{Kind: "write", Path: "tabularia/F/a.json", Content: []byte("x"), Message: "theirs"}}, at); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("another installation wrote the folder: %v", err)
	}
}

// A branch that is not in a repository with commits starts from its default branch: the two
// share their history, and a merge request between them can be made.
func TestANewBranchStartsFromTheDefaultOne(t *testing.T) {
	ctx := context.Background()
	r := bare(t)
	if _, err := Apply(ctx, r, []Change{{Kind: "write", Path: "README.md", Content: []byte("hello\n"), Message: "readme"}}, at); err != nil {
		t.Fatal(err)
	}
	main := log(t, r)
	dev := r
	dev.Branch = "dev"
	if head, from, err := Check(ctx, dev); err != nil || head != "" || from != "main" {
		t.Fatalf("a branch not there yet: %q %q %v", head, from, err)
	}
	if _, err := Apply(ctx, dev, []Change{{Kind: "write", Path: "tabularia/F/a.json", Content: []byte("1"), Message: "a"}}, at); err != nil {
		t.Fatal(err)
	}
	commits := log(t, dev)
	if len(commits) != 2 || commits[1].Hash != main[0].Hash {
		t.Fatalf("the new branch does not start from main: %v", commits)
	}
	if got, err := Read(ctx, dev, "README.md"); err != nil || string(got) != "hello\n" {
		t.Fatalf("the new branch does not hold main's files: %q %v", got, err)
	}
}

// The branch moved between the clone and the push, with a history longer than the clone holds
// (it is shallow): ErrMoved, not «object not found».
func TestABranchThatMovedUnderAShallowCloneIsSaid(t *testing.T) {
	ctx := context.Background()
	r := bare(t)
	for _, m := range []string{"one", "two", "three"} {
		if _, err := Apply(ctx, r, []Change{{Kind: "write", Path: m, Content: []byte(m), Message: m}}, at); err != nil {
			t.Fatal(err)
		}
	}
	stale, _, done, err := open(ctx, r, true)
	defer done()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, r, []Change{{Kind: "write", Path: "y", Content: []byte("theirs"), Message: "theirs"}}, at); err != nil {
		t.Fatal(err)
	}
	wt, _ := stale.Worktree()
	if err := apply(wt, Change{Kind: "write", Path: "z", Content: []byte("ours")}); err != nil {
		t.Fatal(err)
	}
	c := Committer(at)
	if _, err := wt.Commit("ours", &git.CommitOptions{Author: &c, Committer: &c}); err != nil {
		t.Fatal(err)
	}
	if err := push(ctx, stale, r); !errors.Is(err, ErrMoved) {
		t.Fatalf("a stale push from a shallow clone: %v", err)
	}
}

// A key rotated: the folder written under the old key's name is still this installation's; the
// committer is the one configured.
func TestAKeyRotatedKeepsItsFolder(t *testing.T) {
	ctx := context.Background()
	r := bare(t)
	r.Folder, r.Writer = "tabularia", "old-key"
	if _, err := Apply(ctx, r, []Change{{Kind: "write", Path: "tabularia/F/a.json", Content: []byte("1"), Message: "one"}}, at); err != nil {
		t.Fatal(err)
	}
	r.Writer, r.Also = "new-key", []string{"old-key"}
	r.CommitterName, r.CommitterEmail = "Flows bot", "flows-bot@example.com"
	if _, err := Apply(ctx, r, []Change{{Kind: "write", Path: "tabularia/F/a.json", Content: []byte("2"), Message: "two"}}, at); err != nil {
		t.Fatalf("the folder of the old key: %v", err)
	}
	if c := log(t, r)[0]; c.Committer.Name != "Flows bot" || c.Committer.Email != "flows-bot@example.com" {
		t.Fatalf("the committer: %v", c.Committer)
	}
}

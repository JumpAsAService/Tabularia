package api

// The semantic models, row rules (docs/specs/semantic-models.md, «Row rules», «Who can change the
// permissions decides who sees what»): who can write the datasource a row rule reads its permissions
// from, and whether any of them could not edit the model; and who the designer may ask «as». GET only;
// nothing here changes anything.

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

func init() {
	register("semantic_models_writers", func(d *Deps) []server.Route {
		route := func(pattern string, h func(*Deps, http.ResponseWriter, *http.Request, *auth.Principal)) server.Route {
			return server.Route{Method: http.MethodGet, Pattern: pattern, Handler: server.Authed(d.Auth, pattern,
				func(w http.ResponseWriter, r *http.Request, p *auth.Principal) { h(d, w, r, p) })}
		}
		return []server.Route{route("/semantic-models/{model_id}/rule-writers", ruleWriters),
			route("/semantic-models/{model_id}/ask-as", askAsCandidates)}
	})
}

// smWritersShown is how many holders of the right to write the answer names; the rest are counted.
const smWritersShown = 8

type semanticWriterPerson struct {
	ID       int64  `json:"id"`
	Email    string `json:"email"`
	FullName string `json:"full_name"`
}

type semanticWriterGroup struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type semanticWriterFolder struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// semanticWritersOut is who can write a permissions datasource. The names (People, Groups, Folder,
// WithoutEdit) are told only to whoever may manage the datasource's folder (Listed), as the folder's own
// sharing page is: to anyone else only OpenWider, the one fact the designer warns of, is said.
type semanticWritersOut struct {
	DatasourceID int64                  `json:"datasource_id"`
	Listed       bool                   `json:"listed"`
	Folder       *semanticWriterFolder  `json:"folder"`
	People       []semanticWriterPerson `json:"people"`
	Groups       []semanticWriterGroup  `json:"groups"`
	More         int                    `json:"more"`
	// OpenWider: someone who can write the permissions cannot edit the model
	OpenWider    bool                   `json:"open_wider"`
	WithoutEdit  []semanticWriterPerson `json:"without_edit"`
	WithoutCount int                    `json:"without_edit_count"`
}

// semanticEditors is who has EDIT (or more) on a folder, by a grant on it or on a folder above it: the
// people and groups the grants name, and every active person (an administrator left out, who may do
// everything anywhere) who has it through them, groups included.
type semanticEditors struct {
	direct    []semanticWriterPerson
	groups    []semanticWriterGroup
	effective map[int64]semanticWriterPerson
}

func semanticEditorsOf(ctx context.Context, d *Deps, c *perm.Checker, folder int64) (*semanticEditors, error) {
	parents, err := c.Parents(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := d.DB.Query(ctx, `SELECT user_id, group_id, capability FROM permissions WHERE project_id = ANY($1)`,
		perm.Ancestors(parents, folder))
	if err != nil {
		return nil, err
	}
	userIDs, groupIDs := []int64{}, []int64{}
	for rows.Next() {
		var uid, gid *int64
		var cp string
		if err := rows.Scan(&uid, &gid, &cp); err != nil {
			rows.Close()
			return nil, err
		}
		if !perm.Satisfies(perm.Capability(cp), perm.Edit) {
			continue
		}
		if uid != nil {
			userIDs = append(userIDs, *uid)
		}
		if gid != nil {
			groupIDs = append(groupIDs, *gid)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := &semanticEditors{direct: []semanticWriterPerson{}, groups: []semanticWriterGroup{}, effective: map[int64]semanticWriterPerson{}}
	// an active person who is no administrator (by the flag or by a group)
	const active = `u.is_active AND NOT u.is_superuser AND NOT EXISTS (SELECT 1 FROM user_groups ag JOIN groups g ON g.id = ag.group_id
		WHERE ag.user_id = u.id AND g.is_admin)`
	people, err := d.DB.Query(ctx, `SELECT u.id, u.email, u.full_name, u.id = ANY($1) FROM users u WHERE `+active+`
		AND (u.id = ANY($1) OR u.id IN (SELECT user_id FROM user_groups WHERE group_id = ANY($2))) ORDER BY u.email`, userIDs, groupIDs)
	if err != nil {
		return nil, err
	}
	for people.Next() {
		var p semanticWriterPerson
		var direct bool
		if err := people.Scan(&p.ID, &p.Email, &p.FullName, &direct); err != nil {
			people.Close()
			return nil, err
		}
		out.effective[p.ID] = p
		if direct {
			out.direct = append(out.direct, p)
		}
	}
	people.Close()
	if err := people.Err(); err != nil {
		return nil, err
	}
	grp, err := d.DB.Query(ctx, `SELECT id, name FROM groups WHERE id = ANY($1) AND NOT is_admin ORDER BY name`, groupIDs)
	if err != nil {
		return nil, err
	}
	for grp.Next() {
		var g semanticWriterGroup
		if err := grp.Scan(&g.ID, &g.Name); err != nil {
			grp.Close()
			return nil, err
		}
		out.groups = append(out.groups, g)
	}
	grp.Close()
	return out, grp.Err()
}

// ruleWriters is GET /semantic-models/{model_id}/rule-writers?datasource_id=: who can write the
// datasource (EDIT on its folder, granted there or above) and whether any of them lacks EDIT on the model.
// Needs EDIT on the model. The datasource must be one the caller reads (else 404, as any datasource they
// may not see); who the writers are is told only to whoever may manage its folder.
func ruleWriters(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok || !scEnsure(d, w, ctx, c, m.ProjectID, perm.Edit) {
		return
	}
	dsID, err := strconv.ParseInt(r.URL.Query().Get("datasource_id"), 10, 64)
	if err != nil || dsID < 1 {
		detail(w, http.StatusUnprocessableEntity, "datasource_id is the id of a datasource")
		return
	}
	var folder int64
	var folderName string
	err = d.DB.QueryRow(ctx, `SELECT p.id, p.name FROM datasources ds JOIN projects p ON p.id = ds.project_id WHERE ds.id = $1`, dsID).
		Scan(&folder, &folderName)
	if scNoRows(err) {
		detail(w, http.StatusNotFound, "No such datasource")
		return
	}
	if err != nil {
		fail(d, w, "semantic models: the permissions datasource", err)
		return
	}
	if may, err := c.Has(ctx, folder, perm.View); err != nil {
		fail(d, w, "semantic models: the permissions datasource", err)
		return
	} else if !may {
		detail(w, http.StatusNotFound, "No such datasource")
		return
	}
	writers, err := semanticEditorsOf(ctx, d, c, folder)
	if err != nil {
		fail(d, w, "semantic models: who writes the permissions", err)
		return
	}
	editors, err := semanticEditorsOf(ctx, d, c, m.ProjectID)
	if err != nil {
		fail(d, w, "semantic models: who edits the model", err)
		return
	}
	var without []semanticWriterPerson
	for id, person := range writers.effective {
		if _, ok := editors.effective[id]; !ok {
			without = append(without, person)
		}
	}
	sort.Slice(without, func(i, j int) bool { return without[i].Email < without[j].Email })
	out := semanticWritersOut{DatasourceID: dsID, People: []semanticWriterPerson{}, Groups: []semanticWriterGroup{},
		WithoutEdit: []semanticWriterPerson{}, OpenWider: len(without) > 0}
	manage, err := c.Has(ctx, folder, perm.Manage)
	if err != nil {
		fail(d, w, "semantic models: the permissions datasource", err)
		return
	}
	if manage {
		shown, err := shownEmail(ctx, c)
		if err != nil {
			fail(d, w, "semantic models: the e-mails", err)
			return
		}
		out.Listed = true
		out.Folder = &semanticWriterFolder{ID: folder, Name: folderName}
		out.WithoutCount = len(without)
		left := smWritersShown
		for _, g := range writers.groups {
			if left == 0 {
				out.More++
				continue
			}
			out.Groups = append(out.Groups, g)
			left--
		}
		for _, person := range writers.direct {
			if left == 0 {
				out.More++
				continue
			}
			person.Email = shown(person.Email)
			out.People = append(out.People, person)
			left--
		}
		for i, person := range without {
			if i >= 5 {
				break
			}
			person.Email = shown(person.Email)
			out.WithoutEdit = append(out.WithoutEdit, person)
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	server.JSON(w, http.StatusOK, out)
}

// smAskAsShown is how many people and groups the candidates of «ask as» name.
const smAskAsShown = 10

// semanticAskAsOut is who may be asked as, for a search.
type semanticAskAsOut struct {
	People []semanticWriterPerson `json:"people"`
	Groups []semanticWriterGroup  `json:"groups"`
}

// askAsCandidates is GET /semantic-models/{model_id}/ask-as?q=: the active people and the groups the designer
// may offer to ask a question as, found by what they are called (a part of the e-mail or the name; people only
// from two characters on, so that the route lists no directory; at most 10 of each). Needs EDIT on the model.
// A group named like an e-mail is not offered (it is never sent to the engine).
func askAsCandidates(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok || !scEnsure(d, w, ctx, c, m.ProjectID, perm.Edit) {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) > 100 {
		detail(w, http.StatusUnprocessableEntity, "The search is at most 100 characters")
		return
	}
	out := semanticAskAsOut{People: []semanticWriterPerson{}, Groups: []semanticWriterGroup{}}
	if utf8.RuneCountInString(q) >= 2 {
		shown, err := shownEmail(ctx, c)
		if err != nil {
			fail(d, w, "semantic models: the e-mails", err)
			return
		}
		rows, err := d.DB.Query(ctx, `SELECT id, email, full_name FROM users WHERE is_active AND NOT is_service
			AND (strpos(lower(email), lower($1)) > 0 OR strpos(lower(full_name), lower($1)) > 0) ORDER BY email LIMIT $2`, q, smAskAsShown)
		if err != nil {
			fail(d, w, "semantic models: the people", err)
			return
		}
		for rows.Next() {
			var person semanticWriterPerson
			if err := rows.Scan(&person.ID, &person.Email, &person.FullName); err != nil {
				rows.Close()
				fail(d, w, "semantic models: the people", err)
				return
			}
			person.Email = shown(person.Email)
			out.People = append(out.People, person)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			fail(d, w, "semantic models: the people", err)
			return
		}
	}
	rows, err := d.DB.Query(ctx, `SELECT id, name FROM groups WHERE strpos(name, '@') = 0 AND strpos(lower(name), lower($1)) > 0
		ORDER BY name LIMIT $2`, q, smAskAsShown)
	if err != nil {
		fail(d, w, "semantic models: the groups", err)
		return
	}
	for rows.Next() {
		var g semanticWriterGroup
		if err := rows.Scan(&g.ID, &g.Name); err != nil {
			rows.Close()
			fail(d, w, "semantic models: the groups", err)
			return
		}
		out.Groups = append(out.Groups, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		fail(d, w, "semantic models: the groups", err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	server.JSON(w, http.StatusOK, out)
}

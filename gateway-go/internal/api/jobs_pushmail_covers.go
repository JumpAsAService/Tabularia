package api

// The check of a scheduled send whose document reads a semantic model with row rules (docs/specs/semantic-model-consumers.md,
// «The check of a scheduled send»): the rows are the scheduler's, so every recipient must be entitled to every one of them.
// A recipient that is no active user of this installation is refused (a rule has nothing to say about someone it does not
// know); for the others the engine says, in one call, whether each covers the scheduler's rows. It answers verdicts and
// attributes, never a value, so what is said here names addresses and an attribute and nothing else.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// pushmailMaxCovered is how many recipients of a cell are checked against a model's rules.
const pushmailMaxCovered = 200

// coversMemo keeps, for the length of one run of a cell, what was said of each preparation of a model: the save-time check
// and the documents' own check of the same run do not ask the engine twice. It is keyed by what the check is about (the
// model, its version and the permissions it reads), so a version or a permissions table that changed between two reads is
// another key and is checked again. A run makes its own; nothing outlives it.
type coversMemo struct{ said map[string]string }

type coversMemoKey struct{}

func withCoversMemo(ctx context.Context) context.Context {
	return context.WithValue(ctx, coversMemoKey{}, &coversMemo{said: map[string]string{}})
}

func coversMemoOf(ctx context.Context) *coversMemo {
	m, _ := ctx.Value(coversMemoKey{}).(*coversMemo)
	return m
}

// coversInput is a model as one preparation of it reads it: the content of the version, the permissions it reads.
type coversInput struct {
	Model       *semanticmodels.Model
	Version     int64
	Content     string
	Permissions []any
	Definition  *semanticmodels.Definition
	Restricted  bool
}

func (in coversInput) key() string {
	perms, _ := json.Marshal(in.Permissions)
	return fmt.Sprintf("%d/%d/%s", in.Model.ID, in.Version, perms)
}

// pushmailGate is the gate of the resolver that reads the documents of a cell: a model with row rules is read only if the
// check of the recipients passes on the very preparation the read is made with.
func (d *Deps) pushmailGate(user *auth.User, cfg pyjson.Object) reports.RowRulesGate {
	return func(ctx context.Context, m *semanticmodels.Model, p *semanticmodels.Prepared) (string, error) {
		in := coversInput{Model: m, Content: p.Content, Permissions: p.Permissions, Definition: p.Definition, Restricted: p.Restricted}
		if p.Version != nil {
			in.Version = *p.Version
		}
		name := pushmailName(cfg)
		said, err := d.pushmailCovers(ctx, user, cfg, name, in)
		// the run's own words: the cell is named by the run already
		return strings.ReplaceAll(said, "pushmail «"+name+"»: ", ""), err
	}
}

// namedAddresses is at most five addresses and a count of the others.
func namedAddresses(v []string) string {
	if len(v) <= 5 {
		return strings.Join(v, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(v[:5], ", "), len(v)-5)
}

// pushmailCovers says why `user`'s send to the recipients of `cfg` may not read the model of `in` with its row rules, or
// "" when it may. It is checked again at every run, with the author's rights, so a change of permissions holds at the
// next send. The error is the gateway's own; whatever stops the engine from answering is said in the text.
func (d *Deps) pushmailCovers(ctx context.Context, user *auth.User, cfg pyjson.Object, name string, in coversInput) (string, error) {
	memo := coversMemoOf(ctx)
	if memo != nil {
		if said, done := memo.said[in.key()]; done {
			return said, nil
		}
	}
	said, err := d.pushmailCoversCheck(ctx, user, cfg, name, in)
	if err == nil && memo != nil {
		memo.said[in.key()] = said
	}
	return said, err
}

// pushmailPrepare is the model as the save-time check reads it: prepared for the scheduler as every read of it is. What
// cannot be prepared is said (it is no reason to fail the save with a 500).
func (d *Deps) pushmailPrepare(ctx context.Context, user *auth.User, rr reports.RuleRead) (coversInput, string, error) {
	c := perm.For(d.DB, user)
	m, err := reports.ReadableModel(ctx, d.DB, c, rr.ModelID)
	if err != nil {
		if said, ok := refusalText(err); ok {
			return coversInput{}, said, nil
		}
		return coversInput{}, reports.Text(err), nil
	}
	env := semanticmodels.Env{Q: d.DB, Reader: c,
		Publisher: func(ctx context.Context, m *semanticmodels.Model) (*perm.Checker, string, error) {
			return semanticPublisher(ctx, d, m)
		},
		Engine: func(ctx context.Context, def *semanticmodels.Definition) (string, error) {
			return d.semanticEngineName(ctx, c, def)
		}}
	prepared, err := semanticmodels.PrepareAsk(ctx, env, m, semanticmodels.Ask{Authority: c, Tables: true,
		Asker: func(*semanticmodels.Prepared) (map[string]any, error) {
			return map[string]any{"login": "", "email": "", "groups": []string{}}, nil
		}})
	if err != nil {
		if said, ok := refusalText(err); ok {
			return coversInput{}, said, nil
		}
		return coversInput{}, "", err
	}
	in := coversInput{Model: m, Content: prepared.Content, Permissions: prepared.Permissions, Definition: prepared.Definition, Restricted: prepared.Restricted}
	if prepared.Version != nil {
		in.Version = *prepared.Version
	}
	return in, "", nil
}

func (d *Deps) pushmailCoversCheck(ctx context.Context, user *auth.User, cfg pyjson.Object, name string, in coversInput) (string, error) {
	rr := reports.RuleRead{Model: in.Model.Name, ModelID: in.Model.ID}
	// the recipients, once each (an address is compared without case), those that are not addresses are told elsewhere
	var addresses []string
	seen := map[string]bool{}
	for _, a := range append(strippedList(cfg.Value("to")), strippedList(cfg.Value("cc"))...) {
		if k := strings.ToLower(a); pushmailEmail.MatchString(a) && !seen[k] {
			seen[k] = true
			addresses = append(addresses, a)
		}
	}
	if len(addresses) > pushmailMaxCovered {
		return fmt.Sprintf("pushmail «%s»: the model «%s» has row rules and this send has %d recipients: at most %d are checked",
			name, rr.Model, len(addresses), pushmailMaxCovered), nil
	}
	lower := make([]string, 0, len(addresses))
	for _, a := range addresses {
		lower = append(lower, strings.ToLower(a))
	}
	rows, err := d.DB.Query(ctx, `SELECT id, lower(email) FROM users WHERE lower(email) = ANY($1) AND is_active AND NOT is_service`, lower)
	if err != nil {
		return "", err
	}
	ids := map[string]int64{}
	several := map[string]bool{}
	for rows.Next() {
		var id int64
		var email string
		if err := rows.Scan(&id, &email); err != nil {
			rows.Close()
			return "", err
		}
		if _, twice := ids[email]; twice {
			several[email] = true // the index is case-sensitive: two people can bear one address, and the rows are of one of them
		}
		ids[email] = id
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	var sayings []string
	var outside, known, ambiguous []string
	var recipients []map[string]any
	for _, a := range addresses {
		if several[strings.ToLower(a)] {
			ambiguous = append(ambiguous, a)
			continue
		}
		id, ok := ids[strings.ToLower(a)]
		if !ok {
			outside = append(outside, a)
			continue
		}
		asker, err := semanticAskerOf(ctx, d, id, strings.ToLower(a))
		if err != nil {
			return "", err
		}
		known = append(known, a)
		recipients = append(recipients, asker)
	}
	if len(outside) > 0 {
		who := "is not a user"
		if len(outside) > 1 {
			who = "are not users"
		}
		sayings = append(sayings, fmt.Sprintf("pushmail «%s»: %s %s of this installation, and the model «%s» has row rules: it cannot be sent to them",
			name, namedAddresses(outside), who, rr.Model))
	}
	if len(ambiguous) > 0 {
		sayings = append(sayings, fmt.Sprintf("pushmail «%s»: %s matches more than one user of this installation, and the model «%s» has row rules: it cannot be sent to them",
			name, namedAddresses(ambiguous), rr.Model))
	}
	if len(recipients) > 0 {
		said, err := d.pushmailAsksCovers(ctx, user, name, rr, in, known, recipients)
		if err != nil {
			return "", err
		}
		sayings = append(sayings, said...)
	}
	return strings.Join(sayings, "; "), nil
}

// pushmailAsksCovers is the engine's one call for a model: for each recipient (a user) whether they cover the rows of
// `user`; what it says is the addresses that do not, by the attribute of the rule.
func (d *Deps) pushmailAsksCovers(ctx context.Context, user *auth.User, name string, rr reports.RuleRead, in coversInput, known []string,
	recipients []map[string]any) ([]string, error) {
	c := perm.For(d.DB, user)
	cannot := func(why string) []string {
		return []string{fmt.Sprintf("pushmail «%s»: the model «%s» has row rules and whether every recipient would see only their own rows could not be checked: %s",
			name, rr.Model, why)}
	}
	owner, err := semanticAsker(ctx, d, user)
	if err != nil {
		return nil, err
	}
	engineName, err := d.semanticEngineName(ctx, c, in.Definition)
	if err != nil {
		if said, ok := refusalText(err); ok {
			return cannot(said), nil
		}
		return nil, err
	}
	raw, err := d.semanticEngineCall(ctx, "/semantic/covers", map[string]any{"model": json.RawMessage(in.Content),
		"permissions": in.Permissions, "engine": engineName, "owner": owner, "recipients": recipients}, in.Restricted)
	if err != nil {
		if said, ok := refusalText(err); ok {
			return cannot(said), nil
		}
		return nil, err
	}
	var out struct {
		Recipients []struct {
			Covers bool   `json:"covers"`
			Rule   string `json:"rule"`
		} `json:"recipients"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Recipients) != len(known) {
		return nil, fmt.Errorf("the engine's covers of model %d: %v: %.200s", rr.ModelID, err, raw)
	}
	by := map[string][]string{}
	var order []string
	for i, r := range out.Recipients {
		if r.Covers {
			continue
		}
		if _, ok := by[r.Rule]; !ok {
			order = append(order, r.Rule)
		}
		by[r.Rule] = append(by[r.Rule], known[i])
	}
	sort.Strings(order)
	var sayings []string
	for _, attribute := range order {
		sayings = append(sayings, fmt.Sprintf("pushmail «%s»: %s would not see all the rows this send holds for «%s» (the model «%s» has row rules)",
			name, namedAddresses(by[attribute]), attribute, rr.Model))
	}
	return sayings, nil
}

// refusalText is what to say of an error that is a refusal (the model or the engine cannot be read now), in a definition's words.
func refusalText(err error) (string, bool) {
	var r *reports.Refusal
	if errors.As(semanticDatasetFailure(err), &r) {
		return reports.Text(r), true
	}
	return "", false
}

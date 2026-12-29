package iam

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// IAM's own size quotas (docs.aws.amazon.com/IAM/latest/UserGuide/reference_iam-quotas.html):
// "The size of each managed policy can't exceed 6,144 characters", "Role
// policy size can't exceed 10,240 characters" (all of a role's inline
// policies together), and "IAM doesn't count white space when calculating
// the size of a policy against these limits."
const (
	ManagedPolicyMaxChars = 6144
	RoleInlineMaxChars    = 10240
	// RoleManagedPoliciesDefault is the default "Managed policies per role"
	// quota (adjustable up to 25).
	RoleManagedPoliciesDefault = 20
)

// PolicySize is doc's size as IAM counts it: its JSON without whitespace.
// Checked live against IAM CreatePolicy: a document of 6,144 by this count
// is accepted, 6,145 is rejected (LimitExceeded). IAM Access Analyzer's
// size warning counts one character more; IAM itself is the reference.
func PolicySize(doc Document) int {
	data, err := json.Marshal(doc)
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range string(data) {
		switch r {
		case ' ', '\t', '\n', '\r':
		default:
			n++
		}
	}
	return n
}

// SplitPolicy divides doc into documents of at most maxChars each (see
// PolicySize), keeping every statement's Effect and Action/Resource pairing:
// a statement too large on its own is cut into several with part of its
// Action list (or, for a single action, part of its Resource list). The
// result grants exactly what doc grants. It fails only when one action on
// one resource is already over maxChars.
func SplitPolicy(doc Document, maxChars int) ([]Document, error) {
	if PolicySize(doc) <= maxChars {
		return []Document{doc}, nil
	}
	version := doc.Version

	var pieces []Statement
	var cut func(s Statement) error
	cut = func(s Statement) error {
		if PolicySize(Document{Version: version, Statements: []Statement{s}}) <= maxChars {
			pieces = append(pieces, s)
			return nil
		}
		switch {
		case len(s.Action) > 1:
			h := len(s.Action) / 2
			if err := cut(Statement{Effect: s.Effect, Action: s.Action[:h], Resource: s.Resource}); err != nil {
				return err
			}
			return cut(Statement{Effect: s.Effect, Action: s.Action[h:], Resource: s.Resource})
		case len(s.Resource) > 1:
			h := len(s.Resource) / 2
			if err := cut(Statement{Effect: s.Effect, Action: s.Action, Resource: s.Resource[:h]}); err != nil {
				return err
			}
			return cut(Statement{Effect: s.Effect, Action: s.Action, Resource: s.Resource[h:]})
		default:
			return i18n.Errorf("one statement (%v on %v) is over %d characters on its own", s.Action, []string(s.Resource), maxChars)
		}
	}
	for _, s := range doc.Statements {
		if err := cut(s); err != nil {
			return nil, err
		}
	}

	// First-fit decreasing: largest pieces first, each into the first
	// document it still fits in. Within a document, and across documents,
	// statements keep the unsplit policy's order.
	order := make([]int, len(pieces))
	sizes := make([]int, len(pieces))
	for i, st := range pieces {
		order[i] = i
		sizes[i] = PolicySize(Document{Version: version, Statements: []Statement{st}})
	}
	sort.SliceStable(order, func(a, b int) bool { return sizes[order[a]] > sizes[order[b]] })

	build := func(idxs []int) Document {
		sorted := append([]int(nil), idxs...)
		sort.Ints(sorted)
		d := Document{Version: version}
		for _, i := range sorted {
			d.Statements = append(d.Statements, pieces[i])
		}
		return d
	}
	var bins [][]int
	for _, i := range order {
		placed := false
		for b := range bins {
			trial := append(append([]int(nil), bins[b]...), i)
			if PolicySize(build(trial)) <= maxChars {
				bins[b] = trial
				placed = true
				break
			}
		}
		if !placed {
			bins = append(bins, []int{i})
		}
	}
	minIdx := func(idxs []int) int {
		m := idxs[0]
		for _, i := range idxs {
			if i < m {
				m = i
			}
		}
		return m
	}
	sort.SliceStable(bins, func(a, b int) bool { return minIdx(bins[a]) < minIdx(bins[b]) })

	out := make([]Document, len(bins))
	for b, bin := range bins {
		out[b] = build(bin)
	}
	return out, nil
}

// RenderSizeNote writes a warning when doc is over the managed-policy
// quota, saying how many managed policies --split would write.
func RenderSizeNote(w io.Writer, doc Document) {
	size := PolicySize(doc)
	if size <= ManagedPolicyMaxChars {
		return
	}
	fmt.Fprintf(w, "\n⚠  %s\n", i18n.T("Policy size: %d characters, not counting whitespace. AWS rejects a managed policy over %d, and all inline policies of one role together over %d.",
		size, ManagedPolicyMaxChars, RoleInlineMaxChars))
	parts, err := SplitPolicy(doc, ManagedPolicyMaxChars)
	if err != nil {
		fmt.Fprintf(w, "   %s\n", i18n.T("It can't be split into managed policies: %v.", err))
		return
	}
	fmt.Fprint(w, "   "+i18n.T("--split (with --output json -o <file>) writes it as %d managed policies that each fit, granting exactly the same.", len(parts)))
	if len(parts) > RoleManagedPoliciesDefault {
		fmt.Fprint(w, i18n.T(" That is more than the %d managed policies a role takes by default (the quota can be raised to 25).", RoleManagedPoliciesDefault))
	}
	fmt.Fprintln(w)
}

package iam

import (
	"encoding/json"
	"sort"
	"strings"
)

// Document is a minimal IAM policy document.
type Document struct {
	Version    string      `json:"Version"`
	Statements []Statement `json:"Statement"`
}

// Statement is a single IAM policy statement.
type Statement struct {
	Effect   string        `json:"Effect"`
	Action   []string      `json:"Action"`
	Resource resourceField `json:"Resource"`
}

// resourceField is an IAM statement's Resource element. IAM accepts either a
// bare string or an array; to keep the Free path's output byte-identical to
// the pre-ARN-scoping generator (a single `"Resource": "*"`), it marshals a
// one-element list as a string and a multi-element list as an array.
type resourceField []string

func (r resourceField) MarshalJSON() ([]byte, error) {
	if len(r) == 1 {
		return json.Marshal(r[0])
	}
	return json.Marshal([]string(r))
}

func (r *resourceField) UnmarshalJSON(data []byte) error {
	var one string
	if err := json.Unmarshal(data, &one); err == nil {
		*r = resourceField{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return err
	}
	*r = many
	return nil
}

func (r resourceField) isWildcard() bool {
	return len(r) == 1 && r[0] == "*"
}

// GroupedActions maps service name -> sorted list of IAM actions for that service.
type GroupedActions map[string][]string

// Build creates a single-statement, Resource:"*" IAM policy Document from a
// flat list of IAM action strings — the Free-tier output. Actions are
// deduplicated and sorted. ARN scoping (edition.IAMScoper) is the Roots upgrade.
func Build(actions []string) Document {
	return Document{
		Version: "2012-10-17",
		Statements: []Statement{
			{
				Effect:   "Allow",
				Action:   dedupeSorted(actions),
				Resource: resourceField{"*"},
			},
		},
	}
}

// ScopeNote records why one scanned instance couldn't be fully ARN-scoped
// (auto-generated name, computed identifier, an unbuilt resource type, …).
// Surfaced next to the policy — never inside the JSON, same rule as the
// privilege-escalation review — so the document stays attachable.
type ScopeNote struct {
	Type string `json:"Type"`
	Name string `json:"Name"`
	Text string `json:"Text"`
}

func dedupeSorted(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// GroupByService groups a flat list of IAM actions by their service prefix.
// e.g. "s3:GetBucketLocation" -> service "S3".
func GroupByService(actions []string) GroupedActions {
	grouped := make(GroupedActions)
	for _, action := range actions {
		parts := strings.SplitN(action, ":", 2)
		if len(parts) != 2 {
			grouped["unknown"] = append(grouped["unknown"], action)
			continue
		}
		svc := strings.ToUpper(parts[0])
		grouped[svc] = append(grouped[svc], action)
	}
	for svc := range grouped {
		sort.Strings(grouped[svc])
	}
	return grouped
}

// SortedServices returns service names from a GroupedActions map in sorted order.
func SortedServices(grouped GroupedActions) []string {
	svcs := make([]string, 0, len(grouped))
	for svc := range grouped {
		svcs = append(svcs, svc)
	}
	sort.Strings(svcs)
	return svcs
}

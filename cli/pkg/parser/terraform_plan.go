package parser

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
)

// This file reads a plan made elsewhere: the JSON that `terraform show
// -json <planfile>` (or `tofu show -json`) prints, as Atlantis, Spacelift
// or a CI step with its own credentials already have it. It is the same
// document the CLI reads after planning a directory itself (see
// loadTerraformInfrastructureKeepingPlan), so it goes through the same
// buildTerraformInfrastructure.

// errSavedPlanFile is returned for the binary plan file `terraform plan
// -out` writes (a zip archive), which only the binary that wrote it can
// read.
var errSavedPlanFile = i18n.Errorf("this is a saved plan file, which only Terraform/OpenTofu can read: pass the JSON that `terraform show -json <planfile>` (or `tofu show -json <planfile>`) prints")

// pipeReads keeps what was read from an input that can be read only once
// (a pipe: /dev/stdin, /dev/fd/N from process substitution), so detecting
// a plan JSON and then loading both sides of its diff read the same bytes.
var (
	pipeReadsMu sync.Mutex
	pipeReads   = map[string][]byte{}
)

// readInput is os.ReadFile, except that standard input, a file
// descriptor path or anything else that is not a regular file is read
// once and its bytes kept for the next read in this process. /dev/stdin
// and /dev/fd/N are kept whatever they point to: redirected from a file
// (`< plan.json`), macOS reports a regular file whose offset is shared, so
// a second read would start at the end.
func readInput(path string) ([]byte, error) {
	if !isDescriptorPath(path) {
		if info, err := os.Stat(path); err != nil || info.Mode().IsRegular() {
			return os.ReadFile(path)
		}
	}
	pipeReadsMu.Lock()
	defer pipeReadsMu.Unlock()
	if data, ok := pipeReads[path]; ok {
		return data, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	pipeReads[path] = data
	return data, nil
}

func isDescriptorPath(path string) bool {
	return path == "/dev/stdin" || strings.HasPrefix(path, "/dev/fd/") || strings.HasPrefix(path, "/proc/self/fd/")
}

// zipMagic starts every zip archive, and so every saved plan file.
var zipMagic = []byte("PK\x03\x04")

// planProbe is the part of a plan JSON that tells it apart from every other
// JSON input: a state file has terraform_version too, but never
// planned_values.
type planProbe struct {
	TerraformVersion json.RawMessage `json:"terraform_version"`
	PlannedValues    json.RawMessage `json:"planned_values"`
	Errored          bool            `json:"errored"`
}

// terraformPlanPayload returns the plan JSON in data, or false when data is
// not one. Text before the JSON is skipped: Atlantis writes the plan JSON
// to $SHOWFILE together with whatever Terraform printed on stderr, so a CLI
// warning can come first (measured: 15 lines of warnings before the "{").
// The JSON then starts at the first line that begins with "{" and decodes
// as a plan. Anything after the JSON object is ignored for the same reason.
func terraformPlanPayload(data []byte) ([]byte, planProbe, bool) {
	trimmed := bytes.TrimLeft(data, " \t\r\n\uFEFF")
	if len(trimmed) == 0 {
		return nil, planProbe{}, false
	}
	// Candidates: the start of the data, then every line that begins with
	// "{" (a JSON log line, TF_LOG=json, can come before the plan too).
	start := len(data) - len(trimmed)
	for {
		if data[start] == '{' {
			if raw, probe, ok := decodePlanAt(data[start:]); ok {
				return raw, probe, true
			}
		}
		i := bytes.Index(data[start+1:], []byte("\n{"))
		if i < 0 {
			return nil, planProbe{}, false
		}
		start += 1 + i + 1
	}
}

// decodePlanAt decodes the JSON value at the start of data, and reports
// whether it is a plan JSON. Anything after it is ignored.
func decodePlanAt(data []byte) ([]byte, planProbe, bool) {
	var raw json.RawMessage
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&raw); err != nil {
		return nil, planProbe{}, false
	}
	var probe planProbe
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, planProbe{}, false
	}
	if probe.TerraformVersion == nil || probe.PlannedValues == nil {
		return nil, planProbe{}, false
	}
	return raw, probe, true
}

// IsTerraformPlanJSON reports whether path holds a Terraform/OpenTofu plan
// JSON (the output of `terraform show -json <planfile>`).
func IsTerraformPlanJSON(path string) bool {
	data, err := readInput(path)
	if err != nil {
		return false
	}
	_, _, ok := terraformPlanPayload(data)
	return ok
}

// loadTerraformPlanBytes builds the infrastructure a plan JSON will leave
// behind (its planned_values).
// sourceDirs are the folders whose .tf may be what the plan was made
// from (planJSONSourceDirs), read only where they agree with it.
func loadTerraformPlanBytes(payload []byte, probe planProbe, sourceDirs []string, writtenAt time.Time) (model.Infrastructure, error) {
	if probe.Errored {
		return model.Infrastructure{}, errErroredPlan
	}
	var show terraformShow
	if err := json.Unmarshal(payload, &show); err != nil {
		return model.Infrastructure{}, i18n.Errorf("parse terraform json: %w", err)
	}
	show.planSourceDirs, show.planWrittenAt = sourceDirs, writtenAt
	built, err := buildTerraformInfrastructureFromShow(withUntouchedResources(show))
	if err != nil {
		return model.Infrastructure{}, err
	}
	return finalizeInfrastructure(built)
}

// withUntouchedResources completes a plan that leaves deployed resources
// out (-target, deferred actions): its planned_values hold only what the
// plan covers, so every other deployed resource would look removed. Those
// are the prior_state resources in neither planned_values nor
// resource_changes (a complete plan has none; Terraform also marks such a
// plan "complete": false, OpenTofu 1.13 doesn't). They are added from
// prior_state, as they are deployed, which is what applying the plan
// leaves of them. Like on the baseline side, they stay off the new
// configuration's reference graph and are matched on their values.
func withUntouchedResources(show terraformShow) terraformShow {
	touched := map[string]bool{}
	for _, rc := range show.ResourceChanges {
		touched[rc.Address] = true
	}
	collectAddresses(show.PlannedValues.RootModule, touched)
	untouched := managedOnly(show.PriorState.Values.RootModule, touched)
	if untouched == nil {
		return show
	}
	out := show
	root := terraformModule{}
	if show.PlannedValues.RootModule != nil {
		root = *show.PlannedValues.RootModule
	}
	merged := mergeModules(root, *untouched)
	// In prior_state's order, which the baseline keeps: count/for_each
	// instances are paired by position (their keys are not part of the
	// name), so web[0] appended after a planned web[1] would be compared
	// with the wrong instance.
	priorPos := map[string]int{}
	forEachResource(show.PriorState.Values.RootModule, func(r terraformResource) { priorPos[r.Address] = len(priorPos) })
	sortLikePrior(&merged, priorPos)
	out.PlannedValues.RootModule = &merged
	out.Configuration.RootModule = configWithout(show.Configuration.RootModule, "", untouchedBlocks(show))
	return out
}

// touchedBlocks is the set of resource block addresses (instance keys
// dropped: "module.a.aws_instance.web", as the configuration names them)
// with at least one instance in the plan's changes or planned values.
func touchedBlocks(show terraformShow) map[string]bool {
	out := map[string]bool{}
	for _, rc := range show.ResourceChanges {
		out[blockAddress(rc.Address)] = true
	}
	forEachResource(show.PlannedValues.RootModule, func(r terraformResource) { out[blockAddress(r.Address)] = true })
	return out
}

// untouchedBlocks is the set of prior-state resource blocks the plan leaves
// out entirely (-target): the configuration graph is the new one, so they
// are matched on their values instead, on both sides. A block with one
// instance in the plan keeps the graph, for that instance's sake.
func untouchedBlocks(show terraformShow) map[string]bool {
	touched := touchedBlocks(show)
	out := map[string]bool{}
	forEachResource(show.PriorState.Values.RootModule, func(r terraformResource) {
		// Data sources are never in planned_values or resource_changes
		// (only read on a refresh), yet their configuration is what an
		// ECS service's task definition lookup reads: they keep it.
		if r.Mode != "" && r.Mode != "managed" {
			return
		}
		if block := blockAddress(r.Address); !touched[block] {
			out[block] = true
		}
	})
	return out
}

func blockAddress(address string) string { return stripAllIndexes(address) }

func collectAddresses(module *terraformModule, out map[string]bool) {
	forEachResource(module, func(r terraformResource) { out[r.Address] = true })
}

func forEachResource(module *terraformModule, fn func(terraformResource)) {
	if module == nil {
		return
	}
	for _, r := range module.Resources {
		fn(r)
	}
	for i := range module.ChildModules {
		forEachResource(&module.ChildModules[i], fn)
	}
}

// sortLikePrior orders each module's resources by their position in
// prior_state; resources not in it (new ones) go last, in their order.
func sortLikePrior(module *terraformModule, priorPos map[string]int) {
	key := func(i int, r terraformResource) int {
		if p, ok := priorPos[r.Address]; ok {
			return p
		}
		return len(priorPos) + i
	}
	keys := make(map[string]int, len(module.Resources))
	for i, r := range module.Resources {
		keys[r.Address] = key(i, r)
	}
	sort.SliceStable(module.Resources, func(i, j int) bool {
		return keys[module.Resources[i].Address] < keys[module.Resources[j].Address]
	})
	for i := range module.ChildModules {
		sortLikePrior(&module.ChildModules[i], priorPos)
	}
}

// mergeModules adds src's resources and child modules to a copy of dst,
// matching child modules by address.
func mergeModules(dst, src terraformModule) terraformModule {
	out := dst
	out.Resources = append(append([]terraformResource(nil), dst.Resources...), src.Resources...)
	out.ChildModules = append([]terraformModule(nil), dst.ChildModules...)
	for _, child := range src.ChildModules {
		found := false
		for i := range out.ChildModules {
			if out.ChildModules[i].Address == child.Address {
				out.ChildModules[i] = mergeModules(out.ChildModules[i], child)
				found = true
				break
			}
		}
		if !found {
			out.ChildModules = append(out.ChildModules, child)
		}
	}
	return out
}

var errErroredPlan = i18n.Errorf("this plan ended with an error (\"errored\": true), so it is incomplete: fix the plan and price it again")

// LoadTerraformPlanBaseline builds what is deployed before the plan in path
// is applied: the managed resources of its prior_state, the state Terraform
// planned against (refreshed, when the plan ran with credentials). With no
// prior state (a first apply) or nothing priceable in it, the error wraps
// ErrNoSupportedResources: the caller treats that as $0.
//
// A resource's region comes from its own values where they carry one (an
// ARN, an availability zone), as for a state file, so a resource the plan
// moves to another region is priced in its old region here; only one with
// no region of its own falls back to the plan's provider configuration,
// which is the new one.
func LoadTerraformPlanBaseline(path string) (model.Infrastructure, error) {
	data, err := readInput(path)
	if err != nil {
		return model.Infrastructure{}, i18n.Errorf("read plan file: %w", err)
	}
	payload, probe, ok := terraformPlanPayload(data)
	if !ok {
		return model.Infrastructure{}, i18n.Errorf("%s is not a Terraform/OpenTofu plan JSON (the output of `terraform show -json <planfile>`)", path)
	}
	if probe.Errored {
		return model.Infrastructure{}, errErroredPlan
	}
	var show terraformShow
	if err := json.Unmarshal(payload, &show); err != nil {
		return model.Infrastructure{}, i18n.Errorf("parse terraform json: %w", err)
	}

	// The same build as the plan's own side, on a copy whose planned_values
	// are the prior state: every cross-resource pass (ECS task sizes, ASG
	// launch templates, RDS proxies...) then treats an unchanged resource
	// the same on both sides, so it never shows a difference that isn't in
	// the plan. Data sources are left out (they cost nothing), and so is a
	// resource the plan forgets (a `removed` block with destroy = false):
	// it stays deployed and billed, only no longer managed here, so having
	// it on the base side alone would show a saving that never happens.
	// An imported resource needs nothing: Terraform and OpenTofu both put
	// it in prior_state already, so it is on both sides at the same cost.
	prior := show
	prior.PlannedValues.RootModule = managedOnly(show.PriorState.Values.RootModule, forgottenAddresses(show.ResourceChanges))
	prior.ResourceChanges = nil
	// The configuration's reference graph is the NEW configuration: for a
	// resource the plan changes, a re-pointed reference (an ECS service to
	// another task definition) would size the deployed side by the new
	// target. Those resources are left out of the graph, so the build
	// matches them on prior_state's resolved values, as for a state file.
	// Unchanged resources keep it: the same lookups on both sides.
	prior.Configuration.RootModule = configWithout(show.Configuration.RootModule, "", baselineOffGraph(show))
	if prior.PlannedValues.RootModule == nil {
		return model.Infrastructure{}, i18n.Errorf("the plan has no prior state: it contains %w", ErrNoSupportedResources)
	}
	built, err := buildTerraformInfrastructureFromShow(prior)
	if err != nil {
		return model.Infrastructure{}, err
	}
	return finalizeInfrastructure(built)
}

// baselineOffGraph is the set of resource blocks the baseline leaves off
// the configuration's reference graph (which is the new configuration):
// those with a deployed instance the plan changes (a re-pointed reference
// would size it by its new target), and those the plan leaves out
// entirely, as the planned side does (untouchedBlocks). A block whose
// deployed instances are all unchanged keeps the graph, even when the plan
// adds an instance to it: the same lookups on both sides.
func baselineOffGraph(show terraformShow) map[string]bool {
	changed := map[string]bool{}
	for _, rc := range show.ResourceChanges {
		if len(rc.Change.Actions) == 1 && (rc.Change.Actions[0] == "no-op" || rc.Change.Actions[0] == "read") {
			continue
		}
		changed[rc.Address] = true
	}
	out := untouchedBlocks(show)
	forEachResource(show.PriorState.Values.RootModule, func(r terraformResource) {
		if changed[r.Address] {
			out[blockAddress(r.Address)] = true
		}
	})
	return out
}

// configWithout is a copy of the configuration module mod (whose resources'
// addresses start with prefix) without the resources in skip.
func configWithout(mod terraformConfigModule, prefix string, skip map[string]bool) terraformConfigModule {
	out := terraformConfigModule{Outputs: mod.Outputs}
	for _, r := range mod.Resources {
		if !skip[prefix+r.Address] {
			out.Resources = append(out.Resources, r)
		}
	}
	if len(mod.ModuleCalls) > 0 {
		out.ModuleCalls = map[string]terraformConfigModuleCall{}
		for name, call := range mod.ModuleCalls {
			call.Module = configWithout(call.Module, prefix+"module."+name+".", skip)
			out.ModuleCalls[name] = call
		}
	}
	return out
}

// forgottenAddresses is the set of resource addresses the plan forgets.
func forgottenAddresses(changes []terraformResourceChange) map[string]bool {
	out := map[string]bool{}
	for _, rc := range changes {
		for _, action := range rc.Change.Actions {
			if action == "forget" {
				out[rc.Address] = true
			}
		}
	}
	return out
}

// managedOnly is a copy of module with its data sources (and its child
// modules') left out, and the resources in skip; nil when module is nil.
// depends_on is cleared: prior_state carries it and planned_values never
// does, and the tree nests a resource under its first dependency, so
// keeping it would give an unchanged resource another place on each side
// (shown as removed and added again).
func managedOnly(module *terraformModule, skip map[string]bool) *terraformModule {
	if module == nil {
		return nil
	}
	out := *module
	out.Resources = nil
	for _, r := range module.Resources {
		if (r.Mode == "" || r.Mode == "managed") && !skip[r.Address] {
			r.DependsOn = nil
			out.Resources = append(out.Resources, r)
		}
	}
	out.ChildModules = nil
	for i := range module.ChildModules {
		out.ChildModules = append(out.ChildModules, *managedOnly(&module.ChildModules[i], skip))
	}
	return &out
}

// planJSONSourceDirs is where the .tf of a plan JSON read from path may
// be: path's folder (not for standard input or a pipe), then the current
// folder, each only when it holds Terraform source files; and when the
// plan was written (the file's modification time; now for a pipe, which
// is being written as it's read).
func planJSONSourceDirs(path string) ([]string, time.Time) {
	writtenAt := time.Now()
	if !isDescriptorPath(path) {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			writtenAt = info.ModTime()
		}
	}
	var dirs []string
	add := func(d string) {
		if d == "" || !hasTerraformSourceFiles(d) {
			return
		}
		for _, have := range dirs {
			if have == d {
				return
			}
		}
		dirs = append(dirs, d)
	}
	if !isDescriptorPath(path) {
		if abs, err := filepath.Abs(path); err == nil {
			add(filepath.Dir(abs))
		}
	}
	if wd, err := os.Getwd(); err == nil {
		add(wd)
	}
	return dirs, writtenAt
}

// sourceNotNewerThan reports whether every Terraform source file in dir
// was last changed no later than t.
func sourceNotNewerThan(dir string, t time.Time) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() || !tfsource.IsSourceFile(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(t) {
			return false
		}
	}
	return true
}

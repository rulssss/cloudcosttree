package parser

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Fixtures in testdata/planjson, all real `show -json` output with throwaway
// credentials and nothing deployed:
//   - *-module-count.json: module-count.main.tf.txt (+ its module,
//     module-count.mod.tf.txt) planned with -refresh=false against
//     module-count.tfstate by Terraform 1.15.6 and OpenTofu 1.13.11. The
//     prior state holds a data source, a module, and count instances.
//   - terraform-1.15.6-first-apply.json: a plan with no prior state.
//   - terraform-1.15.6-errored.json: the same with "errored": true.
//   - atlantis-showfile-with-warnings.json: the $SHOWFILE Atlantis 0.50.0
//     wrote in a live run, with the 15 lines of Terraform CLI warnings it
//     captured before the JSON (home directory replaced by /home/atlantis).
func planFixture(name string) string { return filepath.Join("testdata", "planjson", name) }

// resourceSummary flattens a resource tree into sorted "name type
// instance_type count" strings: what a diff compares, without the fields a
// plan's prior_state fills in and a raw state file leaves out.
func resourceSummary(resources []model.Resource) []string {
	var out []string
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for _, r := range rs {
			out = append(out, strings.Join([]string{r.Name, r.Type, r.InstanceType, strconv.Itoa(r.Count)}, " "))
			walk(r.Children)
		}
	}
	walk(resources)
	sort.Strings(out)
	return out
}

func TestPlanJSONIsDetected(t *testing.T) {
	for _, name := range []string{
		"terraform-1.15.6-module-count.json",
		"tofu-1.13.11-module-count.json",
		"terraform-1.15.6-first-apply.json",
		"atlantis-showfile-with-warnings.json",
	} {
		data, err := os.ReadFile(planFixture(name))
		if err != nil {
			t.Fatal(err)
		}
		if got := detectFormat(data); got != formatTerraformPlan {
			t.Errorf("%s: detectFormat = %v, want formatTerraformPlan", name, got)
		}
		if !IsTerraformPlanJSON(planFixture(name)) {
			t.Errorf("%s: IsTerraformPlanJSON = false", name)
		}
	}
	// A state file has terraform_version too, but no planned_values.
	if IsTerraformPlanJSON(planFixture("module-count.tfstate")) {
		t.Error("a state file was taken for a plan JSON")
	}
}

// TestPlanJSONMatchesTheCLIsOwnPlan pins that loading the plan JSON gives
// what the CLI builds after planning a directory itself (the same JSON
// through buildTerraformInfrastructure).
func TestPlanJSONMatchesTheCLIsOwnPlan(t *testing.T) {
	path := planFixture("terraform-1.15.6-module-count.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	built, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	want, err := finalizeInfrastructure(built)
	if err != nil {
		t.Fatal(err)
	}
	got, err := LoadInfrastructure(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("plan JSON input differs from the CLI's own plan path:\ngot:  %+v\nwant: %+v", got, want)
	}
}

// TestPlanJSONWithLeadingText pins the Atlantis $SHOWFILE: Terraform's
// warnings come before the JSON and must not break reading it.
func TestPlanJSONWithLeadingText(t *testing.T) {
	infra, err := LoadInfrastructure(planFixture("atlantis-showfile-with-warnings.json"), "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"db rds db.t3.medium 0", "nat nat_gateway  0", "web ec2 m5.2xlarge 0"}
	if got := resourceSummary(infra.Resources); !reflect.DeepEqual(got, want) {
		t.Fatalf("resources = %q, want %q", got, want)
	}
	base, err := LoadTerraformPlanBaseline(planFixture("atlantis-showfile-with-warnings.json"))
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"db rds db.t3.medium 0", "web ec2 m5.large 0"}
	if got := resourceSummary(base.Resources); !reflect.DeepEqual(got, want) {
		t.Fatalf("baseline resources = %q, want %q", got, want)
	}
}

// TestPlanBaselineMatchesStateFile pins that the prior state of a plan
// gives the same infrastructure as the state file it was planned against
// (data sources left out, module and count instances kept), for both
// Terraform and OpenTofu.
func TestPlanBaselineMatchesStateFile(t *testing.T) {
	stateData, err := os.ReadFile(planFixture("module-count.tfstate"))
	if err != nil {
		t.Fatal(err)
	}
	fromState, err := loadTerraformStateBytes(stateData)
	if err != nil {
		t.Fatal(err)
	}
	want := resourceSummary(fromState.Resources)
	if len(want) == 0 {
		t.Fatal("state file built no resources")
	}
	for _, name := range []string{"terraform-1.15.6-module-count.json", "tofu-1.13.11-module-count.json"} {
		base, err := LoadTerraformPlanBaseline(planFixture(name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := resourceSummary(base.Resources); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: baseline = %q, state file = %q", name, got, want)
		}
		if base.Region != "eu-west-1" {
			t.Errorf("%s: baseline region = %q, want eu-west-1", name, base.Region)
		}
		for _, s := range resourceSummary(base.Resources) {
			if strings.HasPrefix(s, "current ") { // data.aws_region.current
				t.Errorf("%s: data source in the baseline: %q", name, s)
			}
		}
	}
}

// A `removed` block with destroy = false makes the plan "forget" a
// resource: it stays deployed and billed, so it must not be on the base
// side only (that would show a saving that never happens).
func TestPlanBaselineLeavesOutForgottenResources(t *testing.T) {
	for _, name := range []string{"terraform-1.15.6-forget.json", "tofu-1.13.11-forget.json"} {
		data, err := os.ReadFile(planFixture(name))
		if err != nil {
			t.Fatal(err)
		}
		// The fixture really has the resource in prior_state and a forget.
		if !strings.Contains(string(data), `"address":"aws_eip.old"`) || !strings.Contains(string(data), `"forget"`) {
			t.Fatalf("%s: fixture lost aws_eip.old or its forget action", name)
		}
		base, err := LoadTerraformPlanBaseline(planFixture(name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := resourceSummary(base.Resources)
		for _, s := range got {
			if strings.HasPrefix(s, "old ") {
				t.Errorf("%s: forgotten aws_eip.old is in the baseline: %q", name, got)
			}
		}
		if len(got) == 0 {
			t.Errorf("%s: baseline lost the other resources", name)
		}
	}
}

func TestPlanBaselineFirstApplyIsEmpty(t *testing.T) {
	_, err := LoadTerraformPlanBaseline(planFixture("terraform-1.15.6-first-apply.json"))
	if !errors.Is(err, ErrNoSupportedResources) {
		t.Fatalf("err = %v, want ErrNoSupportedResources (a $0 baseline)", err)
	}
}

func TestErroredPlanIsRefused(t *testing.T) {
	path := planFixture("terraform-1.15.6-errored.json")
	if _, err := LoadInfrastructure(path, ""); !errors.Is(err, errErroredPlan) {
		t.Errorf("LoadInfrastructure err = %v, want errErroredPlan", err)
	}
	if _, err := LoadTerraformPlanBaseline(path); !errors.Is(err, errErroredPlan) {
		t.Errorf("LoadTerraformPlanBaseline err = %v, want errErroredPlan", err)
	}
}

func TestSavedPlanFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tfplan")
	// A saved plan file is a zip archive: only its signature matters here.
	if err := os.WriteFile(path, []byte("PK\x03\x04\x14\x00\x00\x00rest-of-zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadInfrastructure(path, ""); !errors.Is(err, errSavedPlanFile) {
		t.Fatalf("err = %v, want errSavedPlanFile", err)
	}
}

func TestPlanBaselineNotAPlan(t *testing.T) {
	_, err := LoadTerraformPlanBaseline(planFixture("module-count.tfstate"))
	if err == nil || !strings.Contains(err.Error(), "not a Terraform/OpenTofu plan JSON") {
		t.Fatalf("err = %v, want a not-a-plan error", err)
	}
}

// TestPlanPayloadEdgeCases covers text the plan reader must not take for a
// plan, and text it must skip.
func TestPlanPayloadEdgeCases(t *testing.T) {
	plan := `{"format_version":"1.2","terraform_version":"1.15.6","planned_values":{"root_module":{}}}`
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"plain", plan, true},
		{"leading whitespace and BOM", "\uFEFF\n  " + plan, true},
		{"warnings first", "Warning: something\n\n" + plan, true},
		{"trailing text", plan + "\nsome later stderr line\n", true},
		{"yaml", "name: x\nprovider: aws\nresources: []\n", false},
		{"state file", `{"version":4,"terraform_version":"1.15.6","resources":[]}`, false},
		{"empty", "", false},
		{"brace not at line start", "text {" + plan[1:], false},
		{"json log lines first", `{"@level":"warn","@message":"x"}` + "\n" + `{"@level":"info"}` + "\n" + plan, true},
		{"json log line first, text then", `{"@level":"warn"}` + "\nWarning: y\n" + plan, true},
		{"only json log lines", `{"@level":"warn"}` + "\n" + `{"@level":"info"}` + "\n", false},
		{"broken json then plan", "{not json\n" + plan, true},
	}
	for _, c := range cases {
		if _, _, got := terraformPlanPayload([]byte(c.in)); got != c.want {
			t.Errorf("%s: plan = %v, want %v", c.name, got, c.want)
		}
	}
}

// A plan piped in (/dev/stdin, or /dev/fd/N from `<(terraform show -json
// tfplan)`) can be read only once, yet "ci diff" detects it and then loads
// both sides from it.
func TestPlanJSONFromAPipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /dev/fd on Windows")
	}
	data, err := os.ReadFile(planFixture("terraform-1.15.6-module-count.json"))
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	go func() { _, _ = w.Write(data); _ = w.Close() }()
	path := fmt.Sprintf("/dev/fd/%d", r.Fd())

	if !IsTerraformPlanJSON(path) {
		t.Fatal("piped plan not detected")
	}
	if _, err := LoadInfrastructure(path, ""); err != nil {
		t.Fatalf("planned side after detection: %v", err)
	}
	if _, err := LoadTerraformPlanBaseline(path); err != nil {
		t.Fatalf("baseline side after detection: %v", err)
	}
}

// `ci diff /dev/stdin < plan.json`: the descriptor points at a regular file
// whose offset is shared, so a second open would start at the end (macOS).
func TestPlanJSONFromARedirectedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /dev/fd on Windows")
	}
	f, err := os.Open(planFixture("terraform-1.15.6-module-count.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	path := fmt.Sprintf("/dev/fd/%d", f.Fd())

	if !IsTerraformPlanJSON(path) {
		t.Fatal("redirected plan not detected")
	}
	if _, err := LoadInfrastructure(path, ""); err != nil {
		t.Fatalf("planned side after detection: %v", err)
	}
	if _, err := LoadTerraformPlanBaseline(path); err != nil {
		t.Fatalf("baseline side after detection: %v", err)
	}
}

// Data sources are in prior_state but never in planned_values or
// resource_changes: they must keep their configuration (an ECS service's
// task definition can be read through one), not count as left out.
func TestUntouchedBlocksSkipDataSources(t *testing.T) {
	payload, _, ok := terraformPlanPayload(mustRead(t, planFixture("terraform-1.15.6-module-count.json")))
	if !ok {
		t.Fatal("fixture is not a plan")
	}
	var show terraformShow
	if err := json.Unmarshal(payload, &show); err != nil {
		t.Fatal(err)
	}
	hasData := false
	forEachResource(show.PriorState.Values.RootModule, func(r terraformResource) { hasData = hasData || r.Mode == "data" })
	if !hasData {
		t.Fatal("fixture lost its data source")
	}
	for block := range untouchedBlocks(show) {
		if strings.HasPrefix(block, "data.") || strings.Contains(block, ".data.") {
			t.Errorf("data source %s treated as left out of the plan", block)
		}
	}
	for block := range baselineOffGraph(show) {
		if strings.HasPrefix(block, "data.") || strings.Contains(block, ".data.") {
			t.Errorf("data source %s taken off the baseline's graph", block)
		}
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

package tree

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestRunWhatIfOSClearsAMIMarks: --os declares the real OS, so the
// assumed-Linux note and an unsupported-license gap read from the AMI no
// longer apply, whether the flag targets one instance or all of them.
func TestRunWhatIfOSClearsAMIMarks(t *testing.T) {
	infra := model.Infrastructure{
		Region: "us-east-1",
		Resources: []model.Resource{
			{Name: "assumed", Type: "ec2", InstanceType: "t3.medium", OSAssumed: true},
			{Name: "sql", Type: "ec2", InstanceType: "t3.medium", OSUnsupported: "Windows with SQL Server Standard"},
		},
	}
	for _, target := range []string{"", "assumed"} {
		report, err := RunWhatIf(infra, map[string]string{"os": "windows"}, target, testPricesPath(t), "")
		if err != nil {
			t.Fatalf("RunWhatIf(target %q): %v", target, err)
		}
		for _, r := range report.SimulatedInfra.Resources {
			if target != "" && r.Name != target {
				continue
			}
			if r.OS != "windows" || r.OSAssumed || r.OSUnsupported != "" {
				t.Errorf("target %q, %s: OS=%q OSAssumed=%v OSUnsupported=%q, want windows/false/empty", target, r.Name, r.OS, r.OSAssumed, r.OSUnsupported)
			}
		}
	}
	if !infra.Resources[0].OSAssumed || infra.Resources[1].OSUnsupported == "" {
		t.Error("RunWhatIf mutated its input")
	}
}

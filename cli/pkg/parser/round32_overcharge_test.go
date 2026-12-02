package parser

import "testing"

// Round 32 continues round 31's overcharge pivot.
//
// Fix A: `{"desired_capacity": null}` in a plan is an *unknown* value
// (HashiCorp's plan-JSON spec: an unknown "may be omitted OR set to null"),
// NOT a deliberate scale-to-zero. hasKey() couldn't tell the two apart, so a
// null desired count flipped DesiredZero on and priced the whole fleet (plus
// its EBS children) at $0 -- a latent undercharge in the exact code round 31
// touched. isExplicitZeroInt() requires an actual JSON number equal to 0.
//
// Fix B: a stopped/stopping aws_instance bills AWS $0 for compute; only its
// EBS volumes and any explicit Elastic IP keep accruing. instance_state was
// never read, so a stopped instance in a real tfstate scan priced at the
// full running rate.

func TestASGDesiredCapacityNullIsNotScaleToZero(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_autoscaling_group.app", "type": "aws_autoscaling_group", "name": "app",
				"values": {"desired_capacity": null, "max_size": 8, "min_size": 3, "launch_configuration": "lc-x"}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	found := false
	for _, r := range infra.Resources {
		if r.Name != "app" {
			continue
		}
		found = true
		if r.DesiredZero {
			t.Error("DesiredZero = true for desired_capacity:null; want false (null = unknown-after-apply, not an intentional scale-to-zero)")
		}
		if r.AutoScalingMin != 3 || r.AutoScalingMax != 8 {
			t.Errorf("AutoScalingMin/Max = %d/%d, want 3/8 (must fall back to min/max when desired is unknown)", r.AutoScalingMin, r.AutoScalingMax)
		}
	}
	if !found {
		t.Fatal("app ASG not found in parsed infra")
	}
}

func TestASGDesiredCapacityExplicitZeroStillScalesToZero(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_autoscaling_group.app", "type": "aws_autoscaling_group", "name": "app",
				"values": {"desired_capacity": 0, "max_size": 8, "min_size": 3, "launch_configuration": "lc-x"}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	for _, r := range infra.Resources {
		if r.Name == "app" {
			if !r.DesiredZero {
				t.Error("DesiredZero = false for an explicit desired_capacity:0; want true (deliberate scale-to-zero must still be honored)")
			}
			if r.AutoScalingMin != 0 || r.AutoScalingMax != 0 {
				t.Errorf("AutoScalingMin/Max = %d/%d, want 0/0 (explicit zero must not fall back to min/max)", r.AutoScalingMin, r.AutoScalingMax)
			}
			return
		}
	}
	t.Fatal("app ASG not found in parsed infra")
}

func TestAWSInstanceStoppedStateParsed(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_instance.parked", "type": "aws_instance", "name": "parked",
				"values": {"instance_type": "m5.xlarge", "instance_state": "stopped",
					"root_block_device": [{"volume_size": 80, "volume_type": "gp3"}]}},
			{"address": "aws_instance.live", "type": "aws_instance", "name": "live",
				"values": {"instance_type": "m5.xlarge", "instance_state": "running"}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	seen := map[string]bool{}
	for _, r := range infra.Resources {
		seen[r.Name] = true
		switch r.Name {
		case "parked":
			if !r.EC2Stopped {
				t.Error("parked EC2Stopped = false, want true (instance_state=stopped)")
			}
		case "live":
			if r.EC2Stopped {
				t.Error("live EC2Stopped = true, want false (instance_state=running)")
			}
		}
	}
	if !seen["parked"] || !seen["live"] {
		t.Fatalf("expected both instances parsed, saw %v", seen)
	}
}

func TestCFNDesiredCapacityUnresolvedRefIsNotScaleToZero(t *testing.T) {
	// DesiredCapacity is an unresolved Ref to a parameter with no default --
	// cfnInt yields 0, but this must NOT be read as a deliberate
	// DesiredCapacity: 0. min_size/max_size must drive the fallback instead.
	tmpl := []byte(`{
		"Parameters": {"Cap": {"Type": "Number"}},
		"Resources": {
			"LT": {"Type": "AWS::EC2::LaunchTemplate", "Properties": {"LaunchTemplateData": {"InstanceType": "t3.medium"}}},
			"ASG": {"Type": "AWS::AutoScaling::AutoScalingGroup", "Properties": {
				"DesiredCapacity": {"Ref": "Cap"},
				"MinSize": "4", "MaxSize": "10",
				"LaunchTemplate": {"LaunchTemplateId": {"Ref": "LT"}, "Version": "1"}
			}}
		}
	}`)
	infra, err := loadCloudFormationBytes(tmpl, nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	for _, r := range infra.Resources {
		if r.Name != "ASG" {
			continue
		}
		if r.DesiredZero {
			t.Error("DesiredZero = true for an unresolved DesiredCapacity Ref; want false")
		}
		if r.AutoScalingMin != 4 || r.AutoScalingMax != 10 {
			t.Errorf("AutoScalingMin/Max = %d/%d, want 4/10", r.AutoScalingMin, r.AutoScalingMax)
		}
		return
	}
	t.Fatal("ASG not found in parsed infra")
}

func TestCFNDesiredCapacityExplicitZeroStillScalesToZero(t *testing.T) {
	tmpl := []byte(`{
		"Resources": {
			"LT": {"Type": "AWS::EC2::LaunchTemplate", "Properties": {"LaunchTemplateData": {"InstanceType": "t3.medium"}}},
			"ASG": {"Type": "AWS::AutoScaling::AutoScalingGroup", "Properties": {
				"DesiredCapacity": "0",
				"MinSize": "4", "MaxSize": "10",
				"LaunchTemplate": {"LaunchTemplateId": {"Ref": "LT"}, "Version": "1"}
			}}
		}
	}`)
	infra, err := loadCloudFormationBytes(tmpl, nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	for _, r := range infra.Resources {
		if r.Name == "ASG" {
			if !r.DesiredZero {
				t.Error("DesiredZero = false for an explicit DesiredCapacity: \"0\"; want true")
			}
			return
		}
	}
	t.Fatal("ASG not found in parsed infra")
}

func TestEC2StateStopped(t *testing.T) {
	for _, tc := range []struct {
		state string
		want  bool
	}{
		{"stopped", true}, {"stopping", true}, {"STOPPED", true}, {" stopped ", true},
		{"running", false}, {"pending", false}, {"", false}, {"shutting-down", false},
	} {
		if got := ec2StateStopped(tc.state); got != tc.want {
			t.Errorf("ec2StateStopped(%q) = %v, want %v", tc.state, got, tc.want)
		}
	}
}

func TestIsExplicitZeroInt(t *testing.T) {
	if isExplicitZeroInt(map[string]interface{}{"k": nil}, "k") {
		t.Error("isExplicitZeroInt(nil) = true, want false (null is unknown, not zero)")
	}
	if !isExplicitZeroInt(map[string]interface{}{"k": float64(0)}, "k") {
		t.Error("isExplicitZeroInt(float64(0)) = false, want true")
	}
	if !isExplicitZeroInt(map[string]interface{}{"k": 0}, "k") {
		t.Error("isExplicitZeroInt(int(0)) = false, want true")
	}
	if isExplicitZeroInt(map[string]interface{}{"k": float64(2)}, "k") {
		t.Error("isExplicitZeroInt(2) = true, want false")
	}
	if isExplicitZeroInt(map[string]interface{}{}, "k") {
		t.Error("isExplicitZeroInt(absent) = true, want false")
	}
}

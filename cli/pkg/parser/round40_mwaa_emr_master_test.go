package parser

import "testing"

// Round 40: mwaa_environment now reads min_workers / schedulers /
// min_webservers (component counts above the environment fee's included
// 1 / 2 / 2 bill separately), and emr_cluster reads
// master_instance_group.instance_count (1 or 3 — a 3-node group is real
// multi-master HA, previously always priced as a single master).
func TestRound40MWAAComponentCountsAndEMRMasterCountAcrossFormats(t *testing.T) {
	t.Run("terraform", func(t *testing.T) {
		data := []byte(`{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_mwaa_environment.big", "type": "aws_mwaa_environment", "name": "big",
					"values": {"environment_class": "mw1.large", "min_workers": 4, "schedulers": 3, "min_webservers": 2}},
				{"address": "aws_mwaa_environment.def", "type": "aws_mwaa_environment", "name": "def",
					"values": {"environment_class": "mw1.small"}},
				{"address": "aws_emr_cluster.ha", "type": "aws_emr_cluster", "name": "ha",
					"values": {"master_instance_group": [{"instance_type": "m5.xlarge", "instance_count": 3}],
						"core_instance_group": [{"instance_type": "m5.xlarge", "instance_count": 2}]}},
				{"address": "aws_emr_cluster.single", "type": "aws_emr_cluster", "name": "single",
					"values": {"master_instance_group": [{"instance_type": "m5.xlarge"}]}}
			]}}
		}`)
		infra, err := buildTerraformInfrastructure(data)
		if err != nil {
			t.Fatalf("buildTerraformInfrastructure: %v", err)
		}
		by := map[string]mwaaEMRCounts{}
		for _, r := range infra.Resources {
			by[r.Name] = mwaaEMRCounts{r.MWAAMinWorkers, r.MWAASchedulers, r.MWAAMinWebservers, r.EMRMasterInstanceCount}
		}
		if g := by["big"]; g.w != 4 || g.s != 3 || g.ws != 2 {
			t.Errorf("big MWAA counts = %+v, want w=4 s=3 ws=2", g)
		}
		if g := by["def"]; g.w != 0 || g.s != 0 || g.ws != 0 {
			t.Errorf("def MWAA counts = %+v, want all 0 (defaults)", g)
		}
		if g := by["ha"]; g.m != 3 {
			t.Errorf("ha EMRMasterInstanceCount = %d, want 3", g.m)
		}
		if g := by["single"]; g.m != 0 {
			t.Errorf("single EMRMasterInstanceCount = %d, want 0 (default single master)", g.m)
		}
	})

	t.Run("cloudformation", func(t *testing.T) {
		const cfn = `{"Resources": {
			"Air": {"Type": "AWS::MWAA::Environment", "Properties": {"EnvironmentClass": "mw1.large", "MinWorkers": 4, "Schedulers": 3, "MinWebservers": 2}},
			"HA": {"Type": "AWS::EMR::Cluster", "Properties": {"Instances": {
				"MasterInstanceGroup": {"InstanceType": "m5.xlarge", "InstanceCount": 3},
				"CoreInstanceGroup": {"InstanceType": "m5.xlarge", "InstanceCount": 2}}}}
		}}`
		infra, err := loadCloudFormationBytes([]byte(cfn), nil)
		if err != nil {
			t.Fatalf("loadCloudFormationBytes: %v", err)
		}
		by := map[string]mwaaEMRCounts{}
		for _, r := range infra.Resources {
			by[r.Name] = mwaaEMRCounts{r.MWAAMinWorkers, r.MWAASchedulers, r.MWAAMinWebservers, r.EMRMasterInstanceCount}
		}
		if g := by["Air"]; g.w != 4 || g.s != 3 || g.ws != 2 {
			t.Errorf("Air MWAA counts = %+v, want w=4 s=3 ws=2", g)
		}
		if g := by["HA"]; g.m != 3 {
			t.Errorf("HA EMRMasterInstanceCount = %d, want 3", g.m)
		}
	})

	t.Run("pulumi", func(t *testing.T) {
		const pul = `{"deployment": {"resources": [
			{"urn": "urn:pulumi:s::p::aws:mwaa/environment:Environment::air", "type": "aws:mwaa/environment:Environment", "custom": true,
				"inputs": {"environmentClass": "mw1.large", "minWorkers": 4, "schedulers": 3, "minWebservers": 2}},
			{"urn": "urn:pulumi:s::p::aws:emr/cluster:Cluster::ha", "type": "aws:emr/cluster:Cluster", "custom": true,
				"inputs": {"masterInstanceGroup": {"instanceType": "m5.xlarge", "instanceCount": 3},
					"coreInstanceGroup": {"instanceType": "m5.xlarge", "instanceCount": 2}}}
		]}}`
		infra, err := loadPulumiBytes([]byte(pul))
		if err != nil {
			t.Fatalf("loadPulumiBytes: %v", err)
		}
		by := map[string]mwaaEMRCounts{}
		for _, r := range infra.Resources {
			by[r.Name] = mwaaEMRCounts{r.MWAAMinWorkers, r.MWAASchedulers, r.MWAAMinWebservers, r.EMRMasterInstanceCount}
		}
		if g := by["air"]; g.w != 4 || g.s != 3 || g.ws != 2 {
			t.Errorf("air MWAA counts = %+v, want w=4 s=3 ws=2", g)
		}
		if g := by["ha"]; g.m != 3 {
			t.Errorf("ha EMRMasterInstanceCount = %d, want 3", g.m)
		}
	})
}

type mwaaEMRCounts struct{ w, s, ws, m int }

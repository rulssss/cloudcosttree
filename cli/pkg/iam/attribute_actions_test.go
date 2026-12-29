package iam

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func actionsFor(typ string, on Action, attrs map[string]string, declared ...string) string {
	inst := ResourceInstance{Roles: []string{ProfileRole}, Type: typ, Name: "r", Action: on, Attrs: map[string]string{}, Declared: map[string]bool{}}
	for k, v := range attrs {
		putAttr(inst.Attrs, k, v)
		inst.Declared[normAttrKey(k)] = true
	}
	for _, k := range declared {
		inst.Declared[normAttrKey(k)] = true
	}
	return " " + strings.Join(LookupInstances([]ResourceInstance{inst}).Actions, " ") + " "
}

func TestAttributeActions(t *testing.T) {
	cases := []struct {
		name     string
		typ      string
		on       Action
		attrs    map[string]string
		declared []string
		want     []string
		not      []string
	}{
		{name: "changing an instance stops and starts it", typ: "aws_instance", on: ActionUpdate,
			want: []string{"ec2:StopInstances", "ec2:StartInstances", "ec2:ModifyInstanceAttribute"},
			not:  []string{"ec2:ModifyVolume", "ec2:ModifyInstanceMetadataOptions", "ec2:ModifyInstanceCreditSpecification", "ec2:ModifyNetworkInterfaceAttribute", "iam:PassRole"}},
		{name: "launching one doesn't", typ: "aws_instance", on: ActionCreate, declared: []string{"root_block_device", "metadata_options"},
			want: []string{"ec2:RunInstances"}, not: []string{"ec2:StopInstances", "ec2:ModifyVolume", "ec2:ModifyInstanceMetadataOptions"}},
		{name: "settings with their own call", typ: "aws_instance", on: ActionUpdate,
			declared: []string{"root_block_device", "metadata_options", "credit_specification", "vpc_security_group_ids", "placement_group"},
			want:     []string{"ec2:ModifyVolume", "ec2:DescribeVolumesModifications", "ec2:ModifyInstanceMetadataOptions", "ec2:ModifyInstanceCreditSpecification", "ec2:ModifyNetworkInterfaceAttribute", "ec2:ModifyInstancePlacement"}},
		{name: "a CloudFormation dedicated host", typ: "aws_instance", on: ActionAll, attrs: map[string]string{"Tenancy": "host"}, want: []string{"ec2:ModifyInstancePlacement"}},
		{name: "a new instance profile", typ: "aws_instance", on: ActionUpdate, declared: []string{"iam_instance_profile"},
			want: []string{"ec2:AssociateIamInstanceProfile", "ec2:DescribeIamInstanceProfileAssociations", "iam:PassRole"}},
		{name: "a launch template passes a role only on launch", typ: "aws_instance", on: ActionUpdate, declared: []string{"launch_template"}, not: []string{"iam:PassRole"}},
		{name: "defaults a plan spells out", typ: "aws_instance", on: ActionCreate, attrs: map[string]string{"source_dest_check": "true", "monitoring": "false"},
			not: []string{"ec2:ModifyInstanceAttribute", "ec2:MonitorInstances"}},
		{name: "a NAT instance with monitoring", typ: "aws_instance", on: ActionCreate, attrs: map[string]string{"source_dest_check": "false", "monitoring": "true"},
			want: []string{"ec2:ModifyInstanceAttribute", "ec2:MonitorInstances"}},
		{name: "a plain database", typ: "aws_db_instance", on: ActionAll,
			want: []string{"rds:CreateDBInstance", "rds:RebootDBInstance"},
			not:  []string{"rds:CreateDBInstanceReadReplica", "rds:RestoreDBInstanceFromDBSnapshot", "rds:RestoreDBInstanceToPointInTime", "rds:PromoteReadReplica", "rds:CreateBlueGreenDeployment"}},
		{name: "a replica", typ: "aws_db_instance", on: ActionCreate, declared: []string{"replicate_source_db"},
			want: []string{"rds:CreateDBInstanceReadReplica", "rds:ModifyDBInstance", "rds:RebootDBInstance"}, not: []string{"rds:RestoreDBInstanceFromDBSnapshot"}},
		{name: "a CloudFormation replica", typ: "aws_db_instance", on: ActionAll, declared: []string{"SourceDBInstanceIdentifier"}, want: []string{"rds:CreateDBInstanceReadReplica"}},
		{name: "a restored snapshot", typ: "aws_db_instance", on: ActionCreate, declared: []string{"snapshot_identifier"},
			want: []string{"rds:RestoreDBInstanceFromDBSnapshot", "rds:ModifyDBInstance"}, not: []string{"rds:RestoreDBInstanceToPointInTime"}},
		{name: "a point in time", typ: "aws_db_instance", on: ActionCreate, declared: []string{"restore_to_point_in_time"}, want: []string{"rds:RestoreDBInstanceToPointInTime"}},
		{name: "blue/green", typ: "aws_db_instance", on: ActionUpdate, declared: []string{"blue_green_update"},
			want: []string{"rds:CreateBlueGreenDeployment", "rds:SwitchoverBlueGreenDeployment", "rds:DeleteDBInstance", "rds:CreateDBInstanceReadReplica"}},
		{name: "a restored cluster", typ: "aws_docdb_cluster", on: ActionCreate, declared: []string{"snapshot_identifier"},
			want: []string{"rds:RestoreDBClusterFromSnapshot", "rds:ModifyDBCluster"}},
		{name: "a plain Neptune cluster", typ: "aws_neptune_cluster", on: ActionAll, not: []string{"rds:RestoreDBClusterFromSnapshot"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := actionsFor(c.typ, c.on, c.attrs, c.declared...)
			for _, a := range c.want {
				if !strings.Contains(got, " "+a+" ") {
					t.Errorf("missing %s in%s", a, got)
				}
			}
			for _, a := range c.not {
				if strings.Contains(got, " "+a+" ") {
					t.Errorf("%s shouldn't be granted:%s", a, got)
				}
			}
		})
	}
}

// Every rule belongs to a mapped type and names attributes the way the
// scanners store them; a typo in either would silently never match.
func TestAttributeActionsAreReachable(t *testing.T) {
	for typ, rules := range attributeActions {
		if _, ok := Mappings[typ]; !ok {
			t.Errorf("%s has rules but no Mappings entry", typ)
		}
		for _, r := range rules {
			if len(r.when) == 0 && r.with == "" || len(r.actions) == 0 || r.on == ActionAll {
				t.Errorf("%s: incomplete rule %+v", typ, r)
			}
			for _, name := range append([]string{r.with}, r.when...) {
				if name != normAttrKey(name) {
					t.Errorf("%s: %q isn't normalized", typ, name)
				}
			}
		}
	}
}

func TestAttributeActionsFromTerraformSource(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(`
resource "aws_db_instance" "replica" {
  replicate_source_db = aws_db_instance.main.identifier
}
resource "aws_instance" "web" {
  root_block_device {
    volume_size = 20
  }
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := ScanTerraformHCL(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(LookupInstances(res.Instances).Actions, " ")
	for _, a := range []string{"rds:CreateDBInstanceReadReplica", "ec2:ModifyVolume"} {
		if !strings.Contains(got, a) {
			t.Errorf("missing %s in %s", a, got)
		}
	}
}

func planActions(t *testing.T, change string, typ string) (string, ResourceInstance) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "plan.json")
	body := `{"format_version":"1.2","resource_changes":[{"address":"` + typ + `.r","type":"` + typ + `","name":"r","change":` + change + `}]}`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := ScanTerraformPlan(p)
	if err != nil || len(res.Instances) != 1 {
		t.Fatalf("scan: %v, %d instances", err, len(res.Instances))
	}
	return strings.Join(LookupInstances(res.Instances).Actions, " "), res.Instances[0]
}

func TestAttributeActionsFromAPlan(t *testing.T) {
	cases := []struct {
		name, typ, change string
		want, not         []string
	}{
		{"a tag change doesn't pass the role again", "aws_instance",
			`{"actions":["update"],"before":{"iam_instance_profile":"web","tags":{"a":"1"},"metadata_options":[{"http_tokens":"required"}]},"after":{"iam_instance_profile":"web","tags":{"a":"2"},"metadata_options":[{"http_tokens":"required"}]},"after_unknown":{}}`,
			[]string{"ec2:CreateTags"}, []string{"iam:PassRole", "ec2:AssociateIamInstanceProfile", "ec2:ModifyInstanceMetadataOptions"}},
		{"a removed profile", "aws_instance",
			`{"actions":["update"],"before":{"iam_instance_profile":"web"},"after":{"iam_instance_profile":null},"after_unknown":{}}`,
			[]string{"ec2:DisassociateIamInstanceProfile"}, []string{"iam:PassRole", "ec2:AssociateIamInstanceProfile"}},
		{"a tag change doesn't run blue/green", "aws_db_instance",
			`{"actions":["update"],"before":{"tags":{"a":"1"},"blue_green_update":[{"enabled":true}]},"after":{"tags":{"a":"2"},"blue_green_update":[{"enabled":true}]},"after_unknown":{}}`,
			[]string{"rds:AddTagsToResource"}, []string{"BlueGreen", "rds:DeleteDBInstance"}},
		{"blue/green turned off in the same change", "aws_db_instance",
			`{"actions":["update"],"before":{"engine_version":"15","blue_green_update":[{"enabled":true}]},"after":{"engine_version":"16","blue_green_update":[{"enabled":false}]},"after_unknown":{}}`,
			[]string{"rds:ModifyDBInstance"}, []string{"BlueGreen", "rds:DeleteDBInstance"}},
		{"a profile not known yet", "aws_instance",
			`{"actions":["update"],"before":{"iam_instance_profile":"web"},"after":{},"after_unknown":{"iam_instance_profile":true}}`,
			[]string{"iam:PassRole"}, nil},
		{"blue/green applies to any change", "aws_db_instance",
			`{"actions":["update"],"before":{"engine_version":"15","blue_green_update":[{"enabled":true}]},"after":{"engine_version":"16","blue_green_update":[{"enabled":true}]},"after_unknown":{}}`,
			[]string{"rds:CreateBlueGreenDeployment"}, nil},
		{"blue/green switched off", "aws_db_instance",
			`{"actions":["update"],"before":{"engine_version":"15","blue_green_update":[{"enabled":false}]},"after":{"engine_version":"16","blue_green_update":[{"enabled":false}]},"after_unknown":{}}`,
			[]string{"rds:ModifyDBInstance"}, []string{"rds:CreateBlueGreenDeployment", "rds:DeleteDBInstance"}},
		{"replacing never runs blue/green", "aws_db_instance",
			`{"actions":["delete","create"],"before":{"engine":"mysql","blue_green_update":[{"enabled":true}]},"after":{"engine":"postgres","blue_green_update":[{"enabled":true}]},"after_unknown":{}}`,
			[]string{"rds:CreateDBInstance", "rds:DeleteDBInstance"}, []string{"BlueGreen", "rds:PromoteReadReplica"}},
		{"replacing without the old profile", "aws_instance",
			`{"actions":["delete","create"],"before":{"ami":"a","iam_instance_profile":"web"},"after":{"ami":"b"},"after_unknown":{}}`,
			[]string{"ec2:RunInstances"}, []string{"iam:PassRole"}},
		{"replacing an on-demand instance", "aws_instance",
			`{"actions":["delete","create"],"before":{"ami":"a","instance_lifecycle":""},"after":{"ami":"b"},"after_unknown":{"instance_lifecycle":true,"instance_market_options":true}}`,
			[]string{"ec2:TerminateInstances"}, []string{"ec2:CancelSpotInstanceRequests"}},
		{"replacing a spot instance", "aws_instance",
			`{"actions":["delete","create"],"before":{"ami":"a","instance_lifecycle":"spot"},"after":{"ami":"b"},"after_unknown":{}}`,
			[]string{"ec2:CancelSpotInstanceRequests"}, nil},
		{"replacing a database that was restored", "aws_db_instance",
			`{"actions":["delete","create"],"before":{"snapshot_identifier":"s"},"after":{"engine":"postgres"},"after_unknown":{}}`,
			[]string{"rds:CreateDBInstance"}, []string{"rds:RestoreDBInstanceFromDBSnapshot"}},
		{"a certificate on a new database", "aws_db_instance",
			`{"actions":["create"],"before":null,"after":{"ca_cert_identifier":"rds-ca-ecc384-g1"},"after_unknown":{}}`,
			[]string{"rds:ModifyDBInstance"}, nil},
		{"shutdown behavior on launch", "aws_instance",
			`{"actions":["create"],"before":null,"after":{"instance_initiated_shutdown_behavior":"terminate"},"after_unknown":{}}`,
			[]string{"ec2:ModifyInstanceAttribute"}, nil},
		{"destroying a cluster", "aws_rds_cluster",
			`{"actions":["delete"],"before":{"apply_immediately":true},"after":null,"after_unknown":{}}`,
			[]string{"rds:ModifyDBCluster"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _ := planActions(t, c.change, c.typ)
			for _, a := range c.want {
				if !strings.Contains(got, a) {
					t.Errorf("missing %s in %s", a, got)
				}
			}
			for _, a := range c.not {
				if strings.Contains(got, a) {
					t.Errorf("%s shouldn't be granted: %s", a, got)
				}
			}
		})
	}
}

// An instance's launch template id isn't the instance's own id.
func TestPlanNestedIDIsNotTheResource(t *testing.T) {
	_, in := planActions(t, `{"actions":["create"],"before":null,"after":{"launch_template":[{"id":"lt-0abc","name":"web"}],"tags":{"Id":"web-01","InstanceId":"x"}},"after_unknown":{"id":true}}`, "aws_instance")
	if id := attrOf(in, "id", "instanceid"); id != "" {
		t.Errorf("id = %q, want none", id)
	}
}

func TestSwitchedOffBlockInSource(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(`resource "aws_db_instance" "a" {
  blue_green_update {
    enabled = false
  }
}`), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := ScanTerraformHCL(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(LookupInstances(res.Instances).Actions, " "); strings.Contains(got, "BlueGreen") {
		t.Errorf("blue/green is off: %s", got)
	}
}

// A plan marks an attribute the provider fills in as unknown whether or not
// the code sets it; its configuration tells the two apart, modules included.
func TestPlanUnknownNotSetByTheCode(t *testing.T) {
	for _, c := range []struct {
		name, expressions string
		want              bool
	}{
		{"left out", `{"engine":{"constant_value":"postgres"}}`, false},
		{"set by reference", `{"snapshot_identifier":{"references":["aws_db_snapshot.s.id"]}}`, true},
	} {
		p := filepath.Join(t.TempDir(), "plan.json")
		body := `{"format_version":"1.2","resource_changes":[{"address":"module.db[\"a.b\"].aws_db_instance.r","module_address":"module.db[\"a.b\"]","type":"aws_db_instance","name":"r",
"change":{"actions":["create"],"before":null,"after":{"engine":"postgres"},"after_unknown":{"snapshot_identifier":true}}}],
"configuration":{"root_module":{"module_calls":{"db":{"module":{"resources":[{"address":"aws_db_instance.r","mode":"managed","type":"aws_db_instance","name":"r","expressions":` + c.expressions + `}]}}}}}}`
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := ScanTerraformPlan(p)
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Contains(strings.Join(LookupInstances(res.Instances).Actions, " "), "RestoreDBInstanceFromDBSnapshot")
		if got != c.want {
			t.Errorf("%s: restore granted = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestPrivescNewProfileOnARunningInstance(t *testing.T) {
	res := LookupInstances([]ResourceInstance{{Type: "aws_instance", Name: "r", Action: ActionUpdate, Declared: map[string]bool{"iaminstanceprofile": true}, Roles: []string{ProfileRole}}})
	if _, ok := methodSet(DetectPrivesc(res))["PassExistingRoleToRunningEC2"]; !ok {
		t.Error("attaching a role to an instance isn't in the review")
	}
}

func TestPrivescUserData(t *testing.T) {
	res := LookupInstances([]ResourceInstance{{Type: "aws_instance", Name: "r", Action: ActionUpdate, Declared: map[string]bool{}}})
	if _, ok := methodSet(DetectPrivesc(res))["EC2PrivilegeEscalationThroughUserData"]; !ok {
		t.Error("rewriting an instance's user data isn't in the review")
	}
}

// A state spells out defaults nobody set.
func TestStateDefaultsAreNotSettings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "terraform.tfstate")
	if err := os.WriteFile(p, []byte(`{"version":4,"resources":[{"mode":"managed","type":"aws_instance","name":"r","instances":[
{"attributes":{"monitoring":false,"ipv6_address_count":0,"tenancy":"default","secondary_private_ips":[],"iam_instance_profile":""}}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := ScanTerraformState(p)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(LookupInstances(res.Instances).Actions, " ")
	for _, a := range []string{"MonitorInstances", "Ipv6Addresses", "ModifyInstancePlacement", "PassRole"} {
		if strings.Contains(got, a) {
			t.Errorf("%s granted for a default: %s", a, got)
		}
	}
}

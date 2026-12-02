package parser

import "testing"

// TestBuildTerraformInfrastructureReadsEC2BlockDevices covers round 27's
// fix: aws_instance's root_block_device/ebs_block_device blocks (confirmed
// against the real terraform-provider-aws schema — both expose volume_size/
// volume_type/iops/throughput) were never read at all, so a real, common
// production pattern like `root_block_device { volume_size = 100,
// volume_type = "gp3" }` — or extra data volumes declared inline via
// ebs_block_device — had that whole real EBS storage cost silently dropped
// to $0, even though pkg/cost.HourlyRate's "ec2" case has always known how
// to price resource.SizeGB/VolumeType/IOPS/Throughput on an "ec2" resource.
// root_block_device's real values must land directly on the ec2 resource's
// own SizeGB/VolumeType/IOPS/Throughput; each ebs_block_device entry must
// become its own "ebs" Children resource with the real declared IOPS/
// Throughput billed above gp3's real 3,000 IOPS/125 MiB/s free baseline
// (mirroring billedEBSIOPS/billedEBSThroughput, the same helpers
// aws_ebs_volume's own case already uses).
func TestBuildTerraformInfrastructureReadsEC2BlockDevices(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_instance.web",
						"type": "aws_instance",
						"name": "web",
						"values": {
							"instance_type": "t3.micro",
							"root_block_device": [{"volume_size": 100, "volume_type": "gp3", "iops": 4000, "throughput": 200}],
							"ebs_block_device": [
								{"device_name": "/dev/sdf", "volume_size": 50, "volume_type": "gp2"},
								{"device_name": "/dev/sdg", "volume_size": 20, "volume_type": "io2", "iops": 500}
							]
						}
					},
					{
						"address": "aws_instance.bare",
						"type": "aws_instance",
						"name": "bare",
						"values": {"instance_type": "t3.micro"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}

	var web, bare *struct {
		SizeGB     int
		VolumeType string
		IOPS       int
		Throughput float64
		Children   int
	}
	for i := range infra.Resources {
		r := infra.Resources[i]
		summary := &struct {
			SizeGB     int
			VolumeType string
			IOPS       int
			Throughput float64
			Children   int
		}{r.SizeGB, r.VolumeType, r.IOPS, r.Throughput, len(r.Children)}
		switch r.Name {
		case "web":
			web = summary
			if len(r.Children) != 2 {
				t.Fatalf("web children = %d, want 2", len(r.Children))
			}
			first, second := r.Children[0], r.Children[1]
			if first.Type != "ebs" || first.SizeGB != 50 || first.VolumeType != "gp2" || first.IOPS != 0 {
				t.Errorf("web child[0] = %+v, want ebs SizeGB=50 VolumeType=gp2 IOPS=0", first)
			}
			// io2 has no free IOPS baseline (billedEBSIOPS bills 100% of
			// the declared amount for io1/io2), unlike gp3's 3,000-IOPS
			// baseline above.
			if second.Type != "ebs" || second.SizeGB != 20 || second.VolumeType != "io2" || second.IOPS != 500 {
				t.Errorf("web child[1] = %+v, want ebs SizeGB=20 VolumeType=io2 IOPS=500", second)
			}
			if first.Name == "" || second.Name == "" {
				t.Errorf("expected non-empty child names carrying device_name, got %q / %q", first.Name, second.Name)
			}
		case "bare":
			bare = summary
		}
	}
	if web == nil {
		t.Fatal("web resource not found")
	}
	if bare == nil {
		t.Fatal("bare resource not found")
	}

	if web.SizeGB != 100 || web.VolumeType != "gp3" {
		t.Errorf("web root volume = SizeGB=%d VolumeType=%q, want SizeGB=100 VolumeType=gp3", web.SizeGB, web.VolumeType)
	}
	// gp3's real free baseline is 3,000 IOPS/125 MiB/s (billedEBSIOPS/
	// billedEBSThroughput) -- only the excess above that is billable.
	if web.IOPS != 1000 {
		t.Errorf("web root IOPS = %d, want 1000 (4000 declared - 3000 free baseline)", web.IOPS)
	}
	if web.Throughput != 75 {
		t.Errorf("web root Throughput = %v, want 75 (200 declared - 125 free baseline)", web.Throughput)
	}

	// Regression: an aws_instance with no root_block_device at all (AWS's
	// root volume size then comes from the AMI's own snapshot, unknowable
	// without a real AWS lookup) must stay exactly as unpriced as before
	// this fix -- SizeGB 0, no children -- not a guessed size.
	if bare.SizeGB != 0 || bare.VolumeType != "" || bare.Children != 0 {
		t.Errorf("bare = %+v, want zero-value (no root_block_device declared)", *bare)
	}
}

const sampleCFNWithEC2BlockDevices = `{
  "Resources": {
    "Web": {
      "Type": "AWS::EC2::Instance",
      "Properties": {
        "InstanceType": "t3.micro",
        "BlockDeviceMappings": [
          {"DeviceName": "/dev/xvda", "Ebs": {"VolumeSize": 100, "VolumeType": "gp3"}},
          {"DeviceName": "/dev/sdf", "Ebs": {"VolumeSize": 50, "VolumeType": "io1", "Iops": 300}},
          {"DeviceName": "/dev/sdg", "VirtualName": "ephemeral0"}
        ]
      }
    }
  }
}`

// TestLoadCloudFormationReadsEC2BlockDevices covers round 27's fix for
// AWS::EC2::Instance — same real, common storage cost gap as Terraform's
// aws_instance above, but CloudFormation's BlockDeviceMappings has no
// separate "this one is the root volume" field the way Terraform's
// root_block_device/ebs_block_device split does (confirmed against the
// real registry schema: every entry is structurally identical). Since AWS
// bills every EBS volume the same per-GB/type rate regardless of role,
// every entry with a real Ebs sub-object becomes its own "ebs" Children
// resource rather than guessing which one is root; an ephemeral/
// instance-store mapping (VirtualName, no Ebs sub-object at all) is
// genuinely free and must be skipped, not priced as $0-because-unknown.
func TestLoadCloudFormationReadsEC2BlockDevices(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithEC2BlockDevices), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if len(r.Children) != 2 {
		t.Fatalf("children = %d, want 2 (ephemeral mapping must be skipped)", len(r.Children))
	}
	root, extra := r.Children[0], r.Children[1]
	if root.Type != "ebs" || root.SizeGB != 100 || root.VolumeType != "gp3" {
		t.Errorf("children[0] = %+v, want ebs SizeGB=100 VolumeType=gp3", root)
	}
	if extra.Type != "ebs" || extra.SizeGB != 50 || extra.VolumeType != "io1" || extra.IOPS != 300 {
		t.Errorf("children[1] = %+v, want ebs SizeGB=50 VolumeType=io1 IOPS=300", extra)
	}
}

// TestLoadPulumiReadsEC2BlockDevices covers round 27's fix for
// aws:ec2/instance:Instance's rootBlockDevice/ebsBlockDevices — same real
// storage-cost gap as Terraform's aws_instance and CloudFormation's
// AWS::EC2::Instance above, confirmed against the real pulumi-aws schema
// (aws:ec2/InstanceRootBlockDevice and aws:ec2/InstanceEbsBlockDevice both
// carry volumeSize/volumeType/iops/throughput).
func TestLoadPulumiReadsEC2BlockDevices(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/instance:Instance::web", "type": "aws:ec2/instance:Instance", "custom": true, "inputs": {
        "instanceType": "t3.micro",
        "rootBlockDevice": {"volumeSize": 100, "volumeType": "gp3", "iops": 4000, "throughput": 200},
        "ebsBlockDevices": [
          {"deviceName": "/dev/sdf", "volumeSize": 50, "volumeType": "gp2"}
        ]
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.SizeGB != 100 || r.VolumeType != "gp3" || r.IOPS != 1000 || r.Throughput != 75 {
		t.Errorf("web root volume = SizeGB=%d VolumeType=%q IOPS=%d Throughput=%v, want SizeGB=100 VolumeType=gp3 IOPS=1000 Throughput=75", r.SizeGB, r.VolumeType, r.IOPS, r.Throughput)
	}
	if len(r.Children) != 1 {
		t.Fatalf("children = %d, want 1", len(r.Children))
	}
	if child := r.Children[0]; child.Type != "ebs" || child.SizeGB != 50 || child.VolumeType != "gp2" {
		t.Errorf("children[0] = %+v, want ebs SizeGB=50 VolumeType=gp2", child)
	}
}

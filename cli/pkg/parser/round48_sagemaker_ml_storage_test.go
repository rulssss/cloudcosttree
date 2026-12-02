package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 48: a SageMaker classic notebook instance's ML storage volume
// (volume_size) and a real-time endpoint production variant's optional ML
// storage volume (volume_size_in_gb) were never read — the parsers only
// took instance_type. Both bill per GB-month. The parsers now carry the
// declared volume size onto Resource.SizeGB (priced in
// pkg/cost.HourlyRate's sagemaker_notebook / sagemaker_endpoint cases once
// the catalog carries the per-GB-month rate).

func TestTerraformSageMakerNotebookReadsVolumeSize(t *testing.T) {
	const sample = `{
  "version": 4,
  "resources": [
    {"mode": "managed", "type": "aws_sagemaker_notebook_instance", "name": "nb", "instances": [{"attributes": {"id": "nb", "instance_type": "ml.t3.medium", "volume_size": 200}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	nb := infra.Resources[0]
	if nb.Type != "sagemaker_notebook" || nb.InstanceType != "ml.t3.medium" || nb.SizeGB != 200 {
		t.Errorf("nb = %+v, want sagemaker_notebook ml.t3.medium SizeGB=200", nb)
	}
}

func TestCloudFormationSageMakerNotebookReadsVolumeSize(t *testing.T) {
	const cfn = `{
  "Resources": {
    "NB": {"Type": "AWS::SageMaker::NotebookInstance", "Properties": {"InstanceType": "ml.t3.medium", "VolumeSizeInGB": 150}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if nb := infra.Resources[0]; nb.SizeGB != 150 {
		t.Errorf("nb = %+v, want SizeGB=150", nb)
	}
}

func TestPulumiSageMakerNotebookReadsVolumeSize(t *testing.T) {
	const stack = `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:sagemaker/notebookInstance:NotebookInstance::nb", "type": "aws:sagemaker/notebookInstance:NotebookInstance", "custom": true,
      "inputs": {"instanceType": "ml.t3.medium", "volumeSize": 100}}
  ]}
}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if nb := infra.Resources[0]; nb.SizeGB != 100 {
		t.Errorf("nb = %+v, want SizeGB=100", nb)
	}
}

func TestTerraformSageMakerEndpointReadsVariantVolumeSize(t *testing.T) {
	const sample = `{
  "version": 4,
  "resources": [
    {"mode": "managed", "type": "aws_sagemaker_endpoint_configuration", "name": "cfg", "instances": [{"attributes": {"name": "cfg", "production_variants": [
      {"instance_type": "ml.m5.xlarge", "initial_instance_count": 2, "volume_size_in_gb": 512, "variant_name": "V1"},
      {"instance_type": "ml.c5.2xlarge", "initial_instance_count": 1, "volume_size_in_gb": 128, "variant_name": "V2"}
    ]}}]},
    {"mode": "managed", "type": "aws_sagemaker_endpoint", "name": "ep", "instances": [{"attributes": {"id": "ep", "endpoint_config_name": "cfg"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	var ep model.Resource
	for _, r := range infra.Resources {
		if r.Type == "sagemaker_endpoint" {
			ep = r
		}
	}
	if ep.SizeGB != 512 || ep.Count != 2 {
		t.Errorf("endpoint = %+v, want SizeGB=512 Count=2 (variant 1)", ep)
	}
	if len(ep.Children) != 1 || ep.Children[0].SizeGB != 128 || ep.Children[0].Count != 1 {
		t.Errorf("variant child = %+v, want SizeGB=128 Count=1", ep.Children)
	}
}

package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesEMRServerless covers
// aws_emrserverless_application — previously had no case at all in any of
// the three input-format parsers (only IAM policy mappings existed for
// this resource), so a real declared application resolved to
// "emrserverless_application" via the generic type normalizer with no
// initial_capacity worker groups at all — silently $0 regardless of what
// was really declared. Each initial_capacity entry must become a synthetic
// "emrserverless_application_worker_group" child with worker_count/cpu/
// memory/disk resolved (Driver) and disk left at 0 when omitted (Executor,
// since Disk is Optional in the real schema).
func TestBuildTerraformInfrastructureResolvesEMRServerless(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_emrserverless_application.spark",
						"type": "aws_emrserverless_application",
						"name": "spark",
						"values": {
							"architecture": "ARM64",
							"initial_capacity": [
								{
									"initial_capacity_type": "Driver",
									"initial_capacity_config": [{"worker_count": 1, "worker_configuration": [{"cpu": "2 vCPU", "memory": "4 GB", "disk": "20 GB"}]}]
								},
								{
									"initial_capacity_type": "Executor",
									"initial_capacity_config": [{"worker_count": 3, "worker_configuration": [{"cpu": "4 vCPU", "memory": "8 GB"}]}]
								}
							]
						}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	app := infra.Resources[0]
	if app.Type != "emrserverless_application" || app.EMRServerlessArchitecture != "ARM64" {
		t.Fatalf("app = %+v, want Type=emrserverless_application EMRServerlessArchitecture=ARM64", app)
	}
	if len(app.Children) != 2 {
		t.Fatalf("len(app.Children) = %d, want 2", len(app.Children))
	}
	driver := app.Children[0]
	if driver.Type != "emrserverless_application_worker_group" || driver.Name != "Driver" ||
		driver.Count != 1 || driver.EMRServerlessWorkerVCPU != 2 || driver.EMRServerlessWorkerMemoryGB != 4 || driver.EMRServerlessWorkerDiskGB != 20 || driver.EMRServerlessArchitecture != "ARM64" {
		t.Errorf("driver = %+v, want Count=1 VCPU=2 MemoryGB=4 DiskGB=20 Architecture=ARM64", driver)
	}
	executor := app.Children[1]
	if executor.Type != "emrserverless_application_worker_group" || executor.Name != "Executor" ||
		executor.Count != 3 || executor.EMRServerlessWorkerVCPU != 4 || executor.EMRServerlessWorkerMemoryGB != 8 || executor.EMRServerlessWorkerDiskGB != 0 {
		t.Errorf("executor = %+v, want Count=3 VCPU=4 MemoryGB=8 DiskGB=0 (Disk omitted)", executor)
	}
}

const sampleCFNWithEMRServerlessApplication = `{
  "Resources": {
    "MyApp": {
      "Type": "AWS::EMRServerless::Application",
      "Properties": {
        "Architecture": "X86_64",
        "InitialCapacity": [
          {"Key": "Driver", "Value": {"WorkerCount": 1, "WorkerConfiguration": {"Cpu": "2 vCPU", "Memory": "4 GB", "Disk": "20 GB"}}},
          {"Key": "Executor", "Value": {"WorkerCount": 3, "WorkerConfiguration": {"Cpu": "4 vCPU", "Memory": "8 GB"}}}
        ]
      }
    }
  }
}`

func TestLoadCloudFormationMapsEMRServerlessApplication(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithEMRServerlessApplication), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	app := infra.Resources[0]
	if app.Type != "emrserverless_application" || app.EMRServerlessArchitecture != "X86_64" {
		t.Fatalf("MyApp = %+v, want Type=emrserverless_application EMRServerlessArchitecture=X86_64", app)
	}
	if len(app.Children) != 2 {
		t.Fatalf("len(app.Children) = %d, want 2", len(app.Children))
	}
	driver := app.Children[0]
	if driver.Name != "Driver" || driver.Count != 1 || driver.EMRServerlessWorkerVCPU != 2 || driver.EMRServerlessWorkerMemoryGB != 4 || driver.EMRServerlessWorkerDiskGB != 20 {
		t.Errorf("driver = %+v, want Count=1 VCPU=2 MemoryGB=4 DiskGB=20", driver)
	}
	executor := app.Children[1]
	if executor.Name != "Executor" || executor.Count != 3 || executor.EMRServerlessWorkerVCPU != 4 || executor.EMRServerlessWorkerMemoryGB != 8 || executor.EMRServerlessWorkerDiskGB != 0 {
		t.Errorf("executor = %+v, want Count=3 VCPU=4 MemoryGB=8 DiskGB=0", executor)
	}
}

func TestLoadPulumiMapsEMRServerlessApplication(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:emrserverless/application:Application::spark", "type": "aws:emrserverless/application:Application", "custom": true, "inputs": {
        "architecture": "ARM64",
        "initialCapacities": [
          {"initialCapacityType": "Driver", "initialCapacityConfig": {"workerCount": 1, "workerConfiguration": {"cpu": "2 vCPU", "memory": "4 GB", "disk": "20 GB"}}},
          {"initialCapacityType": "Executor", "initialCapacityConfig": {"workerCount": 3, "workerConfiguration": {"cpu": "4 vCPU", "memory": "8 GB"}}}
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
	app := infra.Resources[0]
	if app.Type != "emrserverless_application" || app.EMRServerlessArchitecture != "ARM64" {
		t.Fatalf("spark = %+v, want Type=emrserverless_application EMRServerlessArchitecture=ARM64", app)
	}
	if len(app.Children) != 2 {
		t.Fatalf("len(app.Children) = %d, want 2", len(app.Children))
	}
	driver := app.Children[0]
	if driver.Name != "Driver" || driver.Count != 1 || driver.EMRServerlessWorkerVCPU != 2 || driver.EMRServerlessWorkerMemoryGB != 4 || driver.EMRServerlessWorkerDiskGB != 20 {
		t.Errorf("driver = %+v, want Count=1 VCPU=2 MemoryGB=4 DiskGB=20", driver)
	}
	executor := app.Children[1]
	if executor.Name != "Executor" || executor.Count != 3 || executor.EMRServerlessWorkerVCPU != 4 || executor.EMRServerlessWorkerMemoryGB != 8 || executor.EMRServerlessWorkerDiskGB != 0 {
		t.Errorf("executor = %+v, want Count=3 VCPU=4 MemoryGB=8 DiskGB=0", executor)
	}
}

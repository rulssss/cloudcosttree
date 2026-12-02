package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesEBSIOPSThroughput covers
// aws_ebs_volume's real iops/throughput attributes, which no parser used to
// read at all even though pkg/cost.PriceCatalog's generic IOPS/Throughput
// surcharge already had somewhere to put them (see pkg/cost/prices.go's
// generic surcharge after the HourlyRate switch). gp3 only bills the real
// excess above its free 3,000 IOPS/125 MiB/s baseline (confirmed against
// AWS's own EBS docs) -- io1 bills the full declared amount, no baseline.
func TestBuildTerraformInfrastructureResolvesEBSIOPSThroughput(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_ebs_volume.gp3",
						"type": "aws_ebs_volume",
						"name": "gp3",
						"values": {"type": "gp3", "size": 100, "iops": 4000, "throughput": 200}
					},
					{
						"address": "aws_ebs_volume.io1",
						"type": "aws_ebs_volume",
						"name": "io1",
						"values": {"type": "io1", "size": 100, "iops": 5000}
					},
					{
						"address": "aws_ebs_volume.gp2",
						"type": "aws_ebs_volume",
						"name": "gp2",
						"values": {"type": "gp2", "size": 100}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]int{}
	for i, r := range infra.Resources {
		byName[r.Name] = i
	}

	gp3 := infra.Resources[byName["gp3"]]
	if gp3.IOPS != 1000 { // 4000 declared - 3000 free baseline
		t.Errorf("gp3 IOPS = %d, want 1000 (excess above free baseline)", gp3.IOPS)
	}
	if gp3.Throughput != 75 { // 200 declared - 125 free baseline
		t.Errorf("gp3 Throughput = %v, want 75 (excess above free baseline)", gp3.Throughput)
	}

	io1 := infra.Resources[byName["io1"]]
	if io1.IOPS != 5000 { // io1 has no free baseline, bills 100%
		t.Errorf("io1 IOPS = %d, want 5000 (no free baseline for io1)", io1.IOPS)
	}

	gp2 := infra.Resources[byName["gp2"]]
	if gp2.IOPS != 0 || gp2.Throughput != 0 {
		t.Errorf("gp2 IOPS/Throughput = %d/%v, want 0/0 (gp2 has no separately billed IOPS/throughput)", gp2.IOPS, gp2.Throughput)
	}
}

// TestBuildTerraformInfrastructureResolvesRDSIOPSThroughput covers
// aws_db_instance's real iops/storage_throughput attributes and the
// engine+size-dependent gp3 baseline confirmed against AWS's RDS storage
// docs: MySQL/MariaDB/PostgreSQL/Db2 jump to a 12,000 IOPS/500 MiB/s free
// baseline at 400+ GiB allocated storage; below that (and for SQL Server at
// any size) the baseline stays 3,000 IOPS/125 MiB/s.
func TestBuildTerraformInfrastructureResolvesRDSIOPSThroughput(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_db_instance.small",
						"type": "aws_db_instance",
						"name": "small",
						"values": {
							"instance_class": "db.r6g.large", "engine": "mysql", "storage_type": "gp3",
							"allocated_storage": 100, "iops": 4000, "storage_throughput": 200
						}
					},
					{
						"address": "aws_db_instance.striped",
						"type": "aws_db_instance",
						"name": "striped",
						"values": {
							"instance_class": "db.r6g.large", "engine": "mysql", "storage_type": "gp3",
							"allocated_storage": 500, "iops": 13000, "storage_throughput": 600
						}
					},
					{
						"address": "aws_db_instance.sqlserver",
						"type": "aws_db_instance",
						"name": "sqlserver",
						"values": {
							"instance_class": "db.r6g.large", "engine": "sqlserver-ee", "storage_type": "gp3",
							"allocated_storage": 500, "iops": 4000, "storage_throughput": 200
						}
					},
					{
						"address": "aws_db_instance.io1",
						"type": "aws_db_instance",
						"name": "io1db",
						"values": {
							"instance_class": "db.r6g.large", "engine": "postgres", "storage_type": "io1",
							"allocated_storage": 100, "iops": 5000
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
	byName := map[string]int{}
	for i, r := range infra.Resources {
		byName[r.Name] = i
	}

	small := infra.Resources[byName["small"]]
	if small.IOPS != 1000 { // below 400GiB threshold: 4000-3000
		t.Errorf("small IOPS = %d, want 1000", small.IOPS)
	}
	if small.Throughput != 75 { // 200-125
		t.Errorf("small Throughput = %v, want 75", small.Throughput)
	}

	striped := infra.Resources[byName["striped"]]
	if striped.IOPS != 1000 { // at/above 400GiB threshold: 13000-12000
		t.Errorf("striped IOPS = %d, want 1000 (12,000 IOPS striped baseline)", striped.IOPS)
	}
	if striped.Throughput != 100 { // 600-500
		t.Errorf("striped Throughput = %v, want 100 (500 MiB/s striped baseline)", striped.Throughput)
	}

	sqlserver := infra.Resources[byName["sqlserver"]]
	if sqlserver.IOPS != 1000 { // SQL Server never stripes: still the 3000/125 baseline even at 500GiB
		t.Errorf("sqlserver IOPS = %d, want 1000 (SQL Server never stripes)", sqlserver.IOPS)
	}
	if sqlserver.Throughput != 75 {
		t.Errorf("sqlserver Throughput = %v, want 75 (SQL Server never stripes)", sqlserver.Throughput)
	}

	io1db := infra.Resources[byName["io1db"]]
	if io1db.IOPS != 5000 { // io1 has no free baseline on RDS either
		t.Errorf("io1db IOPS = %d, want 5000 (no free baseline for RDS io1)", io1db.IOPS)
	}
}

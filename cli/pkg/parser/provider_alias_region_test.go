package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesAliasedProviderRegion covers a
// real multi-region Terraform pattern this tool used to get silently
// wrong: a resource declared with `provider = aws.eu` (no region/
// availability_zone attribute of its own, the common case for most AWS
// resource types) must resolve to the ALIASED provider's own declared
// region, not the plan's single unaliased default provider's region.
// Before regionForProviderKey existed, every resource without its own
// region/AZ attribute silently inherited the one default region
// regardless of which provider block it actually used.
func TestBuildTerraformInfrastructureResolvesAliasedProviderRegion(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_db_instance.primary",
						"type": "aws_db_instance",
						"name": "primary",
						"provider_config_key": "aws",
						"values": {"instance_class": "db.m5.large"}
					},
					{
						"address": "aws_db_instance.replica",
						"type": "aws_db_instance",
						"name": "replica",
						"provider_config_key": "aws.eu",
						"values": {"instance_class": "db.m5.large"}
					}
				]
			}
		},
		"configuration": {
			"provider_config": {
				"aws": {
					"name": "aws",
					"expressions": {"region": {"constant_value": "us-east-1"}}
				},
				"aws.eu": {
					"name": "aws",
					"expressions": {"region": {"constant_value": "eu-west-1"}}
				}
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2", len(infra.Resources))
	}

	byName := map[string]string{}
	for _, r := range infra.Resources {
		byName[r.Name] = r.Region
	}
	if byName["primary"] != "us-east-1" {
		t.Errorf("primary Region = %q, want %q", byName["primary"], "us-east-1")
	}
	if byName["replica"] != "eu-west-1" {
		t.Errorf("replica Region = %q, want %q (its own aws.eu provider's region, not the default provider's)", byName["replica"], "eu-west-1")
	}
}

// TestBuildTerraformInfrastructureResolvesAliasedProviderRegionForChildModule
// covers the same case for a resource inside a child module using an alias
// passed down from the root via the module call's `providers = {...}`
// argument -- Terraform stamps its provider_config_key as
// "module.<address>:aws.eu" in that case, while the alias itself is still
// only ever declared at root scope.
func TestBuildTerraformInfrastructureResolvesAliasedProviderRegionForChildModule(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [],
				"child_modules": [
					{
						"address": "module.euro_db",
						"resources": [
							{
								"address": "module.euro_db.aws_db_instance.replica",
								"type": "aws_db_instance",
								"name": "replica",
								"provider_config_key": "module.euro_db:aws.eu",
								"values": {"instance_class": "db.m5.large"}
							}
						]
					}
				]
			}
		},
		"configuration": {
			"provider_config": {
				"aws.eu": {
					"name": "aws",
					"expressions": {"region": {"constant_value": "eu-west-1"}}
				}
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
	if infra.Resources[0].Region != "eu-west-1" {
		t.Errorf("Region = %q, want %q (root-declared alias resolved through the module-qualified provider_config_key)", infra.Resources[0].Region, "eu-west-1")
	}
}

// TestBuildTerraformInfrastructureKeepsChildOwnRegionAcrossDependsOn covers
// a real regression risk in normalizeResource: buildResourceTree nests a
// resource as another's Children not just for genuine same-region VPC
// furniture, but also whenever it has an explicit depends_on pointing at
// another resource (a real, if uncommon, cross-region pattern -- e.g. a DR
// replica ordered after its primary via depends_on). normalizeResource must
// keep that child's own already-resolved region (from its aliased provider)
// instead of overwriting it with its dependency's region.
func TestBuildTerraformInfrastructureKeepsChildOwnRegionAcrossDependsOn(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_instance.primary",
						"type": "aws_instance",
						"name": "primary",
						"provider_config_key": "aws",
						"values": {"instance_type": "m5.large"}
					},
					{
						"address": "aws_db_instance.dr_replica",
						"type": "aws_db_instance",
						"name": "dr_replica",
						"provider_config_key": "aws.eu",
						"values": {"instance_class": "db.m5.large"},
						"depends_on": ["aws_instance.primary"]
					}
				]
			}
		},
		"configuration": {
			"provider_config": {
				"aws": {
					"name": "aws",
					"expressions": {"region": {"constant_value": "us-east-1"}}
				},
				"aws.eu": {
					"name": "aws",
					"expressions": {"region": {"constant_value": "eu-west-1"}}
				}
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	// normalizeResource (called by LoadInfrastructure, not
	// buildTerraformInfrastructure itself) is where the regression this test
	// covers actually lives, so it must be applied explicitly here.
	infra = normalizeInfrastructure(infra)
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1 (dr_replica should be nested under primary via depends_on)", len(infra.Resources))
	}

	root := infra.Resources[0]
	if root.Region != "us-east-1" {
		t.Fatalf("root Region = %q, want %q", root.Region, "us-east-1")
	}
	if len(root.Children) != 1 {
		t.Fatalf("len(root.Children) = %d, want 1", len(root.Children))
	}
	if root.Children[0].Region != "eu-west-1" {
		t.Errorf("child Region = %q, want %q (its own aws.eu provider's region, not overwritten by its depends_on parent's region)", root.Children[0].Region, "eu-west-1")
	}
}

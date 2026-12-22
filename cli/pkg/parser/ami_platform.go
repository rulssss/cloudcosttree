package parser

import (
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// eksAMITypeOS maps an EKS managed node group's ami_type (Terraform
// aws_eks_node_group.ami_type, CloudFormation AWS::EKS::Nodegroup AmiType,
// Pulumi aws:eks/nodeGroup:NodeGroup amiType) to the operating system its
// instances are billed as.
//
// Confirmed live (2026-12-22, us-east-1 DescribeImages on the AMIs each
// family resolves to): the EKS-optimized Windows Server AMIs carry usage
// operation RunInstances:0002 (Windows, license included), the AL2023 and
// Bottlerocket ones RunInstances (Linux/UNIX). Unset means AWS's default
// family (Amazon Linux), so Linux too.
//
// Linux is returned as "" (known true): the model's convention for the
// Linux rate. Writing "linux" instead would split otherwise identical
// instances into separate groups wherever OS is part of a key
// (pro/finopsusage/discount_coverage.go groups EC2 by the raw OS).
//
// known is false for CUSTOM (the image comes from the launch template) and
// for any family this mapping doesn't recognise yet: the caller leaves the
// OS unset there rather than guessing.
func eksAMITypeOS(amiType string) (os string, known bool) {
	t := strings.ToUpper(strings.TrimSpace(amiType))
	switch {
	case t == "":
		return "", true
	case strings.HasPrefix(t, "WINDOWS_"):
		return "windows", true
	case strings.HasPrefix(t, "AL2_"), strings.HasPrefix(t, "AL2023_"), strings.HasPrefix(t, "BOTTLEROCKET_"):
		return "", true
	default:
		return "", false
	}
}

// amiPlatform is what an AMI is billed as: os is the catalog OS key
// ("" = Linux, "windows", "rhel", "sles"); unsupported, when non-empty, is
// the AMI's platform_details for a license the catalog has no rate for.
type amiPlatform struct {
	os          string
	unsupported string
}

// amiUsageOperationOS maps an AMI's usage_operation billing code to the
// catalog OS key. Codes from AWS's "AMI billing information fields" table,
// checked against real DescribeImages output on 2026-12-22 (AL2023, RHEL 9,
// SLES 15, Windows Server 2022, Windows + SQL Standard, Ubuntu Pro).
// RunInstances:00g0 (Red Hat BYOL) bills as Linux/UNIX per that table.
var amiUsageOperationOS = map[string]string{
	"RunInstances":      "",
	"RunInstances:00g0": "",
	"RunInstances:0002": "windows",
	"RunInstances:0010": "rhel",
	"RunInstances:000g": "sles",
}

// platformFromUsageOperation reads an aws_ami data source's usage_operation
// (and platform_details, for the message). Any code missing from
// amiUsageOperationOS (SQL Server, RHEL with HA, Ubuntu Pro, Windows
// BYOL...) is unsupported, never mapped to its base OS: pricing it at the
// plain Windows/RHEL/Linux rate would be a guess. ok is false when the
// data source carries no usage_operation at all (an older provider).
func platformFromUsageOperation(op, details string) (amiPlatform, bool) {
	op = strings.TrimSpace(op)
	if op == "" {
		return amiPlatform{}, false
	}
	if os, ok := amiUsageOperationOS[op]; ok {
		return amiPlatform{os: os}, true
	}
	details = strings.TrimSpace(details)
	if details == "" {
		details = "usage operation " + op
	}
	return amiPlatform{unsupported: details}, true
}

// platformFromPublicAMIParameter reads the OS from the path of one of AWS's
// public AMI parameters, written as a bare path, "resolve:ssm:<path>"
// (Terraform launch templates) or "{{resolve:ssm:<path>}}"
// (CloudFormation), with or without a ":<version>" suffix. Only families
// whose billing code was checked live (2026-12-22, us-east-1, by resolving
// the parameter and describing the image) are recognised; any other path
// returns ok false and the instance stays assumed Linux, with the note.
func platformFromPublicAMIParameter(ref string) (amiPlatform, bool) {
	p := strings.TrimSpace(ref)
	p = strings.TrimPrefix(p, "{{")
	p = strings.TrimSuffix(p, "}}")
	p = strings.TrimPrefix(p, "resolve:ssm:")
	if i := strings.LastIndex(p, ":"); i > 0 {
		p = p[:i] // ":<version>" or ":<label>"
	}
	if !strings.HasPrefix(p, "/aws/service/") {
		return amiPlatform{}, false
	}
	rest := strings.TrimPrefix(p, "/aws/service/")
	lower := strings.ToLower(rest)
	switch {
	case strings.HasPrefix(lower, "ami-windows-latest/"):
		// Only Windows Server images live here (205 names on 2026-12-22),
		// plain (RunInstances:0002) or with SQL Server (unsupported).
		if strings.Contains(lower, "sql") {
			return amiPlatform{unsupported: "Windows with SQL Server (" + strings.TrimPrefix(rest, "ami-windows-latest/") + ")"}, true
		}
		return amiPlatform{os: "windows"}, true
	case strings.HasPrefix(lower, "ami-amazon-linux-latest/"),
		strings.HasPrefix(lower, "ecs/optimized-ami/amazon-linux"),
		strings.HasPrefix(lower, "bottlerocket/"),
		strings.HasPrefix(lower, "canonical/ubuntu/server/"),
		strings.HasPrefix(lower, "canonical/ubuntu/eks/"):
		return amiPlatform{}, true
	case strings.HasPrefix(lower, "eks/optimized-ami/"):
		// /aws/service/eks/optimized-ami/<version>/amazon-linux-2[023][-arm64|-gpu]/...
		parts := strings.Split(lower, "/")
		if len(parts) > 3 && strings.HasPrefix(parts[3], "amazon-linux") {
			return amiPlatform{}, true
		}
		return amiPlatform{}, false
	case strings.HasPrefix(lower, "canonical/ubuntu/pro-server/"),
		strings.HasPrefix(lower, "canonical/ubuntu/eks-pro/"):
		return amiPlatform{unsupported: "Ubuntu Pro"}, true
	case strings.HasPrefix(lower, "suse/sles/"):
		return amiPlatform{os: "sles"}, true
	}
	return amiPlatform{}, false
}

// amiPlatformIndex maps an AMI ID to what it's billed as, from the data
// sources Terraform read: data "aws_ami" (its id, by usage_operation) and
// data "aws_ssm_parameter" (its value, by the public parameter path in its
// name). An ID two sources disagree on is dropped (unknown).
type amiPlatformIndex map[string]amiPlatform

func buildAMIPlatformIndex(data []terraformResource) amiPlatformIndex {
	idx := amiPlatformIndex{}
	conflict := map[string]bool{}
	add := func(id string, p amiPlatform) {
		id = strings.TrimSpace(id)
		if id == "" || conflict[id] {
			return
		}
		if prev, ok := idx[id]; ok && prev != p {
			delete(idx, id)
			conflict[id] = true
			return
		}
		idx[id] = p
	}
	for _, r := range data {
		if r.Mode != "" && r.Mode != "data" {
			continue
		}
		switch r.Type {
		case "aws_ami":
			if p, ok := platformFromUsageOperation(getString(r.Values, "usage_operation"), getString(r.Values, "platform_details")); ok {
				id := getString(r.Values, "id")
				if id == "" {
					id = getString(r.Values, "image_id")
				}
				add(id, p)
			}
		case "aws_ssm_parameter":
			value := getString(r.Values, "value")
			if value == "" {
				value = getString(r.Values, "insecure_value")
			}
			if p, ok := platformFromPublicAMIParameter(getString(r.Values, "name")); ok {
				add(value, p)
			}
		}
	}
	return idx
}

// dataSourcesOf returns the data sources in a module tree (a plan's
// prior_state: the ones Terraform read while planning).
func dataSourcesOf(mod *terraformModule) []terraformResource {
	if mod == nil {
		return nil
	}
	var out []terraformResource
	for _, r := range flattenTerraformResources(mod) {
		if r.Mode == "data" {
			out = append(out, r)
		}
	}
	return out
}

// applyEC2AMIPlatforms sets OS / OSUnsupported / OSAssumed on every "ec2"
// node whose parser recorded an ImageID, and clears ImageID. An ID the
// index knows, or a public SSM parameter path, gives the platform; anything
// else (a literal AMI ID no data source in this plan read, a private
// parameter) is priced as Linux with OSAssumed set, so the report says so.
// An OS already set (EKS ami_type, Lightsail, Capacity Reservation) is
// never overwritten.
func applyEC2AMIPlatforms(resources []model.Resource, idx amiPlatformIndex) {
	for i := range resources {
		r := &resources[i]
		if r.Type == "ec2" && r.ImageID != "" {
			if r.OS == "" && r.OSUnsupported == "" {
				if p, ok := idx[strings.TrimSpace(r.ImageID)]; ok {
					r.OS, r.OSUnsupported, r.OSAssumed = p.os, p.unsupported, false
				} else if p, ok := platformFromPublicAMIParameter(r.ImageID); ok {
					r.OS, r.OSUnsupported, r.OSAssumed = p.os, p.unsupported, false
				} else {
					r.OSAssumed = true
				}
			}
			r.ImageID = ""
		}
		applyEC2AMIPlatforms(r.Children, idx)
	}
}

// setEKSNodeGroupOS sets a managed node group's OS fields. A launch
// template with its own image_id runs that AMI (AWS requires ami_type to be
// CUSTOM or omitted then), so the image wins; otherwise ami_type decides.
// Neither known: Linux rate, disclosed (OSAssumed).
func setEKSNodeGroupOS(r *model.Resource, amiType, launchTemplateImage string) {
	custom := strings.EqualFold(strings.TrimSpace(amiType), "CUSTOM")
	if launchTemplateImage != "" && (custom || strings.TrimSpace(amiType) == "") {
		r.ImageID = launchTemplateImage
		return
	}
	if os, known := eksAMITypeOS(amiType); known && !custom {
		r.OS = os
		return
	}
	r.OSAssumed = true
}

// cfnLaunchTemplateRef returns the logical ID a CloudFormation launch
// template specification points at through {"Ref": ...} on its id or name
// property (the property names differ by resource type), "" otherwise.
func cfnLaunchTemplateRef(spec map[string]interface{}, idKey, nameKey string) string {
	raw, ok := spec[idKey]
	if !ok {
		raw, ok = spec[nameKey]
	}
	if !ok {
		return ""
	}
	logicalRef, _ := cfnRefLogicalID(raw)
	return logicalRef
}

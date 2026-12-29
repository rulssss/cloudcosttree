package parser

import (
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Public IPv4 addresses AWS assigns on its own (model.Resource.PublicIPv4Count).
// They are billed like an Elastic IP but no resource stands for them. The VPC
// pricing page counts them on load balancers, ECS and RDS; an EC2 instance's
// own is model.Resource.PublicIPv4.

// unknownValue stands for an attribute that is written but can't be resolved.
const unknownValue = "(unknown)"

// lbAddresses says how many addresses a load balancer uses.
type lbAddresses struct {
	// kind is "alb", "nlb", "elb" or "gwlb".
	kind string
	// internal: it only has private addresses.
	internal bool
	// ipAddressType is ip_address_type ("" when not declared).
	ipAddressType string
	// zones is how many subnets or Availability Zones it is enabled in, 0
	// when that can't be read.
	zones int
}

// count is one address per enabled zone. Unknown zones count as the fewest AWS
// accepts: two for an Application Load Balancer, one for the others.
func (l lbAddresses) count() int {
	if l.internal || l.kind == "gwlb" || strings.EqualFold(l.ipAddressType, "dualstack-without-public-ipv4") {
		return 0
	}
	return max(l.zones, cost.MinLoadBalancerIPv4s(l.kind))
}

func isLoadBalancerKind(t string) bool {
	return t == "alb" || t == "nlb" || t == "elb" || t == "gwlb"
}

// terraformPublicIPv4Count reads it from a resource's own values. A load
// balancer's "internal" that isn't there was not declared (AWS's default is
// internet-facing); one that is there and isn't a boolean is unknown (the
// static scan's unknownValue).
func terraformPublicIPv4Count(kind string, values map[string]interface{}) int {
	switch {
	case isLoadBalancerKind(kind):
		raw, declared := values["internal"]
		internal, known := raw.(bool)
		if declared && raw != nil && !known {
			return 0
		}
		mappings := getBlockList(values, "subnet_mapping")
		for _, m := range mappings {
			if getString(m, "allocation_id") != "" {
				return 0 // its Elastic IPs are resources of their own
			}
		}
		// The provider fills in both forms once it is created.
		zones := max(len(getStringList(values, "subnets")), len(mappings), len(getStringList(values, "availability_zones")))
		return lbAddresses{kind, internal, getString(values, "ip_address_type"), zones}.count()
	case kind == "ecs_service" && !strings.EqualFold(getString(values, "launch_type"), "EC2"):
		if getBool(getNestedBlock(values, "network_configuration"), "assign_public_ip") {
			return 1
		}
	case kind == "rds" || kind == "rds_cluster_instance":
		if getBool(values, "publicly_accessible") {
			return 1
		}
	}
	return 0
}

// loadBalancerIPv4Counts corrects terraformPublicIPv4Count with what only a
// plan's configuration says, for the load balancers it still has to create: the
// subnets they name (their ids are unknown, the references aren't), an
// "internal" that is declared but unknown, and Elastic IPs of their own.
func loadBalancerIPv4Counts(show terraformShow) map[string]int {
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	if len(configIndex) == 0 || show.PlannedValues.RootModule == nil {
		return nil
	}
	flat := flattenTerraformResources(show.PlannedValues.RootModule)
	subnets := plannedRefIndex{}
	for _, r := range flat {
		if r.Type == "aws_subnet" {
			subnets.add(r.Address)
		}
	}
	out := map[string]int{}
	for _, r := range flat {
		kind := ""
		switch r.Type {
		case "aws_lb", "aws_alb":
			kind = "alb"
			switch strings.ToLower(getString(r.Values, "load_balancer_type")) {
			case "network":
				kind = "nlb"
			case "gateway":
				kind = "gwlb"
			}
		case "aws_elb":
			kind = "elb"
		default:
			continue
		}
		cr, ok := configIndex[stripAllIndexes(r.Address)]
		if !ok {
			continue
		}
		internal, known := r.Values["internal"].(bool)
		if expr, declared := cr.Expressions["internal"]; declared && !known && (expr.ConstantValue != nil || len(expr.References) > 0) {
			out[r.Address] = 0
			continue
		}
		refs := cr.Expressions["subnets"].References
		ownAddresses := false
		for _, m := range cr.Expressions["subnet_mapping"].NestedBlocks {
			refs = append(refs, m["subnet_id"].References...)
			if e := m["allocation_id"]; e.ConstantValue != nil || len(e.References) > 0 {
				ownAddresses = true
			}
		}
		if ownAddresses {
			out[r.Address] = 0
			continue
		}
		named := map[string]bool{}
		for _, ref := range refs {
			if ref, ok := referencedResourceAddress(terraformExpression{References: []string{ref}}, "aws_subnet"); ok {
				for _, s := range subnets.candidates(r.Address, ref) {
					named[s] = true
				}
			}
		}
		zones := max(len(named), len(getStringList(r.Values, "subnets")), len(getBlockList(r.Values, "subnet_mapping")), len(getStringList(r.Values, "availability_zones")))
		out[r.Address] = lbAddresses{kind, internal, getString(r.Values, "ip_address_type"), zones}.count()
	}
	return out
}

func applyLoadBalancerIPv4Counts(resources []model.Resource, counts map[string]int) {
	for i := range resources {
		if n, ok := counts[resources[i].Address]; ok && isLoadBalancerKind(resources[i].Type) {
			resources[i].PublicIPv4Count = n
		}
		applyLoadBalancerIPv4Counts(resources[i].Children, counts)
	}
}

// cfnPublicIPv4Count is terraformPublicIPv4Count for a CloudFormation resource
// of type typ converted to kind.
func cfnPublicIPv4Count(typ, kind string, props, params map[string]interface{}) int {
	switch typ {
	case "AWS::ElasticLoadBalancingV2::LoadBalancer", "AWS::ElasticLoadBalancing::LoadBalancer":
		scheme := cfnString(props, params, "Scheme")
		if _, declared := props["Scheme"]; declared && scheme == "" {
			return 0
		}
		zones := max(cfnStringListLen(props, params, "Subnets"), cfnStringListLen(props, params, "AvailabilityZones"))
		mappings := cfnMapList(props, params, "SubnetMappings")
		for _, m := range mappings {
			if _, own := m["AllocationId"]; own {
				return 0 // its Elastic IPs are resources of their own
			}
		}
		return lbAddresses{kind, strings.EqualFold(scheme, "internal"), cfnString(props, params, "IpAddressType"), max(zones, len(mappings))}.count()
	case "AWS::ECS::Service":
		if strings.EqualFold(cfnString(props, params, "LaunchType"), "EC2") {
			return 0 // assigning one is only for Fargate
		}
		vpc := cfnNestedMap(cfnNestedMap(props, "NetworkConfiguration"), "AwsvpcConfiguration")
		if strings.EqualFold(cfnString(vpc, params, "AssignPublicIp"), "ENABLED") {
			return 1
		}
	case "AWS::RDS::DBInstance":
		if cfnBool(props, params, "PubliclyAccessible") {
			return 1
		}
	}
	return 0
}

// pulumiPublicIPv4Count is terraformPublicIPv4Count for a Pulumi resource.
func pulumiPublicIPv4Count(kind string, inputs map[string]interface{}) int {
	switch {
	case isLoadBalancerKind(kind):
		if raw, declared := inputs["internal"]; declared {
			if _, known := raw.(bool); !known {
				return 0
			}
		}
		mappings := pulumiMapList(inputs, "subnetMappings")
		for _, m := range mappings {
			if _, own := m["allocationId"]; own {
				return 0 // its Elastic IPs are resources of their own
			}
		}
		zones := max(pulumiStringListLen(inputs, "subnets"), pulumiStringListLen(inputs, "availabilityZones"), len(mappings))
		return lbAddresses{kind, pulumiBool(inputs, "internal"), pulumiString(inputs, "ipAddressType"), zones}.count()
	case kind == "ecs_service" && !strings.EqualFold(pulumiString(inputs, "launchType"), "EC2"):
		if pulumiBool(pulumiNestedMap(inputs, "networkConfiguration"), "assignPublicIp") {
			return 1
		}
	case kind == "rds" || kind == "rds_cluster_instance":
		if pulumiBool(inputs, "publiclyAccessible") {
			return 1
		}
	}
	return 0
}

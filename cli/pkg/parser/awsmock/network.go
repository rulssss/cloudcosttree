package awsmock

import (
	"encoding/xml"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// The single-resource network lookups (data "aws_vpc", "aws_subnet",
// "aws_security_group") are answered with ONE stand-in resource built from
// the request's own IDs and filters: their IDs and attributes feed other
// resources' arguments, never a price. Their plural data sources
// ("aws_vpcs", "aws_subnets", "aws_security_groups", "aws_route_tables")
// send the very same requests but turn the result COUNT into resources, so
// the caller blocks the action (Config.BlockedEC2Actions) whenever the
// configuration has one of them.

type tag struct {
	Key   string `xml:"key"`
	Value string `xml:"value"`
}

// lookupSeed is a stable string for a request: same lookup, same IDs.
func lookupSeed(region string, v url.Values) string {
	keys := make([]string, 0, len(v))
	for k := range v {
		if k != "Version" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(region)
	for _, k := range keys {
		b.WriteString("|" + k + "=" + strings.Join(v[k], ","))
	}
	return b.String()
}

// exact is the single literal value a request gives for any of names
// (filter names, or an indexed ID list like "VpcId"), "" if none or a
// pattern.
func exact(v url.Values, fs []filter, names ...string) string {
	for _, n := range names {
		if list := indexedList(v, n); len(list) == 1 && !hasWildcard(list[0]) {
			return list[0]
		}
		for _, f := range fs {
			if f.name == n && len(f.values) == 1 && !hasWildcard(f.values[0]) {
				return f.values[0]
			}
		}
	}
	return ""
}

// tagsFrom turns tag:Key=Value filters into the resource's tags, so a
// lookup by tag returns a resource that has it.
func tagsFrom(fs []filter) []tag {
	var out []tag
	for _, f := range fs {
		if strings.HasPrefix(f.name, "tag:") && len(f.values) == 1 && !hasWildcard(f.values[0]) {
			out = append(out, tag{Key: strings.TrimPrefix(f.name, "tag:"), Value: f.values[0]})
		}
	}
	return out
}

// singleIDList is false when the request names more than one ID: that is
// a plural lookup whatever data source sent it.
func singleIDList(v url.Values, name string) bool { return len(indexedList(v, name)) <= 1 }

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// ---- VPC -------------------------------------------------------------------

type vpcItem struct {
	VpcID           string `xml:"vpcId"`
	OwnerID         string `xml:"ownerId"`
	State           string `xml:"state"`
	CidrBlock       string `xml:"cidrBlock"`
	CidrAssociation []struct {
		CidrBlock     string `xml:"cidrBlock"`
		AssociationID string `xml:"associationId"`
		State         string `xml:"cidrBlockState>state"`
	} `xml:"cidrBlockAssociationSet>item"`
	DhcpOptionsID   string `xml:"dhcpOptionsId"`
	InstanceTenancy string `xml:"instanceTenancy"`
	IsDefault       bool   `xml:"isDefault"`
	Tags            []tag  `xml:"tagSet>item,omitempty"`
}

type describeVpcsResponse struct {
	XMLName   xml.Name  `xml:"DescribeVpcsResponse"`
	Xmlns     string    `xml:"xmlns,attr"`
	RequestID string    `xml:"requestId"`
	Items     []vpcItem `xml:"vpcSet>item"`
}

func (s *Server) describeVpcs(region string, v url.Values) (interface{}, bool) {
	if !singleIDList(v, "VpcId") {
		return nil, false
	}
	fs := filters(v)
	isDefault := strings.EqualFold(exact(v, fs, "isDefault", "is-default"), "true")
	cidr := exact(v, fs, "cidr", "cidr-block-association.cidr-block", "cidrBlock")
	if cidr == "" {
		cidr = "10.0.0.0/16"
		if isDefault {
			cidr = "172.31.0.0/16"
		}
	}
	seed := lookupSeed(region, v)
	item := vpcItem{
		VpcID:           orDefault(exact(v, fs, "VpcId", "vpc-id"), standInID("vpc-", seed)),
		OwnerID:         AccountID,
		State:           "available",
		CidrBlock:       cidr,
		DhcpOptionsID:   standInID("dopt-", region),
		InstanceTenancy: "default",
		IsDefault:       isDefault,
		Tags:            tagsFrom(fs),
	}
	item.CidrAssociation = append(item.CidrAssociation, struct {
		CidrBlock     string `xml:"cidrBlock"`
		AssociationID string `xml:"associationId"`
		State         string `xml:"cidrBlockState>state"`
	}{cidr, standInID("vpc-cidr-assoc-", seed), "associated"})
	s.record(Answer{Kind: "network", Region: region})
	return describeVpcsResponse{Xmlns: ec2Namespace, RequestID: "cloudcosttree-preview", Items: []vpcItem{item}}, true
}

// describeVpcAttribute is data "aws_vpc"'s follow-up for its DNS
// attributes. Values are AWS's defaults for a default VPC.
func describeVpcAttribute(v url.Values) (interface{}, bool) {
	attr := v.Get("Attribute")
	vpcID := v.Get("VpcId")
	value := map[string]string{
		"enableDnsSupport":                 "true",
		"enableDnsHostnames":               "true",
		"enableNetworkAddressUsageMetrics": "false",
	}[attr]
	if value == "" || vpcID == "" {
		return nil, false
	}
	return rawXML(fmt.Sprintf(`<DescribeVpcAttributeResponse xmlns="%s"><requestId>cloudcosttree-preview</requestId><vpcId>%s</vpcId><%s><value>%s</value></%s></DescribeVpcAttributeResponse>`,
		ec2Namespace, xmlEscape(vpcID), attr, value, attr)), true
}

// rawXML is a pre-rendered response body, written as is.
type rawXML string

func xmlEscape(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s)) //nolint:errcheck
	return b.String()
}

// describeMainRouteTable answers only data "aws_vpc"'s own follow-up (the
// VPC's main route table: association.main = true plus vpc-id).
func (s *Server) describeMainRouteTable(region string, v url.Values) (interface{}, bool) {
	fs := filters(v)
	if !strings.EqualFold(exact(v, fs, "association.main"), "true") || len(fs) != 2 {
		return nil, false
	}
	vpcID := exact(v, fs, "vpc-id")
	if vpcID == "" {
		return nil, false
	}
	rtb := standInID("rtb-", region+"|"+vpcID)
	return rawXML(fmt.Sprintf(`<DescribeRouteTablesResponse xmlns="%s"><requestId>cloudcosttree-preview</requestId><routeTableSet><item><routeTableId>%s</routeTableId><vpcId>%s</vpcId><ownerId>%s</ownerId><routeSet/><associationSet><item><routeTableAssociationId>%s</routeTableAssociationId><routeTableId>%s</routeTableId><main>true</main><associationState><state>associated</state></associationState></item></associationSet><propagatingVgwSet/><tagSet/></item></routeTableSet></DescribeRouteTablesResponse>`,
		ec2Namespace, rtb, xmlEscape(vpcID), AccountID, standInID("rtbassoc-", rtb), rtb)), true
}

// ---- Subnet ----------------------------------------------------------------

type subnetItem struct {
	SubnetID                string `xml:"subnetId"`
	SubnetArn               string `xml:"subnetArn"`
	State                   string `xml:"state"`
	OwnerID                 string `xml:"ownerId"`
	VpcID                   string `xml:"vpcId"`
	CidrBlock               string `xml:"cidrBlock"`
	AvailableIPAddressCount int    `xml:"availableIpAddressCount"`
	AvailabilityZone        string `xml:"availabilityZone"`
	AvailabilityZoneID      string `xml:"availabilityZoneId"`
	DefaultForAz            bool   `xml:"defaultForAz"`
	MapPublicIPOnLaunch     bool   `xml:"mapPublicIpOnLaunch"`
	AssignIpv6OnCreation    bool   `xml:"assignIpv6AddressOnCreation"`
	Tags                    []tag  `xml:"tagSet>item,omitempty"`
}

type describeSubnetsResponse struct {
	XMLName   xml.Name     `xml:"DescribeSubnetsResponse"`
	Xmlns     string       `xml:"xmlns,attr"`
	RequestID string       `xml:"requestId"`
	Items     []subnetItem `xml:"subnetSet>item"`
}

func (s *Server) describeSubnets(region string, v url.Values) (interface{}, bool) {
	if !singleIDList(v, "SubnetId") {
		return nil, false
	}
	fs := filters(v)
	seed := lookupSeed(region, v)
	isDefault := strings.EqualFold(exact(v, fs, "defaultForAz", "default-for-az"), "true")
	az := exact(v, fs, "availabilityZone", "availability-zone")
	azID := exact(v, fs, "availabilityZoneId", "availability-zone-id")
	for _, z := range regionZones(region) {
		if (az == "" && azID == "" && z.Type == "availability-zone") || z.Name == az || (az == "" && z.ID == azID) {
			az, azID = z.Name, z.ID
			break
		}
	}
	if az == "" {
		return nil, false
	}
	cidr := exact(v, fs, "cidr", "cidrBlock", "cidr-block")
	if cidr == "" {
		cidr = "10.0.1.0/24"
		if isDefault {
			cidr = "172.31.0.0/20"
		}
	}
	id := orDefault(exact(v, fs, "SubnetId", "subnet-id"), standInID("subnet-", seed))
	item := subnetItem{
		SubnetID:                id,
		SubnetArn:               fmt.Sprintf("arn:aws:ec2:%s:%s:subnet/%s", region, AccountID, id),
		State:                   "available",
		OwnerID:                 AccountID,
		VpcID:                   orDefault(exact(v, fs, "vpc-id", "vpcId"), standInID("vpc-", region+"|subnet-vpc")),
		CidrBlock:               cidr,
		AvailableIPAddressCount: 250,
		AvailabilityZone:        az,
		AvailabilityZoneID:      azID,
		DefaultForAz:            isDefault,
		MapPublicIPOnLaunch:     isDefault,
		Tags:                    tagsFrom(fs),
	}
	s.record(Answer{Kind: "network", Region: region})
	return describeSubnetsResponse{Xmlns: ec2Namespace, RequestID: "cloudcosttree-preview", Items: []subnetItem{item}}, true
}

// ---- Security group --------------------------------------------------------

type sgItem struct {
	OwnerID     string `xml:"ownerId"`
	GroupID     string `xml:"groupId"`
	GroupName   string `xml:"groupName"`
	Description string `xml:"groupDescription"`
	VpcID       string `xml:"vpcId"`
	Arn         string `xml:"securityGroupArn"`
	IPPerms     string `xml:"ipPermissions"`
	IPPermsOut  string `xml:"ipPermissionsEgress"`
	Tags        []tag  `xml:"tagSet>item,omitempty"`
}

type describeSGsResponse struct {
	XMLName   xml.Name `xml:"DescribeSecurityGroupsResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Items     []sgItem `xml:"securityGroupInfo>item"`
}

func (s *Server) describeSecurityGroups(region string, v url.Values) (interface{}, bool) {
	if !singleIDList(v, "GroupId") || !singleIDList(v, "GroupName") {
		return nil, false
	}
	fs := filters(v)
	seed := lookupSeed(region, v)
	id := orDefault(exact(v, fs, "GroupId", "group-id"), standInID("sg-", seed))
	name := orDefault(exact(v, fs, "GroupName", "group-name"), "default")
	desc := orDefault(exact(v, fs, "description"), "default VPC security group")
	item := sgItem{
		OwnerID:     AccountID,
		GroupID:     id,
		GroupName:   name,
		Description: desc,
		VpcID:       orDefault(exact(v, fs, "vpc-id"), standInID("vpc-", region+"|sg-vpc")),
		Arn:         fmt.Sprintf("arn:aws:ec2:%s:%s:security-group/%s", region, AccountID, id),
		Tags:        tagsFrom(fs),
	}
	s.record(Answer{Kind: "network", Region: region})
	return describeSGsResponse{Xmlns: ec2Namespace, RequestID: "cloudcosttree-preview", Items: []sgItem{item}}, true
}

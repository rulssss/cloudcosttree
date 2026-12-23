package awsmock

import (
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// handleEC2 routes the EC2 Query actions the mock knows. Anything else, or
// an action the configuration makes ambiguous (Config.BlockedEC2Actions),
// gets AuthFailure.
func (s *Server) handleEC2(w http.ResponseWriter, r *http.Request) {
	v, err := queryParams(r)
	region := requestRegion(r)
	action := v.Get("Action")
	if err != nil || region == "" || s.isBlocked(action) {
		ec2AuthFailure(w)
		return
	}
	var resp interface{}
	var ok bool
	switch action {
	case "DescribeAvailabilityZones":
		resp, ok = s.describeAvailabilityZones(region, v)
	case "DescribeImages":
		resp, ok = s.describeImages(region, v)
	case "DescribeVpcs":
		resp, ok = s.describeVpcs(region, v)
	case "DescribeVpcAttribute":
		resp, ok = describeVpcAttribute(v)
	case "DescribeRouteTables":
		resp, ok = s.describeMainRouteTable(region, v)
	case "DescribeSubnets":
		resp, ok = s.describeSubnets(region, v)
	case "DescribeSecurityGroups":
		resp, ok = s.describeSecurityGroups(region, v)
	}
	if !ok {
		ec2AuthFailure(w)
		return
	}
	w.Header().Set("Content-Type", "text/xml;charset=UTF-8")
	_, _ = io.WriteString(w, xml.Header)
	if raw, isRaw := resp.(rawXML); isRaw {
		_, _ = io.WriteString(w, string(raw))
		return
	}
	xml.NewEncoder(w).Encode(resp) //nolint:errcheck
}

// ---- Availability Zones ----------------------------------------------------

// availabilityZonesJSON is every zone (AZs, Local Zones, Wavelength Zones)
// of 28 regions, from DescribeAvailabilityZones --all-availability-zones on
// 2026-12-22, plus the Availability Zones of the 7 in azOnlyRegions. Names,
// types, groups and border groups are the same for every account; zone IDs
// are a neutral mapping (an account's name->ID mapping is its own), and
// opt-in status is what an account that opted in to nothing sees. Regions
// missing here are not answered.
//
//go:embed availability_zones.json
var availabilityZonesJSON []byte

type zoneData struct {
	Name     string `json:"name"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	OptIn    string `json:"opt_in"`
	State    string `json:"state"`
	Group    string `json:"group"`
	Border   string `json:"border"`
	Parent   string `json:"parent"`
	ParentID string `json:"parent_id"`
}

var (
	zonesOnce sync.Once
	zonesByRg map[string][]zoneData
)

func regionZones(region string) []zoneData {
	zonesOnce.Do(func() {
		if err := json.Unmarshal(availabilityZonesJSON, &zonesByRg); err != nil {
			panic("awsmock: bad embedded availability_zones.json: " + err.Error())
		}
	})
	return zonesByRg[region]
}

type azItem struct {
	ZoneName           string `xml:"zoneName"`
	ZoneID             string `xml:"zoneId"`
	ZoneState          string `xml:"zoneState"`
	RegionName         string `xml:"regionName"`
	GroupName          string `xml:"groupName"`
	OptInStatus        string `xml:"optInStatus"`
	NetworkBorderGroup string `xml:"networkBorderGroup"`
	ZoneType           string `xml:"zoneType"`
	ParentZoneName     string `xml:"parentZoneName,omitempty"`
	ParentZoneID       string `xml:"parentZoneId,omitempty"`
	MessageSet         string `xml:"messageSet"`
}

type describeAZResponse struct {
	XMLName   xml.Name `xml:"DescribeAvailabilityZonesResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Items     []azItem `xml:"availabilityZoneInfo>item"`
}

// zoneFilterValue is the zone's value for each DescribeAvailabilityZones
// filter name the mock supports.
func zoneFilterValue(z zoneData, region, name string) (string, bool) {
	switch name {
	case "state", "zone-state":
		return z.State, true
	case "opt-in-status":
		return z.OptIn, true
	case "zone-type":
		return z.Type, true
	case "zone-name":
		return z.Name, true
	case "zone-id":
		return z.ID, true
	case "region-name":
		return region, true
	case "group-name":
		return z.Group, true
	case "network-border-group":
		return z.Border, true
	case "parent-zone-name":
		return z.Parent, true
	case "parent-zone-id":
		return z.ParentID, true
	}
	return "", false
}

// azOnlyRegions are the regions whose zones came from AWS's public
// global-infrastructure SSM parameters (2026-12-23) instead of
// DescribeAvailabilityZones: the account the data came from isn't opted in
// to six of them, and me-south-1 didn't answer. Those parameters list the
// region's Availability Zone IDs only; the rest follows the rule every
// Availability Zone of the other 28 regions keeps (group <region>-zg-1,
// border group the region, opt-in-not-required, and in an opt-in region
// letter a for az1, b for az2, ...). They hold no Local or Wavelength
// Zones, so a listing that includes those (AllAvailabilityZones) isn't
// answered there.
var azOnlyRegions = map[string]bool{
	"me-south-1": true, "ap-east-1": true, "ap-east-2": true, "ap-southeast-4": true,
	"eu-south-2": true, "il-central-1": true, "sa-west-1": true,
}

func (s *Server) describeAvailabilityZones(region string, v url.Values) (interface{}, bool) {
	zones := regionZones(region)
	if len(zones) == 0 {
		return nil, false
	}
	all := strings.EqualFold(v.Get("AllAvailabilityZones"), "true")
	if all && azOnlyRegions[region] {
		return nil, false
	}
	names := indexedList(v, "ZoneName")
	ids := indexedList(v, "ZoneId")
	fs := filters(v)
	for _, f := range fs {
		if _, known := zoneFilterValue(zones[0], region, f.name); !known {
			return nil, false
		}
	}
	resp := describeAZResponse{Xmlns: ec2Namespace, RequestID: "cloudcosttree-preview"}
	for _, z := range zones {
		// Without AllAvailabilityZones, AWS lists only the zones the
		// account can use: opt-in-not-required plus opted-in ones (checked
		// against the default listing of the 28 DescribeAvailabilityZones regions).
		if !all && len(names) == 0 && len(ids) == 0 && z.OptIn != "opt-in-not-required" && z.OptIn != "opted-in" {
			continue
		}
		if len(names) > 0 && !contains(names, z.Name) {
			continue
		}
		if len(ids) > 0 && !contains(ids, z.ID) {
			continue
		}
		keep := true
		for _, f := range fs {
			val, _ := zoneFilterValue(z, region, f.name)
			if !anyGlobMatch(f.values, val) {
				keep = false
				break
			}
		}
		if !keep {
			continue
		}
		resp.Items = append(resp.Items, azItem{
			ZoneName: z.Name, ZoneID: z.ID, ZoneState: z.State, RegionName: region,
			GroupName: z.Group, OptInStatus: z.OptIn, NetworkBorderGroup: z.Border,
			ZoneType: z.Type, ParentZoneName: z.Parent, ParentZoneID: z.ParentID,
		})
	}
	// A name or ID that isn't in the region is an AWS error, not an
	// empty list.
	if (len(names) > 0 || len(ids) > 0) && len(resp.Items) == 0 {
		return nil, false
	}
	s.record(Answer{Kind: "availability-zones", Region: region})
	return resp, true
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

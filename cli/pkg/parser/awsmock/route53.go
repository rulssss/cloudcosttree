package awsmock

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
)

const route53NS = "https://route53.amazonaws.com/doc/2013-04-01/"

// standInNameServers are the name servers every stand-in zone delegates to.
var standInNameServers = []string{"ns-0.awsdns-00.com", "ns-0.awsdns-00.net", "ns-0.awsdns-00.org", "ns-0.awsdns-00.co.uk"}

// handleRoute53 answers what data "aws_route53_zone" sends: GetHostedZone
// (a lookup by zone_id, and the second call of a lookup by name),
// ListHostedZones (a lookup by name lists every zone and keeps the one it
// names: answered with the names the configuration writes),
// ListTagsForResource (no tags), and for a private zone the
// ListResourceRecordSets of its NS record. Route 53 is global and REST:
// the operation is in the path.
func (s *Server) handleRoute53(w http.ResponseWriter, r *http.Request) {
	region := requestRegion(r)
	path := strings.TrimPrefix(r.URL.Path, "/route53")
	if region == "" || r.Method != http.MethodGet || !strings.HasPrefix(path, "/2013-04-01/") {
		xmlInvalidClientToken(w, route53NS)
		return
	}
	path = strings.TrimPrefix(path, "/2013-04-01/")
	pol := s.lookups()

	switch {
	case path == "hostedzone":
		if pol.Blocked[KindRoute53ZoneByName] || r.URL.Query().Get("marker") != "" || r.URL.Query().Get("delegationsetid") != "" {
			xmlInvalidClientToken(w, route53NS)
			return
		}
		var zones []route53HostedZone
		for _, z := range pol.Route53Zones {
			zones = append(zones, namedZone(z))
		}
		writeRESTXML(w, struct {
			XMLName     xml.Name            `xml:"ListHostedZonesResponse"`
			Xmlns       string              `xml:"xmlns,attr"`
			HostedZones []route53HostedZone `xml:"HostedZones>HostedZone"`
			IsTruncated bool                `xml:"IsTruncated"`
			MaxItems    string              `xml:"MaxItems"`
		}{Xmlns: route53NS, HostedZones: zones, MaxItems: "100"})

	case strings.HasPrefix(path, "tags/hostedzone/"):
		id := strings.TrimPrefix(path, "tags/hostedzone/")
		if _, ok := s.zoneByID(id); !ok {
			xmlInvalidClientToken(w, route53NS)
			return
		}
		writeRESTXML(w, struct {
			XMLName        xml.Name `xml:"ListTagsForResourceResponse"`
			Xmlns          string   `xml:"xmlns,attr"`
			ResourceTagSet struct {
				ResourceType string   `xml:"ResourceType"`
				ResourceId   string   `xml:"ResourceId"`
				Tags         struct{} `xml:"Tags"`
			} `xml:"ResourceTagSet"`
		}{Xmlns: route53NS, ResourceTagSet: struct {
			ResourceType string   `xml:"ResourceType"`
			ResourceId   string   `xml:"ResourceId"`
			Tags         struct{} `xml:"Tags"`
		}{ResourceType: "hostedzone", ResourceId: id}})

	case strings.HasPrefix(path, "hostedzone/") && strings.HasSuffix(path, "/rrset"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "hostedzone/"), "/rrset")
		zone, ok := s.zoneByID(id)
		q := r.URL.Query()
		// Only the zone's own NS record, which is all data
		// "aws_route53_zone" asks for (a private zone's name servers).
		if !ok || pol.Blocked[KindRoute53PrivateNS] || q.Get("type") != "NS" || !sameDomain(q.Get("name"), zone.Name) {
			xmlInvalidClientToken(w, route53NS)
			return
		}
		type record struct {
			Value string `xml:"Value"`
		}
		var records []record
		for _, ns := range standInNameServers {
			records = append(records, record{ns + "."})
		}
		writeRESTXML(w, struct {
			XMLName            xml.Name `xml:"ListResourceRecordSetsResponse"`
			Xmlns              string   `xml:"xmlns,attr"`
			ResourceRecordSets []struct {
				Name            string   `xml:"Name"`
				Type            string   `xml:"Type"`
				TTL             int      `xml:"TTL"`
				ResourceRecords []record `xml:"ResourceRecords>ResourceRecord"`
			} `xml:"ResourceRecordSets>ResourceRecordSet"`
			IsTruncated bool   `xml:"IsTruncated"`
			MaxItems    string `xml:"MaxItems"`
		}{Xmlns: route53NS, ResourceRecordSets: []struct {
			Name            string   `xml:"Name"`
			Type            string   `xml:"Type"`
			TTL             int      `xml:"TTL"`
			ResourceRecords []record `xml:"ResourceRecords>ResourceRecord"`
		}{{zone.Name, "NS", 172800, records}}, MaxItems: "100"})

	case strings.HasPrefix(path, "hostedzone/") && !strings.Contains(strings.TrimPrefix(path, "hostedzone/"), "/"):
		id := strings.TrimPrefix(path, "hostedzone/")
		zone, ok := s.zoneByID(id)
		if !ok {
			xmlInvalidClientToken(w, route53NS)
			return
		}
		resp := struct {
			XMLName       xml.Name          `xml:"GetHostedZoneResponse"`
			Xmlns         string            `xml:"xmlns,attr"`
			HostedZone    route53HostedZone `xml:"HostedZone"`
			DelegationSet *struct {
				NameServers []string `xml:"NameServers>NameServer"`
			} `xml:"DelegationSet,omitempty"`
		}{Xmlns: route53NS, HostedZone: zone}
		if !zone.Config.PrivateZone {
			resp.DelegationSet = &struct {
				NameServers []string `xml:"NameServers>NameServer"`
			}{standInNameServers}
		}
		writeRESTXML(w, resp)

	default:
		xmlInvalidClientToken(w, route53NS)
	}
}

type route53HostedZone struct {
	Id              string `xml:"Id"`
	Name            string `xml:"Name"`
	CallerReference string `xml:"CallerReference"`
	Config          struct {
		Comment     string `xml:"Comment"`
		PrivateZone bool   `xml:"PrivateZone"`
	} `xml:"Config"`
	ResourceRecordSetCount int `xml:"ResourceRecordSetCount"`
}

// namedZone is the stand-in zone for a lookup by name.
func namedZone(z Route53Zone) route53HostedZone {
	name := strings.TrimSuffix(strings.ToLower(z.Name), ".")
	out := route53HostedZone{
		Id:                     "/hostedzone/" + route53ZoneID(fmt.Sprintf("name|%s|%t", name, z.Private)),
		Name:                   name + ".",
		CallerReference:        "cloudcosttree-preview",
		ResourceRecordSetCount: 2,
	}
	out.Config.PrivateZone = z.Private
	return out
}

// route53ZoneID is a stable zone ID shaped like Route 53's (Z plus 20
// upper-case characters).
func route53ZoneID(seed string) string {
	return "Z0" + standInUpper("route53|"+seed, 19)
}

// zoneByID is the zone an ID names: one of the named lookups' zones, or,
// for a lookup by zone_id, a public stand-in zone (the request names no
// domain, so the zone gets a placeholder one). It records the answer.
func (s *Server) zoneByID(id string) (route53HostedZone, bool) {
	id = strings.TrimPrefix(id, "/hostedzone/")
	pol := s.lookups()
	if !pol.Blocked[KindRoute53ZoneByName] {
		for _, z := range pol.Route53Zones {
			zone := namedZone(z)
			if zone.Id == "/hostedzone/"+id {
				s.record(Answer{Kind: KindRoute53ZoneByName, Detail: strings.TrimSuffix(zone.Name, ".")})
				return zone, true
			}
		}
	}
	if pol.Blocked[KindRoute53Zone] || id == "" {
		return route53HostedZone{}, false
	}
	s.record(Answer{Kind: KindRoute53Zone, Detail: id})
	zone := route53HostedZone{
		Id:                     "/hostedzone/" + id,
		Name:                   strings.ToLower(id) + ".cloudcosttree-preview.invalid.",
		CallerReference:        "cloudcosttree-preview",
		ResourceRecordSetCount: 2,
	}
	return zone, true
}

func sameDomain(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
}

// writeRESTXML writes a Route 53 response body.
func writeRESTXML(w http.ResponseWriter, v interface{}) {
	body, err := xml.Marshal(v)
	if err != nil {
		xmlInvalidClientToken(w, route53NS)
		return
	}
	w.Header().Set("Content-Type", "text/xml")
	w.Write([]byte(xml.Header)) //nolint:errcheck
	w.Write(body)               //nolint:errcheck
}

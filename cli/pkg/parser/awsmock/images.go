package awsmock

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/xml"
	"net/url"
	"strings"
	"sync"
)

// linuxAMIFamily is an AMI name prefix whose every public image, from the
// listed owners, is billed as Linux/UNIX (usage operation RunInstances).
//
// Checked live on 2026-12-22 with DescribeImages --owners <owner>
// --filters Name=name,Values=<prefix>* in the 28 regions the mock had zones
// for: 140 queries, every image RunInstances, no exception (al2023-ami-,
// amzn2-ami-: Amazon Linux's two publishing accounts behind the "amazon"
// alias; bottlerocket-: its own account; ubuntu/images/: Canonical).
// Ubuntu Pro lives under ubuntu-pro-server/..., outside the prefix.
type linuxAMIFamily struct {
	prefix  string
	owners  map[string]bool // values accepted in owners / owner-id / owner-alias
	ownerID string
	alias   string
	rootDev string
}

var linuxAMIFamilies = []linuxAMIFamily{
	{prefix: "al2023-ami-", owners: amazonLinuxOwners, ownerID: "137112412989", alias: "amazon", rootDev: "/dev/xvda"},
	{prefix: "amzn2-ami-", owners: amazonLinuxOwners, ownerID: "137112412989", alias: "amazon", rootDev: "/dev/xvda"},
	{prefix: "amzn-ami-", owners: amazonLinuxOwners, ownerID: "137112412989", alias: "amazon", rootDev: "/dev/xvda"},
	{prefix: "bottlerocket-", owners: map[string]bool{"amazon": true, "092701018921": true}, ownerID: "092701018921", alias: "amazon", rootDev: "/dev/xvda"},
	{prefix: "ubuntu/images/", owners: map[string]bool{"099720109477": true}, ownerID: "099720109477", rootDev: "/dev/sda1"},
}

var amazonLinuxOwners = map[string]bool{"amazon": true, "137112412989": true, "591542846629": true}

// nonLinuxHints never appear in a name pattern the mock answers, even
// inside an accepted prefix: belt and braces against a license-included
// image sharing a family's prefix one day.
var nonLinuxHints = []string{"windows", "sql", "pro", "rhel", "suse", "sles"}

// linuxFamilyFor is the family a name pattern belongs to, judged on the
// literal text before its first wildcard (so "al2023-ami-*" qualifies but
// "al2023-*", "*al2023-ami-*" or "*" do not).
func linuxFamilyFor(pattern string) (linuxAMIFamily, bool) {
	lower := strings.ToLower(pattern)
	for _, h := range nonLinuxHints {
		if strings.Contains(lower, h) {
			return linuxAMIFamily{}, false
		}
	}
	literal := pattern
	if i := strings.IndexAny(pattern, "*?"); i != -1 {
		literal = pattern[:i]
	}
	for _, f := range linuxAMIFamilies {
		if strings.HasPrefix(literal, f.prefix) {
			return f, true
		}
	}
	return linuxAMIFamily{}, false
}

// imageFilterValues are the only other DescribeImages filters accepted,
// with the value the stand-in image has: each one only narrows a set that
// is already all Linux/UNIX. Anything else (platform, product-code,
// image-id, block-device-mapping.*, tag:..., description...) keeps the
// lookup failing.
var imageFilterValues = map[string]string{
	"virtualization-type": "hvm",
	"root-device-type":    "ebs",
	"state":               "available",
	"ena-support":         "true",
	"image-type":          "machine",
	"is-public":           "true",
	"hypervisor":          "xen",
}

// amiNamesTSV is a real image name for every distinct name shape (digits
// collapsed) of the accepted families in us-east-1 on 2026-12-22, newest
// per shape: creation date, name, architecture. The stand-in image takes
// the newest real name its filter matches, so a name_regex written
// against real names (applied by the provider after the call) still
// matches.
//
//go:embed ami_names.tsv
var amiNamesTSV []byte

type amiName struct{ created, name, arch string }

var (
	amiNamesOnce sync.Once
	amiNames     []amiName
)

func knownAMINames() []amiName {
	amiNamesOnce.Do(func() {
		sc := bufio.NewScanner(bytes.NewReader(amiNamesTSV))
		for sc.Scan() {
			parts := strings.Split(sc.Text(), "\t")
			if len(parts) == 3 {
				amiNames = append(amiNames, amiName{parts[0], parts[1], parts[2]})
			}
		}
	})
	return amiNames
}

type blockDevice struct {
	DeviceName string `xml:"deviceName"`
	Ebs        struct {
		SnapshotID          string `xml:"snapshotId"`
		VolumeSize          int    `xml:"volumeSize"`
		DeleteOnTermination bool   `xml:"deleteOnTermination"`
		VolumeType          string `xml:"volumeType"`
		Encrypted           bool   `xml:"encrypted"`
	} `xml:"ebs"`
}

type imageItem struct {
	ImageID            string        `xml:"imageId"`
	ImageLocation      string        `xml:"imageLocation"`
	ImageState         string        `xml:"imageState"`
	ImageOwnerID       string        `xml:"imageOwnerId"`
	CreationDate       string        `xml:"creationDate"`
	IsPublic           bool          `xml:"isPublic"`
	Architecture       string        `xml:"architecture"`
	ImageType          string        `xml:"imageType"`
	ImageOwnerAlias    string        `xml:"imageOwnerAlias,omitempty"`
	Name               string        `xml:"name"`
	Description        string        `xml:"description"`
	RootDeviceType     string        `xml:"rootDeviceType"`
	RootDeviceName     string        `xml:"rootDeviceName"`
	BlockDeviceMapping []blockDevice `xml:"blockDeviceMapping>item"`
	VirtualizationType string        `xml:"virtualizationType"`
	Hypervisor         string        `xml:"hypervisor"`
	EnaSupport         bool          `xml:"enaSupport"`
	PlatformDetails    string        `xml:"platformDetails"`
	UsageOperation     string        `xml:"usageOperation"`
}

type describeImagesResponse struct {
	XMLName   xml.Name    `xml:"DescribeImagesResponse"`
	Xmlns     string      `xml:"xmlns,attr"`
	RequestID string      `xml:"requestId"`
	Items     []imageItem `xml:"imagesSet>item"`
}

// describeImages answers data "aws_ami" only when the request can only
// match Linux/UNIX images: a name filter inside one accepted family, owners
// all of that family, and nothing else but filters that narrow further.
// Since v0.2.47 the EC2 OS is read from the AMI's usage_operation, so a
// stand-in for anything else (Windows, RHEL, SUSE, SQL Server, Ubuntu Pro,
// a private or marketplace image, an image by ID) would change the total.
func (s *Server) describeImages(region string, v url.Values) (interface{}, bool) {
	if len(indexedList(v, "ImageId")) > 0 || len(indexedList(v, "ExecutableBy")) > 0 {
		return nil, false
	}
	owners := indexedList(v, "Owner")
	var namePatterns, arches []string
	for _, f := range filters(v) {
		switch f.name {
		case "name":
			namePatterns = append(namePatterns, f.values...)
		case "owner-id", "owner-alias":
			owners = append(owners, f.values...)
		case "architecture":
			arches = append(arches, f.values...)
		default:
			want, ok := imageFilterValues[f.name]
			if !ok || !anyGlobMatch(f.values, want) {
				return nil, false
			}
		}
	}
	if len(namePatterns) == 0 || len(owners) == 0 {
		return nil, false
	}
	var fam linuxAMIFamily
	for i, p := range namePatterns {
		f, ok := linuxFamilyFor(p)
		if !ok || (i > 0 && f.prefix != fam.prefix) {
			return nil, false
		}
		fam = f
	}
	for _, o := range owners {
		if !fam.owners[o] {
			return nil, false
		}
	}
	for _, a := range arches {
		if !hasWildcard(a) && a != "x86_64" && a != "arm64" {
			return nil, false
		}
	}

	name, arch := standInImageName(namePatterns, arches)
	if arch == "" {
		return nil, false
	}
	item := imageItem{
		ImageID:            standInID("ami-", region+"|"+name),
		ImageLocation:      fam.ownerID + "/" + name,
		ImageState:         "available",
		ImageOwnerID:       fam.ownerID,
		CreationDate:       "2026-12-01T00:00:00.000Z",
		IsPublic:           true,
		Architecture:       arch,
		ImageType:          "machine",
		ImageOwnerAlias:    fam.alias,
		Name:               name,
		Description:        "CloudCostTree stand-in for " + name,
		RootDeviceType:     "ebs",
		RootDeviceName:     fam.rootDev,
		VirtualizationType: "hvm",
		Hypervisor:         "xen",
		EnaSupport:         true,
		PlatformDetails:    "Linux/UNIX",
		UsageOperation:     "RunInstances",
	}
	var bd blockDevice
	bd.DeviceName = fam.rootDev
	bd.Ebs.SnapshotID = standInID("snap-", region+"|"+name)
	bd.Ebs.VolumeSize = 8
	bd.Ebs.DeleteOnTermination = true
	bd.Ebs.VolumeType = "gp3"
	item.BlockDeviceMapping = []blockDevice{bd}

	s.record(Answer{Kind: "ami", Region: region, Detail: strings.Join(namePatterns, ", ")})
	return describeImagesResponse{Xmlns: ec2Namespace, RequestID: "cloudcosttree-preview", Items: []imageItem{item}}, true
}

// standInImageName picks the newest real name matching any pattern (and
// the architecture filter, if any); with none, the first pattern with each
// wildcard replaced by "0". arch is "" when the architecture filter rules
// out both x86_64 and arm64.
func standInImageName(patterns, arches []string) (name, arch string) {
	archOK := func(a string) bool { return len(arches) == 0 || anyGlobMatch(arches, a) }
	var best amiName
	for _, n := range knownAMINames() {
		if archOK(n.arch) && anyGlobMatch(patterns, n.name) && n.created > best.created {
			best = n
		}
	}
	if best.name != "" {
		return best.name, best.arch
	}
	name = strings.NewReplacer("*", "0", "?", "0").Replace(patterns[0])
	arch = "x86_64"
	if strings.Contains(name, "arm64") || strings.Contains(name, "aarch64") {
		arch = "arm64"
	}
	if !archOK(arch) {
		arch = map[string]string{"x86_64": "arm64", "arm64": "x86_64"}[arch]
		if !archOK(arch) {
			return "", ""
		}
	}
	return name, arch
}

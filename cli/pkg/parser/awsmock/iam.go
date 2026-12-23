package awsmock

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const iamNS = "https://iam.amazonaws.com/doc/2010-05-08/"

// standInPolicyDocument is the policy every stand-in role and policy
// carries: valid JSON that grants nothing, so a jsondecode() of it still
// plans. The caller blocks IAM when the configuration reads a document.
const standInPolicyDocument = `{"Version":"2012-10-17","Statement":[]}`

const iamStandInDate = "2026-01-01T00:00:00Z"

// handleIAM answers the calls of data "aws_iam_role" (GetRole),
// "aws_iam_instance_profile" (GetInstanceProfile) and "aws_iam_policy"
// (GetPolicy and GetPolicyVersion, plus ListPolicies for a lookup by name,
// answered with the names the configuration writes). IAM is global: ARNs
// carry no region, only the partition of the signing region.
func (s *Server) handleIAM(w http.ResponseWriter, r *http.Request) {
	v, err := queryParams(r)
	region := requestRegion(r)
	if err != nil || region == "" {
		xmlInvalidClientToken(w, iamNS)
		return
	}
	part := partition(region)
	var result interface{}
	switch action := v.Get("Action"); action {
	case "GetRole":
		name := v.Get("RoleName")
		if name == "" || s.lookupBlocked(KindIAMRole) {
			xmlInvalidClientToken(w, iamNS)
			return
		}
		s.record(Answer{Kind: KindIAMRole, Detail: name})
		result = struct {
			XMLName xml.Name `xml:"GetRoleResult"`
			Role    iamRole  `xml:"Role"`
		}{Role: standInRole(part, name)}
	case "GetInstanceProfile":
		name := v.Get("InstanceProfileName")
		if name == "" || s.lookupBlocked(KindIAMInstanceProfile) {
			xmlInvalidClientToken(w, iamNS)
			return
		}
		s.record(Answer{Kind: KindIAMInstanceProfile, Detail: name})
		result = struct {
			XMLName         xml.Name `xml:"GetInstanceProfileResult"`
			InstanceProfile struct {
				Path                string    `xml:"Path"`
				InstanceProfileName string    `xml:"InstanceProfileName"`
				InstanceProfileId   string    `xml:"InstanceProfileId"`
				Arn                 string    `xml:"Arn"`
				CreateDate          string    `xml:"CreateDate"`
				Roles               []iamRole `xml:"Roles>member"`
			} `xml:"InstanceProfile"`
		}{InstanceProfile: struct {
			Path                string    `xml:"Path"`
			InstanceProfileName string    `xml:"InstanceProfileName"`
			InstanceProfileId   string    `xml:"InstanceProfileId"`
			Arn                 string    `xml:"Arn"`
			CreateDate          string    `xml:"CreateDate"`
			Roles               []iamRole `xml:"Roles>member"`
		}{
			Path:                "/",
			InstanceProfileName: name,
			InstanceProfileId:   "AIPA" + standInUpper("iam|profile|"+name, 17),
			Arn:                 fmt.Sprintf("arn:%s:iam::%s:instance-profile/%s", part, AccountID, name),
			CreateDate:          iamStandInDate,
			// The profile's role is a stand-in of the same name: the
			// request doesn't say which role a profile holds.
			Roles: []iamRole{standInRole(part, name)},
		}}
	case "ListPolicies":
		if s.lookupBlocked(KindIAMPolicy) || v.Get("Marker") != "" {
			xmlInvalidClientToken(w, iamNS)
			return
		}
		path := v.Get("PathPrefix")
		if path == "" {
			path = "/"
		}
		var policies []iamPolicy
		for _, name := range s.lookups().IAMPolicyNames {
			policies = append(policies, standInPolicy(fmt.Sprintf("arn:%s:iam::%s:policy%s%s", part, AccountID, path, name)))
		}
		result = struct {
			XMLName     xml.Name    `xml:"ListPoliciesResult"`
			IsTruncated bool        `xml:"IsTruncated"`
			Policies    []iamPolicy `xml:"Policies>member"`
		}{Policies: policies}
	case "GetPolicy":
		arn := v.Get("PolicyArn")
		if !strings.HasPrefix(arn, "arn:") || !strings.Contains(arn, ":policy/") || s.lookupBlocked(KindIAMPolicy) {
			xmlInvalidClientToken(w, iamNS)
			return
		}
		p := standInPolicy(arn)
		s.record(Answer{Kind: KindIAMPolicy, Detail: p.PolicyName})
		result = struct {
			XMLName xml.Name  `xml:"GetPolicyResult"`
			Policy  iamPolicy `xml:"Policy"`
		}{Policy: p}
	case "GetPolicyVersion":
		if s.lookupBlocked(KindIAMPolicy) || v.Get("PolicyArn") == "" {
			xmlInvalidClientToken(w, iamNS)
			return
		}
		result = struct {
			XMLName       xml.Name `xml:"GetPolicyVersionResult"`
			PolicyVersion struct {
				Document         string `xml:"Document"`
				VersionId        string `xml:"VersionId"`
				IsDefaultVersion bool   `xml:"IsDefaultVersion"`
				CreateDate       string `xml:"CreateDate"`
			} `xml:"PolicyVersion"`
		}{PolicyVersion: struct {
			Document         string `xml:"Document"`
			VersionId        string `xml:"VersionId"`
			IsDefaultVersion bool   `xml:"IsDefaultVersion"`
			CreateDate       string `xml:"CreateDate"`
		}{url.QueryEscape(standInPolicyDocument), "v1", true, iamStandInDate}}
	default:
		xmlInvalidClientToken(w, iamNS)
		return
	}
	writeQueryXML(w, iamNS, v.Get("Action"), result)
}

type iamRole struct {
	Path                     string `xml:"Path"`
	RoleName                 string `xml:"RoleName"`
	RoleId                   string `xml:"RoleId"`
	Arn                      string `xml:"Arn"`
	CreateDate               string `xml:"CreateDate"`
	AssumeRolePolicyDocument string `xml:"AssumeRolePolicyDocument"`
	MaxSessionDuration       int    `xml:"MaxSessionDuration"`
}

func standInRole(part, name string) iamRole {
	return iamRole{
		Path:                     "/",
		RoleName:                 name,
		RoleId:                   "AROA" + standInUpper("iam|role|"+name, 17),
		Arn:                      fmt.Sprintf("arn:%s:iam::%s:role/%s", part, AccountID, name),
		CreateDate:               iamStandInDate,
		AssumeRolePolicyDocument: url.QueryEscape(standInPolicyDocument),
		MaxSessionDuration:       3600,
	}
}

type iamPolicy struct {
	PolicyName                    string `xml:"PolicyName"`
	PolicyId                      string `xml:"PolicyId"`
	Arn                           string `xml:"Arn"`
	Path                          string `xml:"Path"`
	DefaultVersionId              string `xml:"DefaultVersionId"`
	AttachmentCount               int    `xml:"AttachmentCount"`
	PermissionsBoundaryUsageCount int    `xml:"PermissionsBoundaryUsageCount"`
	IsAttachable                  bool   `xml:"IsAttachable"`
	CreateDate                    string `xml:"CreateDate"`
	UpdateDate                    string `xml:"UpdateDate"`
}

// standInPolicy is the policy an ARN names
// (arn:aws:iam::<account>:policy<path><name>).
func standInPolicy(arn string) iamPolicy {
	rest := arn[strings.Index(arn, ":policy/")+len(":policy"):]
	path, name := "/", strings.TrimPrefix(rest, "/")
	if i := strings.LastIndex(rest, "/"); i > 0 {
		path, name = rest[:i+1], rest[i+1:]
	}
	return iamPolicy{
		PolicyName:       name,
		PolicyId:         "ANPA" + standInUpper("iam|policy|"+arn, 17),
		Arn:              arn,
		Path:             path,
		DefaultVersionId: "v1",
		IsAttachable:     true,
		CreateDate:       iamStandInDate,
		UpdateDate:       iamStandInDate,
	}
}

// writeQueryXML writes an AWS Query-protocol response: <ActionResponse>
// around the result and the request ID.
func writeQueryXML(w http.ResponseWriter, ns, action string, result interface{}) {
	body, err := xml.Marshal(result)
	if err != nil {
		xmlInvalidClientToken(w, ns)
		return
	}
	w.Header().Set("Content-Type", "text/xml")
	fmt.Fprintf(w, `<%sResponse xmlns="%s">%s<ResponseMetadata><RequestId>cloudcosttree-preview</RequestId></ResponseMetadata></%sResponse>`, action, ns, body, action)
}

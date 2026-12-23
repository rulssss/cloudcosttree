package awsmock

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// handleSTS answers GetCallerIdentity (data "aws_caller_identity") with the
// stand-in account. An account ID never changes a price.
func (s *Server) handleSTS(w http.ResponseWriter, r *http.Request) {
	v, err := queryParams(r)
	if err != nil || v.Get("Action") != "GetCallerIdentity" {
		stsInvalidToken(w)
		return
	}
	s.record(Answer{Kind: "account"})
	w.Header().Set("Content-Type", "text/xml")
	fmt.Fprintf(w, `<GetCallerIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><GetCallerIdentityResult><Arn>arn:aws:iam::%[1]s:user/cloudcosttree-preview</Arn><UserId>AIDACLOUDCOSTTREEPREVIEW</UserId><Account>%[1]s</Account></GetCallerIdentityResult><ResponseMetadata><RequestId>cloudcosttree-preview</RequestId></ResponseMetadata></GetCallerIdentityResponse>`, AccountID)
}

// handleSSM answers GetParameter (data "aws_ssm_parameter") for AWS's
// public AMI parameters only. The caller reads the instance's OS from the
// parameter NAME (see parser.platformFromPublicAMIParameter), never from
// the AMI, so a stand-in AMI ID prices the same as the real one, Windows
// included. Every other parameter (an app setting, a secret, a count...)
// keeps failing: its value could be anything.
func (s *Server) handleSSM(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Amz-Target") != "AmazonSSM.GetParameter" {
		ssmUnrecognizedClient(w)
		return
	}
	var req struct {
		Name string `json:"Name"`
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || json.Unmarshal(body, &req) != nil {
		ssmUnrecognizedClient(w)
		return
	}
	region := requestRegion(r)
	name := ssmParameterPath(req.Name)
	if region == "" || !amiIDParameter(name) || s.cfg.PublicAMIParameter == nil || !s.cfg.PublicAMIParameter(name) {
		ssmUnrecognizedClient(w)
		return
	}
	s.record(Answer{Kind: "ssm-ami", Region: region, Detail: name})
	resp := map[string]interface{}{
		"Parameter": map[string]interface{}{
			"ARN":              fmt.Sprintf("arn:aws:ssm:%s::parameter%s", region, name),
			"DataType":         "text",
			"LastModifiedDate": 1.7669952e9,
			"Name":             req.Name,
			"Type":             "String",
			"Value":            standInID("ami-", region+"|ssm|"+name),
			"Version":          1,
		},
	}
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	json.NewEncoder(w).Encode(resp) //nolint:errcheck
}

// ssmParameterPath accepts a parameter name or its ARN
// (arn:aws:ssm:us-east-1::parameter/aws/service/...).
func ssmParameterPath(name string) string {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "arn:") {
		if i := strings.Index(name, ":parameter/"); i != -1 {
			return name[i+len(":parameter"):]
		}
	}
	return name
}

// amiIDParameter reports whether a public parameter's VALUE is a bare AMI
// ID (rather than, say, the JSON blob under .../recommended or a
// release_version string): the flat Amazon Linux / Windows "latest" names,
// and any path whose last segment is image_id or ami-id (EKS, ECS,
// Bottlerocket, Canonical).
func amiIDParameter(name string) bool {
	switch {
	case strings.HasPrefix(name, "/aws/service/ami-amazon-linux-latest/"),
		strings.HasPrefix(name, "/aws/service/ami-windows-latest/"):
		return strings.Count(name, "/") == 4
	case strings.HasSuffix(name, "/image_id"), strings.HasSuffix(name, "/ami-id"):
		return strings.HasPrefix(name, "/aws/service/")
	}
	return false
}

// standInID is a stable, obviously-not-real resource ID: prefix plus 17
// hex characters derived from seed, so the same lookup gets the same ID on
// every run (plans stay diffable).
func standInID(prefix, seed string) string {
	sum := sha256.Sum256([]byte("cloudcosttree|" + seed))
	return prefix + "0" + hex.EncodeToString(sum[:])[:16]
}

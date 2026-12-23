package awsmock

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// The single-resource lookups by name, ID or ARN in KMS, ACM, IAM, Route 53
// and Secrets Manager (data "aws_kms_key", "aws_kms_alias",
// "aws_acm_certificate", "aws_iam_role", "aws_iam_policy",
// "aws_iam_instance_profile", "aws_route53_zone",
// "aws_secretsmanager_secret"). What they return (ARNs, IDs, names) feeds
// other resources' arguments (kms_key_id, certificate_arn,
// iam_instance_profile, zone_id, a task definition's secret valueFrom),
// never a price, so a stand-in that echoes the request prices the same.
// The caller (the parser package, which reads the configuration) decides
// per lookup kind whether that holds for this configuration: a reference
// to any other attribute of one of these data sources (a flag, a policy
// document, a name-server list, a certificate body), or a data source that
// sends the same request and counts or reads more, blocks the kind; see
// LookupPolicy.
//
// Four of them list and filter on the client (an alias, a certificate by
// domain, a policy by name, a zone by name): the request doesn't carry
// what is looked up, so the mock answers with one entry per name the
// configuration writes literally, and nothing else.

// Lookup kinds, for LookupPolicy.Blocked and Answer.Kind.
const (
	KindKMSKey             = "kms-key"
	KindKMSAlias           = "kms-alias"
	KindACMCertificate     = "acm-certificate"
	KindIAMRole            = "iam-role"
	KindIAMPolicy          = "iam-policy"
	KindIAMInstanceProfile = "iam-instance-profile"
	KindRoute53Zone        = "route53-zone"
	KindRoute53ZoneByName  = "route53-zone-by-name"
	KindRoute53PrivateNS   = "route53-private-ns"
	KindSecret             = "secretsmanager-secret"
)

// LookupKinds is every kind above, for a caller that blocks them all.
var LookupKinds = []string{KindKMSKey, KindKMSAlias, KindACMCertificate, KindIAMRole, KindIAMPolicy, KindIAMInstanceProfile, KindRoute53Zone, KindRoute53ZoneByName, KindRoute53PrivateNS, KindSecret}

// LookupPolicy is what the configuration lets the mock answer outside
// EC2, STS and SSM.
type LookupPolicy struct {
	// Blocked kinds are never answered.
	Blocked map[string]bool
	// KMSAliases are the alias names data "aws_kms_alias" blocks write
	// literally ("alias/app").
	KMSAliases []string
	// ACMCertificates are the literal domain (and certificate type, ""
	// when not filtered) of each data "aws_acm_certificate".
	ACMCertificates []ACMCertificate
	// IAMPolicyNames are the literal names of data "aws_iam_policy"
	// blocks that look a policy up by name.
	IAMPolicyNames []string
	// Route53Zones are the literal names (and private_zone) of each data
	// "aws_route53_zone" that looks a zone up by name.
	Route53Zones []Route53Zone
}

// ACMCertificate is one data "aws_acm_certificate" lookup.
type ACMCertificate struct {
	Domain string
	Type   string // AMAZON_ISSUED, IMPORTED, PRIVATE; "" for any
}

// Route53Zone is one data "aws_route53_zone" lookup by name.
type Route53Zone struct {
	Name    string // without the trailing dot
	Private bool
}

func (s *Server) lookups() LookupPolicy {
	s.lookupsOnce.Do(func() {
		if s.cfg.Lookups != nil {
			s.lookupPolicy = s.cfg.Lookups()
		} else {
			s.lookupPolicy = LookupPolicy{Blocked: map[string]bool{}}
			for _, k := range LookupKinds {
				s.lookupPolicy.Blocked[k] = true
			}
		}
		if s.lookupPolicy.Blocked == nil {
			s.lookupPolicy.Blocked = map[string]bool{}
		}
	})
	return s.lookupPolicy
}

func (s *Server) lookupBlocked(kind string) bool {
	return s.lookups().Blocked[kind]
}

// partition is the ARN partition of a region.
func partition(region string) string {
	switch {
	case strings.HasPrefix(region, "cn-"):
		return "aws-cn"
	case strings.HasPrefix(region, "us-gov-"):
		return "aws-us-gov"
	}
	return "aws"
}

// standInUUID is a stable UUID-shaped ID (a KMS key ID) derived from seed.
func standInUUID(seed string) string {
	h := strings.TrimPrefix(standInID("", seed), "0")
	h2 := strings.TrimPrefix(standInID("", seed+"|2"), "0")
	all := h + h2
	return fmt.Sprintf("%s-%s-%s-%s-%s", all[0:8], all[8:12], "4"+all[13:16], "8"+all[17:20], all[20:32])
}

// standInUpper is n stable upper-case alphanumeric characters (IAM unique
// IDs, Route 53 zone IDs) derived from seed.
func standInUpper(seed string, n int) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	h := standInID("", seed) + standInID("", seed+"|2") + standInID("", seed+"|3")
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = alphabet[int(h[i%len(h)])%len(alphabet)]
	}
	return string(out)
}

// readJSON decodes an AWS JSON-protocol request body into v.
func readJSON(r *http.Request, v interface{}) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return false
	}
	if len(body) == 0 {
		return true
	}
	return json.Unmarshal(body, v) == nil
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	json.NewEncoder(w).Encode(v) //nolint:errcheck
}

// jsonUnrecognizedClient is what AWS's JSON-protocol services answer
// throwaway keys with.
func jsonUnrecognizedClient(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	w.WriteHeader(http.StatusBadRequest)
	fmt.Fprint(w, `{"__type":"UnrecognizedClientException","message":"The security token included in the request is invalid."}`)
}

// xmlInvalidClientToken is what IAM and Route 53 answer throwaway keys
// with.
func xmlInvalidClientToken(w http.ResponseWriter, ns string) {
	w.Header().Set("Content-Type", "text/xml")
	w.WriteHeader(http.StatusForbidden)
	fmt.Fprintf(w, `<ErrorResponse xmlns="%s"><Error><Type>Sender</Type><Code>InvalidClientTokenId</Code><Message>The security token included in the request is invalid.</Message></Error><RequestId>cloudcosttree-preview</RequestId></ErrorResponse>`, ns)
}

// standInTime is the creation time every stand-in carries (epoch
// seconds, 2026-01-01T00:00:00Z).
const standInTime = 1767225600

// Package awsmock is a small local stand-in for the few AWS API calls that
// Terraform `data` blocks make while planning, used only by the
// credential-free fallback (no usable AWS credentials). The AWS provider's
// `endpoints {}` for ec2, sts and ssm point at it; every other service still
// goes to AWS with throwaway keys and fails as before.
//
// The rule it is built around: answer ONLY a lookup whose stand-in answer
// gives the same cost estimate as the real one. Anything else gets the same
// rejection AWS gives throwaway keys (401 AuthFailure and the like), so the
// plan fails on that block exactly as it did before this package existed
// and the caller's "needs AWS credentials" message names it.
package awsmock

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// AccountID is the stand-in account every answer uses (AWS's own
// documentation example account).
const AccountID = "123456789012"

// Config says what the server may answer.
type Config struct {
	// BlockedEC2Actions returns the EC2 actions never answered (e.g.
	// "DescribeSubnets" when the configuration has a data "aws_subnets",
	// whose request is identical to a data "aws_subnet" one but whose
	// result count can change the total). Called once, on the first EC2
	// request: by then terraform init has installed every module, so the
	// caller can read them all. nil blocks nothing.
	BlockedEC2Actions func() map[string]bool
	// PublicAMIParameter reports whether an SSM parameter name is one of
	// AWS's public AMI parameters whose OS the caller reads from the name
	// itself (so the stand-in AMI ID it returns prices the same).
	PublicAMIParameter func(name string) bool
	// Lookups says which KMS, ACM, IAM, Route 53 and Secrets Manager
	// lookups may be answered (see LookupPolicy). Called once, on the
	// first such request. nil answers none of them.
	Lookups func() LookupPolicy
}

// Answer is one lookup the server answered with a stand-in value.
type Answer struct {
	Kind   string // "availability-zones", "ami", "account", "network", "ssm-ami", or a lookup kind (KindKMSKey, ...)
	Region string
	Detail string // e.g. the AMI name filter or the SSM parameter name
}

// Server is a running mock. Close it when the plan is done.
type Server struct {
	cfg      Config
	listener net.Listener
	http     *http.Server

	mu      sync.Mutex
	answers []Answer

	blockedOnce sync.Once
	blocked     map[string]bool

	lookupsOnce  sync.Once
	lookupPolicy LookupPolicy
}

// Start listens on a free 127.0.0.1 port.
func Start(cfg Config) (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, listener: ln}
	mux := http.NewServeMux()
	// Both spellings: the AWS SDK for Go v2 (provider 6.x) posts to the
	// endpoint as given, v1 (provider 5.x, still pinned by many configs)
	// adds a trailing slash.
	for path, h := range map[string]http.HandlerFunc{
		"/ec2": s.handleEC2, "/sts": s.handleSTS, "/ssm": s.handleSSM,
		"/kms": s.handleKMS, "/acm": s.handleACM, "/iam": s.handleIAM,
		"/route53": s.handleRoute53, "/secretsmanager": s.handleSecretsManager,
	} {
		mux.HandleFunc(path, h)
		mux.HandleFunc(path+"/", h)
	}
	s.http = &http.Server{Handler: mux}
	go s.http.Serve(ln) //nolint:errcheck // returns ErrServerClosed on Close
	return s, nil
}

// URL is the server's base URL, e.g. http://127.0.0.1:53211.
func (s *Server) URL() string { return "http://" + s.listener.Addr().String() }

// endpointServices are the provider endpoints the server takes over.
var endpointServices = []string{"ec2", "sts", "ssm", "kms", "acm", "iam", "route53", "secretsmanager"}

// EndpointsBlock is the provider "aws" nested block that points every
// service in endpointServices at the server, indented for a provider
// block body.
func (s *Server) EndpointsBlock() string {
	u := s.URL()
	var b strings.Builder
	b.WriteString("\n  endpoints {\n")
	for _, svc := range endpointServices {
		fmt.Fprintf(&b, "    %s = %q\n", svc, u+"/"+svc)
	}
	b.WriteString("  }\n")
	return b.String()
}

// Close stops the server.
func (s *Server) Close() { s.http.Close() }

// Answers is every lookup answered, deduplicated, in a stable order.
func (s *Server) Answers() []Answer {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[Answer]bool{}
	var out []Answer
	for _, a := range s.answers {
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		if out[i].Region != out[j].Region {
			return out[i].Region < out[j].Region
		}
		return out[i].Detail < out[j].Detail
	})
	return out
}

func (s *Server) isBlocked(action string) bool {
	s.blockedOnce.Do(func() {
		if s.cfg.BlockedEC2Actions != nil {
			s.blocked = s.cfg.BlockedEC2Actions()
		}
	})
	return s.blocked[action]
}

func (s *Server) record(a Answer) {
	s.mu.Lock()
	s.answers = append(s.answers, a)
	s.mu.Unlock()
}

// credentialRegionRE pulls the region out of a SigV4 Authorization header:
// Credential=AKID/20261222/us-east-1/ec2/aws4_request.
var credentialRegionRE = regexp.MustCompile(`Credential=[^/,]+/\d{8}/([a-z0-9-]+)/`)

func requestRegion(r *http.Request) string {
	if m := credentialRegionRE.FindStringSubmatch(r.Header.Get("Authorization")); m != nil {
		return m[1]
	}
	return ""
}

// queryParams parses an AWS Query-protocol request (EC2, STS): a
// form-encoded POST body, or the URL query for a GET.
func queryParams(r *http.Request) (url.Values, error) {
	if r.Method == http.MethodGet {
		return r.URL.Query(), nil
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	return url.ParseQuery(string(body))
}

// indexedList reads Prefix.1, Prefix.2, ... in order.
func indexedList(v url.Values, prefix string) []string {
	var out []string
	for i := 1; ; i++ {
		val, ok := v[fmt.Sprintf("%s.%d", prefix, i)]
		if !ok || len(val) == 0 {
			return out
		}
		out = append(out, val[0])
	}
}

// filter is one EC2 Filter.N (Name plus its Value.M list).
type filter struct {
	name   string
	values []string
}

func filters(v url.Values) []filter {
	var out []filter
	for i := 1; ; i++ {
		name := v.Get(fmt.Sprintf("Filter.%d.Name", i))
		if name == "" {
			return out
		}
		out = append(out, filter{name: name, values: indexedList(v, fmt.Sprintf("Filter.%d.Value", i))})
	}
}

// globMatch is EC2 filter matching: * any run, ? one character.
func globMatch(pattern, s string) bool {
	if pattern == "" {
		return s == ""
	}
	switch pattern[0] {
	case '*':
		for i := 0; i <= len(s); i++ {
			if globMatch(pattern[1:], s[i:]) {
				return true
			}
		}
		return false
	case '?':
		return s != "" && globMatch(pattern[1:], s[1:])
	default:
		return s != "" && s[0] == pattern[0] && globMatch(pattern[1:], s[1:])
	}
}

func anyGlobMatch(patterns []string, s string) bool {
	for _, p := range patterns {
		if globMatch(p, s) {
			return true
		}
	}
	return false
}

// hasWildcard reports whether an EC2 filter value is a pattern.
func hasWildcard(s string) bool { return strings.ContainsAny(s, "*?") }

const ec2Namespace = "http://ec2.amazonaws.com/doc/2016-11-15/"

// ec2AuthFailure is EC2's answer to throwaway keys, byte for byte the shape
// the provider already turns into the "needs AWS credentials" diagnostic.
func ec2AuthFailure(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/xml;charset=UTF-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?>
<Response><Errors><Error><Code>AuthFailure</Code><Message>AWS was not able to validate the provided access credentials</Message></Error></Errors><RequestID>cloudcosttree-preview</RequestID></Response>`)
}

func stsInvalidToken(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/xml")
	w.WriteHeader(http.StatusForbidden)
	_, _ = io.WriteString(w, `<ErrorResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><Error><Type>Sender</Type><Code>InvalidClientTokenId</Code><Message>The security token included in the request is invalid.</Message></Error><RequestId>cloudcosttree-preview</RequestId></ErrorResponse>`)
}

func ssmUnrecognizedClient(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	w.WriteHeader(http.StatusBadRequest)
	_, _ = io.WriteString(w, `{"__type":"UnrecognizedClientException","message":"The security token included in the request is invalid."}`)
}

package parser

import "testing"

func TestRoute53HealthCheckEndpointClassification(t *testing.T) {
	for _, tc := range []struct {
		checkType, fqdn, ip, want string
	}{
		{"CALCULATED", "", "", "aws"},
		{"CLOUDWATCH_METRIC", "", "", "aws"},
		{"HTTPS", "", "", "aws"}, // computed from another resource
		{"HTTP", "my-lb-123.us-east-1.elb.amazonaws.com", "", "aws"},
		{"HTTPS", "d111111abcdef8.cloudfront.net.", "", "aws"},
		{"HTTPS", "abc.lambda-url.us-east-1.on.aws", "", "aws"},
		{"HTTPS", "example.com", "", ""},
		{"TCP", "", "203.0.113.10", ""},
	} {
		if got := route53HealthCheckEndpoint(tc.checkType, tc.fqdn, tc.ip); got != tc.want {
			t.Errorf("%s %q %q = %q, want %q", tc.checkType, tc.fqdn, tc.ip, got, tc.want)
		}
	}
	cfn, err := loadCloudFormationBytes([]byte(`{"Resources":{"H":{"Type":"AWS::Route53::HealthCheck","Properties":{"HealthCheckConfig":{"Type":"HTTPS","FullyQualifiedDomainName":"example.com"}}},
		"L":{"Type":"AWS::Route53::HealthCheck","Properties":{"HealthCheckConfig":{"Type":"HTTPS","FullyQualifiedDomainName":{"Fn::GetAtt":["LB","DNSName"]}}}}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range cfn.Resources {
		want := map[string]string{"H": "", "L": "aws"}[r.Name]
		if r.Route53HealthCheckEndpoint != want {
			t.Errorf("CFN %s: endpoint = %q, want %q", r.Name, r.Route53HealthCheckEndpoint, want)
		}
	}
}

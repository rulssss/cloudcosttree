package parser

import "testing"

// TestACMCertificateExportDomainCounts confirms the real AWS billing rule:
// no surcharge unless export is explicitly enabled or the certificate is
// Private-CA-issued (billed under Private CA's own SKUs instead), domain
// names are deduplicated across domain_name+SANs, and standard vs.
// wildcard FQDNs are counted separately since AWS charges a different real
// rate for each.
func TestACMCertificateExportDomainCounts(t *testing.T) {
	cases := []struct {
		name                    string
		exportEnabled           bool
		certificateAuthorityArn string
		domainName              string
		sans                    []string
		wantWildcard            int
		wantStandard            int
	}{
		{"export disabled, no charge", false, "", "example.com", []string{"*.example.com"}, 0, 0},
		{"private CA, no charge even if export enabled", true, "arn:aws:acm-pca:us-east-1:123456789012:certificate-authority/abc", "example.com", nil, 0, 0},
		{"standard FQDN alone", true, "", "example.com", nil, 0, 1},
		{"wildcard alone", true, "", "*.example.com", nil, 1, 0},
		{"domain + mixed SANs", true, "", "example.com", []string{"www.example.com", "*.api.example.com"}, 1, 2},
		{"duplicate domain not double-counted", true, "", "example.com", []string{"example.com"}, 0, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotWildcard, gotStandard := acmCertificateExportDomainCounts(tc.exportEnabled, tc.certificateAuthorityArn, tc.domainName, tc.sans)
			if gotWildcard != tc.wantWildcard || gotStandard != tc.wantStandard {
				t.Errorf("acmCertificateExportDomainCounts(...) = (%d, %d), want (%d, %d)", gotWildcard, gotStandard, tc.wantWildcard, tc.wantStandard)
			}
		})
	}
}

// TestBuildTerraformInfrastructureResolvesACMCertificateExport covers the
// Terraform aws_acm_certificate case's real options.export/domain_name/
// subject_alternative_names/certificate_authority_arn read.
func TestBuildTerraformInfrastructureResolvesACMCertificateExport(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_acm_certificate.multi",
						"type": "aws_acm_certificate",
						"name": "multi",
						"values": {
							"domain_name": "example.com",
							"subject_alternative_names": ["www.example.com", "*.api.example.com"],
							"options": [{"export": "ENABLED"}]
						}
					},
					{
						"address": "aws_acm_certificate.free",
						"type": "aws_acm_certificate",
						"name": "free",
						"values": {"domain_name": "free.example.com"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2: %+v", len(infra.Resources), infra.Resources)
	}
	for _, r := range infra.Resources {
		if r.Type != "acm_certificate" {
			t.Errorf("Type = %q, want acm_certificate", r.Type)
		}
		switch r.Name {
		case "multi":
			if r.ACMCertificateStandardDomains != 2 || r.ACMCertificateWildcardDomains != 1 {
				t.Errorf("multi: standard=%d wildcard=%d, want standard=2 wildcard=1", r.ACMCertificateStandardDomains, r.ACMCertificateWildcardDomains)
			}
		case "free":
			if r.ACMCertificateStandardDomains != 0 || r.ACMCertificateWildcardDomains != 0 {
				t.Errorf("free: standard=%d wildcard=%d, want 0/0 (export not enabled)", r.ACMCertificateStandardDomains, r.ACMCertificateWildcardDomains)
			}
		}
	}
}

// TestLoadCloudFormationResolvesACMCertificateExport mirrors the Terraform
// coverage above for AWS::CertificateManager::Certificate.
func TestLoadCloudFormationResolvesACMCertificateExport(t *testing.T) {
	const sample = `{
  "Resources": {
    "Wildcard": {
      "Type": "AWS::CertificateManager::Certificate",
      "Properties": {
        "DomainName": "*.example.com",
        "CertificateExport": "ENABLED"
      }
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "acm_certificate" {
		t.Errorf("Type = %q, want acm_certificate", r.Type)
	}
	if r.ACMCertificateWildcardDomains != 1 || r.ACMCertificateStandardDomains != 0 {
		t.Errorf("wildcard=%d standard=%d, want wildcard=1 standard=0", r.ACMCertificateWildcardDomains, r.ACMCertificateStandardDomains)
	}
}

// TestLoadPulumiResolvesACMCertificateExport mirrors the Terraform coverage
// above for aws:acm/certificate:Certificate.
func TestLoadPulumiResolvesACMCertificateExport(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:acm/certificate:Certificate::standard", "type": "aws:acm/certificate:Certificate", "custom": true, "inputs": {
        "domainName": "example.com",
        "options": {"export": "ENABLED"}
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "acm_certificate" {
		t.Errorf("Type = %q, want acm_certificate", r.Type)
	}
	if r.ACMCertificateStandardDomains != 1 || r.ACMCertificateWildcardDomains != 0 {
		t.Errorf("standard=%d wildcard=%d, want standard=1 wildcard=0", r.ACMCertificateStandardDomains, r.ACMCertificateWildcardDomains)
	}
}

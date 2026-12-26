package parser

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

const (
	wantAssumeRoleOverride  = "assume_role {\n    role_arn = \"\"\n  }"
	wantWebIdentityOverride = "assume_role_with_web_identity {\n    role_arn           = \"\"\n    web_identity_token = \"cloudcosttree\"\n  }"
	wantAccountListsCleared = "  allowed_account_ids         = null\n  forbidden_account_ids       = null\n"
)

// The credential-free retry neutralizes the same provider settings the
// offline plan does: the account lists always, each assume_role block only
// when the provider has it.
func TestCredentialFreeOverrideAuth(t *testing.T) {
	plain := credentialFreeOverride(nil, nil)
	if !strings.Contains(plain, wantAccountListsCleared) {
		t.Errorf("account lists not cleared:\n%s", plain)
	}
	if strings.Contains(plain, "assume_role") {
		t.Errorf("no assume_role in the provider, yet the override has one:\n%s", plain)
	}
	got := credentialFreeOverride(nil, map[string]bool{"assume_role": true, "assume_role_with_web_identity": true, "default_tags": true})
	if !strings.Contains(got, wantAssumeRoleOverride) || !strings.Contains(got, wantWebIdentityOverride) {
		t.Errorf("assume_role blocks not replaced:\n%s", got)
	}
	if strings.Contains(got, "default_tags") {
		t.Errorf("only the auth blocks are replaced:\n%s", got)
	}
	if !strings.Contains(got, `access_key                  = "cloudcosttree-fallback"`) || !strings.HasSuffix(got, "  }\n}\n") {
		t.Errorf("unexpected override:\n%s", got)
	}
}

// Atmos writes a stack's providers section to providers_override.tf.json:
// its assume_role counts, an aliased provider's doesn't, and both JSON
// shapes (object, list) are read.
func TestDefaultAWSProviderBlocksReadsTFJSON(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "providers_override.tf.json"), `{"provider": {"aws": {"profile": "x", "assume_role": {"role_arn": "arn:aws:iam::111111111111:role/deploy"}}}}`)
	writeFile(t, filepath.Join(dir, "other.tf.json"), `{"provider": [{"aws": [{"alias": "eu", "assume_role_with_web_identity": {"role_arn": "r"}}]}]}`)
	writeFile(t, filepath.Join(dir, "broken.tf.json"), `{not json`)
	got := defaultAWSProviderBlocks(dir)
	if !got["assume_role"] || got["assume_role_with_web_identity"] || got["profile"] {
		t.Errorf("blocks = %v, want only assume_role (the web identity one is on an aliased provider; profile is a string)", got)
	}

	list := t.TempDir()
	writeFile(t, filepath.Join(list, "p.tf.json"), `{"provider": {"aws": [{"assume_role_with_web_identity": [{"role_arn": "r", "web_identity_token_file": "/t"}]}]}}`)
	if got := defaultAWSProviderBlocks(list); !got["assume_role_with_web_identity"] {
		t.Errorf("list shapes: blocks = %v, want assume_role_with_web_identity", got)
	}
}

func TestAtmosAWSProviderBlocks(t *testing.T) {
	got := atmosAWSProviderBlocks(map[string]any{
		"aws":    map[string]any{"region": "us-east-1", "allowed_account_ids": []any{"111111111111"}, "assume_role": map[string]any{"role_arn": "r"}},
		"google": map[string]any{"impersonate": map[string]any{"x": 1}},
	})
	if len(got) != 1 || !got["assume_role"] {
		t.Errorf("blocks = %v, want only assume_role", got)
	}
	if atmosAWSProviderBlocks(nil) != nil {
		t.Error("no providers section, no blocks")
	}
	pairs := collectAtmosStackComponentsFromDescribe(map[string]atmosDescribeStackEntry{"dev": {Components: struct {
		Terraform map[string]atmosDescribeComponentEntry `json:"terraform"`
	}{Terraform: map[string]atmosDescribeComponentEntry{"web": {Providers: map[string]any{"aws": map[string]any{"assume_role": map[string]any{"role_arn": "r"}}}}}}}})
	if len(pairs) != 1 || !pairs[0].AWSProviderBlocks["assume_role"] {
		t.Errorf("pairs = %+v, want dev/web with assume_role", pairs)
	}
}

// assumeRoleProvider is a provider "aws" a multi-account repository has:
// an allowed account and a role to assume, both of which fail a plan with
// throwaway keys unless neutralized.
const assumeRoleProvider = `provider "aws" {
  region              = "us-east-1"
  allowed_account_ids = ["111111111111"]
  assume_role {
    role_arn = "arn:aws:iam::111111111111:role/deploy"
  }
}
`

// The credential-free retry and the offline plan, live, on a provider with
// an account list and assume_role, then with a web identity: both plan
// through the mock with provider 5.x and 6.x, same as without them.
func TestCredentialFreeAssumeRoleLive(t *testing.T) {
	requireLiveTF(t)
	webIdentity := strings.Replace(assumeRoleProvider, "  assume_role {\n    role_arn = \"arn:aws:iam::111111111111:role/deploy\"\n  }\n",
		"  assume_role_with_web_identity {\n    role_arn                = \"arn:aws:iam::111111111111:role/ci\"\n    web_identity_token_file = \"/nonexistent/token\"\n  }\n", 1)
	for _, version := range []string{"~> 5.0", "~> 6.0"} {
		for provName, prov := range map[string]string{"assume_role": assumeRoleProvider, "web_identity": webIdentity} {
			for loaderName, load := range datamockLoaders {
				t.Run(version+"/"+provName+"/"+loaderName, func(t *testing.T) {
					offlineTestEnv(t)
					dir := t.TempDir()
					writeFile(t, filepath.Join(dir, "versions.tf"), "terraform {\n  required_providers {\n    aws = { source = \"hashicorp/aws\", version = \""+version+"\" }\n  }\n}\n")
					writeFile(t, filepath.Join(dir, "provider.tf"), prov)
					writeFile(t, filepath.Join(dir, "main.tf"), `
data "aws_availability_zones" "a" { state = "available" }
resource "aws_instance" "web" {
  count         = length(data.aws_availability_zones.a.names)
  ami           = "ami-0c55b159cbfafe1f0"
  instance_type = "t3.micro"
}
`)
					TakeStandInData()
					infra, err := load(dir)
					if err != nil {
						t.Fatalf("load: %v", err)
					}
					n := 0
					for _, r := range flattenResources(infra.Resources) {
						if r.Type == "ec2" {
							n++
						}
					}
					if n != 6 {
						t.Errorf("%d instances, want 6 (us-east-1's default AZs, from the mock)", n)
					}
					if TakeStandInData().Notice == "" {
						t.Error("no stand-in notice")
					}
					assertNoCredentialFreeOverrideLeft(t, dir)
				})
			}
		}
	}
}

// A provider whose role can't be assumed here (no permission, or a CI
// web-identity token file absent on this machine) is an authentication
// failure, so the credential-free retry runs, not a configuration error.
// Real provider 5.100 output.
func TestAssumeRoleFailureIsAuthFailure(t *testing.T) {
	webIdentity := `Error: Cannot assume IAM Role with web identity

  with provider["registry.terraform.io/hashicorp/aws"],
  on main.tf line 6, in provider "aws":
   6: provider "aws" {

IAM Role (arn:aws:iam::111111111111:role/ci) cannot be assumed with web
identity token.

Error: failed to retrieve jwt from provide source, unable to read file at
/nonexistent/token: open /nonexistent/token: no such file or directory`
	assumeRole := "Error: Cannot assume IAM Role\n\nIAM Role (arn:aws:iam::111111111111:role/deploy) cannot be assumed."
	for name, msg := range map[string]string{"web identity": webIdentity, "assume_role": assumeRole} {
		if !isAWSAuthFailure(errors.New(msg)) {
			t.Errorf("%s: not an auth failure", name)
		}
		if isTerraformConfigFailure(msg) {
			t.Errorf("%s: reads as a configuration error", name)
		}
	}
	if got := authFailureReason(webIdentity); !strings.Contains(got, "web-identity token") {
		t.Errorf("web identity reason = %q", got)
	}
	if got := authFailureReason(assumeRole); !strings.Contains(got, "assume_role role couldn't be assumed") {
		t.Errorf("assume_role reason = %q", got)
	}
}

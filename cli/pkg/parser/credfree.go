package parser

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/rulssss/cloudcosttree/cli/pkg/parser/awsmock"
)

// The pieces of a credential-free retry (see retryPlanCredentialFree)
// that the Terragrunt and Atmos loaders share with plain Terraform: the
// provider override, where it is written, the environment the retry runs
// with and the data-source mock it points at.

// credentialFreeOverride is the provider "aws" override of a
// credential-free retry, pointed at mock when there is one.
func credentialFreeOverride(mock *awsmock.Server) string {
	return `provider "aws" {
  profile                     = ""
  access_key                  = "cloudcosttree-fallback"
  secret_key                  = "cloudcosttree-fallback"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_region_validation      = true
` + mockEndpoints(mock) + `}
`
}

// writeCredentialFreeOverrides writes content as credentialFreeOverrideFile
// into every directory of dirs (each once) and returns the function that
// removes them all again. On an error it removes what it already wrote.
func writeCredentialFreeOverrides(dirs []string, content string) (func(), error) {
	var written []string
	cleanup := func() {
		for _, p := range written {
			_ = os.Remove(p)
		}
	}
	seen := map[string]bool{}
	for _, d := range dirs {
		p := filepath.Join(d, credentialFreeOverrideFile)
		if seen[p] {
			continue
		}
		seen[p] = true
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			cleanup()
			return func() {}, fmt.Errorf("could not write credential-free override: %w", err)
		}
		written = append(written, p)
	}
	return cleanup, nil
}

// credentialFreeEnv is env without the profile variables: the override
// clears the provider block's own `profile`, but the AWS SDK still reads
// AWS_PROFILE/AWS_DEFAULT_PROFILE and fails on a profile that doesn't
// exist before the throwaway keys are ever used.
func credentialFreeEnv(env []string) []string {
	return envWithout(env, "AWS_PROFILE", "AWS_DEFAULT_PROFILE")
}

// mockRoot is one root module a credential-free plan runs in, with its
// TF_DATA_DIR (where Terraform recorded the modules it installed).
type mockRoot struct {
	dir, dataDir string
}

// blockedMockActionsAcross is blockedMockActions for several root modules
// planned against one mock: an action any of them makes ambiguous is
// blocked for all. No root at all blocks every shared action: nothing was
// read, so a plural lookup can't be ruled out.
func blockedMockActionsAcross(roots []mockRoot) map[string]bool {
	out := map[string]bool{}
	if len(roots) == 0 {
		for _, a := range pluralLookups {
			out[a] = true
		}
		return out
	}
	for _, r := range roots {
		for a := range blockedMockActions(r.dir, r.dataDir) {
			out[a] = true
		}
	}
	return out
}

// setCredentialFallbackNoticeFor records the notice of a credential-free
// retry that planned, authErr being the original authentication failure.
func setCredentialFallbackNoticeFor(authErr error) {
	setCredentialFallbackNotice(fmt.Sprintf("could not authenticate to AWS (%s) — analyzing as a credential-free preview instead. --with-usage and any real AWS resource IDs/facts stay unavailable until valid credentials are available.", awsAPIErrorLine(authErr)))
}

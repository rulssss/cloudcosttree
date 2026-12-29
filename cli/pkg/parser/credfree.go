package parser

import (
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser/awsmock"
)

// The pieces of a credential-free retry (see retryPlanCredentialFree)
// that the Terragrunt and Atmos loaders share with plain Terraform: the
// provider override, where it is written, the environment the retry runs
// with and the data-source mock it points at.

// credentialFreeOverride is the provider "aws" override of a
// credential-free retry, pointed at mock when there is one. nested is the
// set of nested block types the real provider has (defaultAWSProviderBlocks
// of the folders it is planned in): see awsProviderAuthOverride.
func credentialFreeOverride(mock *awsmock.Server, nested map[string]bool) string {
	return throwawayProviderOverride("cloudcosttree-fallback", nested, mockEndpoints(mock))
}

// writeCredentialFreeOverrides writes contentFor(dir) as
// credentialFreeOverrideFile into every directory of dirs (each once) and
// returns the function that removes them all again. On an error it removes
// what it already wrote.
func writeCredentialFreeOverrides(dirs []string, contentFor func(dir string) string) (func(), error) {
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
		if err := os.WriteFile(p, []byte(contentFor(d)), 0o600); err != nil {
			cleanup()
			return func() {}, i18n.Errorf("could not write credential-free override: %w", err)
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

// planWithoutCredentials: something was read with no AWS credentials since
// the last TakeWithoutCredentials.
var planWithoutCredentials atomic.Bool

// TakeWithoutCredentials reports, and clears, whether an input was read as a
// credential-free preview because AWS refused the credentials (or there were
// none). The notices say it to people, in their language; this is for code.
func TakeWithoutCredentials() bool { return planWithoutCredentials.Swap(false) }

// setCredentialFallbackNoticeFor records the notice of a credential-free
// retry that planned, authErr being the original authentication failure.
func setCredentialFallbackNoticeFor(authErr error) {
	planWithoutCredentials.Store(true)
	setCredentialFallbackNotice(i18n.N("could not authenticate to AWS (%s) — analyzing as a credential-free preview instead. --with-usage and any real AWS resource IDs/facts stay unavailable until valid credentials are available.", awsAPIErrorLine(authErr)))
}

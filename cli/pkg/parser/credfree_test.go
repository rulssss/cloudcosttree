package parser

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// Terraform merges override files in lexical order and the last one wins,
// so the credential-free override has to sort after the override files a
// configuration (or Atmos, from a stack's `providers` section) has of its
// own: an earlier one setting `profile` brought the failing profile back
// (seen with Atmos 1.235.1).
func TestCredentialFreeOverrideSortsLast(t *testing.T) {
	names := []string{
		credentialFreeOverrideFile,
		"override.tf",
		"providers_override.tf.json",
		"backend_override.tf.json",
		"zz_override.tf",
		"zzz_override.tf",
		"provider_override.tf",
	}
	sort.Strings(names)
	if names[len(names)-1] != credentialFreeOverrideFile {
		t.Fatalf("%s sorts before %s", credentialFreeOverrideFile, names[len(names)-1])
	}
}

func TestWriteCredentialFreeOverrides(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	cleanup, err := writeCredentialFreeOverrides([]string{a, b, a}, func(string) string { return "x" })
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{a, b} {
		got, err := os.ReadFile(filepath.Join(d, credentialFreeOverrideFile))
		if err != nil || string(got) != "x" {
			t.Fatalf("override in %s = %q, %v", d, got, err)
		}
	}
	cleanup()
	for _, d := range []string{a, b} {
		if _, err := os.Stat(filepath.Join(d, credentialFreeOverrideFile)); !os.IsNotExist(err) {
			t.Fatalf("override left in %s (%v)", d, err)
		}
	}
}

// A directory that can't be written stops the retry with nothing left
// behind in the ones written before it.
func TestWriteCredentialFreeOverridesRollsBack(t *testing.T) {
	a := t.TempDir()
	missing := filepath.Join(t.TempDir(), "gone")
	if _, err := writeCredentialFreeOverrides([]string{a, missing}, func(string) string { return "x" }); err == nil {
		t.Fatal("expected an error for a missing directory")
	}
	if _, err := os.Stat(filepath.Join(a, credentialFreeOverrideFile)); !os.IsNotExist(err) {
		t.Fatalf("override left in %s after the failed write (%v)", a, err)
	}
}

func TestCredentialFreeEnv(t *testing.T) {
	got := credentialFreeEnv([]string{"AWS_PROFILE=x", "AWS_DEFAULT_PROFILE=y", "AWS_REGION=us-east-1", "AWS_PROFILE_EXTRA=z"})
	want := []string{"AWS_REGION=us-east-1", "AWS_PROFILE_EXTRA=z"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("credentialFreeEnv = %v, want %v", got, want)
	}
}

// One mock answers several root modules: a plural lookup in any of them
// blocks the shared action for all, and no root read blocks them all.
func TestBlockedMockActionsAcross(t *testing.T) {
	plain, plural := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(plain, "main.tf"), `data "aws_subnet" "one" { id = "subnet-1" }`)
	writeFile(t, filepath.Join(plural, "main.tf"), `data "aws_subnets" "all" {}`)

	got := blockedMockActionsAcross([]mockRoot{
		{dir: plain, dataDir: filepath.Join(plain, ".terraform")},
		{dir: plural, dataDir: filepath.Join(plural, ".terraform")},
	})
	if !got["DescribeSubnets"] || len(got) != 1 {
		t.Fatalf("blocked = %v, want only DescribeSubnets", got)
	}
	if got := blockedMockActionsAcross([]mockRoot{{dir: plain, dataDir: filepath.Join(plain, ".terraform")}}); len(got) != 0 {
		t.Fatalf("blocked without a plural lookup = %v", got)
	}
	all := blockedMockActionsAcross(nil)
	for _, a := range pluralLookups {
		if !all[a] {
			t.Fatalf("no roots: %s not blocked (%v)", a, all)
		}
	}
}

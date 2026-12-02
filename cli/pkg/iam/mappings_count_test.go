package iam

import (
	"strings"
	"testing"
)

// documentedMappingCount is the resource-type coverage number quoted in the
// docs (README.md's "Known limitations" and "Free vs Roots" table, plus the
// website). Nothing else pins it, so before this test it could drift
// silently every time a mapping was added or removed.
//
// When this fails: run `go test ./pkg/iam/ -run TestMappingsCount -v` to
// see the new count, update this constant, and update the three doc spots
// (`grep -rn "<old count> resource types" README.md website/`).
const documentedMappingCount = 1706

func TestMappingsCount(t *testing.T) {
	if len(Mappings) != documentedMappingCount {
		t.Errorf("len(Mappings) = %d, documented as %d — update documentedMappingCount and the docs (README.md + website)",
			len(Mappings), documentedMappingCount)
	}
}

// TestMappingsKeysAreTerraformTypes guards the table's one structural
// invariant: every key is a Terraform `aws_*` type name (the vocabulary
// mapper.go's translate layer resolves CFN/Pulumi types onto). A stray
// `AWS::…` or camelCase key would never be hit and silently pad the count.
func TestMappingsKeysAreTerraformTypes(t *testing.T) {
	for key := range Mappings {
		if !strings.HasPrefix(key, "aws_") {
			t.Errorf("Mappings key %q is not an aws_* Terraform type", key)
		}
		if strings.ToLower(key) != key {
			t.Errorf("Mappings key %q is not lowercase (Terraform type names always are)", key)
		}
	}
}

// TestMappingsEntriesNonEmpty catches a mapping added with an empty
// ActionSet — it would count toward coverage but grant nothing, so the
// generated policy would silently omit that resource type.
func TestMappingsEntriesNonEmpty(t *testing.T) {
	for key, set := range Mappings {
		if len(set.Create) == 0 && len(set.Read) == 0 && len(set.Update) == 0 && len(set.Delete) == 0 {
			t.Errorf("Mappings[%q] has no actions in any lifecycle — an empty entry that still counts toward coverage", key)
		}
	}
}

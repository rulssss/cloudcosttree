package usagefile

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestFilesInEveryLanguage: a usage file's comments are in the language and
// it loads the same values as the English one.
func TestFilesInEveryLanguage(t *testing.T) {
	t.Cleanup(func() { i18n.Set(i18n.English) })
	root := cost.Breakdown{Children: []cost.Breakdown{
		{Resource: model.Resource{Type: "lambda_function", Name: "api"}, AssumedVolume: true, AssumedVolumeReason: "1M invocations/month"},
		{Resource: model.Resource{Type: "dynamodb_table", Address: "aws_dynamodb_table.data", DynamoMode: "on-demand"}, AssumedVolume: true},
		{Resource: model.Resource{Type: "backup_vault", Address: "aws_backup_vault.main"}, Unavailable: true, UnavailableReason: "backup_vault monthly_gb needs a backup_resource_type in the --usage file"},
	}}
	write := func(l i18n.Lang) map[string]File {
		i18n.Set(l)
		out := map[string]File{}
		dir := t.TempDir()
		sample, own := filepath.Join(dir, "sample.yaml"), filepath.Join(dir, "own.yaml")
		if err := Init(sample, false); err != nil {
			t.Fatal(err)
		}
		if err := WriteFile(own, RenderForInfrastructure("main.tf", root), false); err != nil {
			t.Fatal(err)
		}
		for name, path := range map[string]string{"sample": sample, "own": own} {
			f, err := Load(path)
			if err != nil {
				t.Fatalf("%s: %s: %v", l, name, err)
			}
			if len(f.UnknownFields) > 0 {
				t.Errorf("%s: %s: unknown fields %v", l, name, f.UnknownFields)
			}
			out[name] = f
		}
		return out
	}
	en := write(i18n.English)
	enText := RenderForInfrastructure("main.tf", root)
	for _, l := range i18n.Langs[1:] {
		if got := write(l); !reflect.DeepEqual(got, en) {
			t.Errorf("%s: the values changed:\n%+v\nwant:\n%+v", l, got, en)
		}
		text := RenderForInfrastructure("main.tf", root)
		if strings.Contains(text, "invocations per month") || strings.Contains(text, "%!") || len(text) == len(enText) {
			t.Errorf("%s: the comments aren't translated:\n%s", l, text)
		}
		i18n.Set(i18n.English)
	}
}

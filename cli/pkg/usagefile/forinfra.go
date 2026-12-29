package usagefile

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/helptext"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// field is one usage-file key a resource type reads, with the value the
// report assumes today (so a freshly generated file changes nothing until
// it's edited).
type field struct {
	name    string
	assumed float64
	unit    string
}

// fieldsForType maps an internal resource type to the usage-file fields
// that replace its assumed volume. Types missing here have no usage-file
// field (their assumption is still listed, as a comment).
func fieldsForType(r cost.Breakdown) []field {
	t := strings.ToLower(strings.TrimSpace(r.Resource.Type))
	requests := field{"monthly_requests", cost.AssumedMonthlyRequests, i18n.N("requests per month")}
	switch t {
	case "lambda_function":
		return []field{
			{"monthly_invocations", cost.AssumedMonthlyRequests, i18n.N("invocations per month")},
			{"avg_duration_ms", cost.AssumedLambdaAvgDurationSeconds * 1000, i18n.N("average duration in milliseconds")},
		}
	case "sqs", "sqs_fifo", "sns", "sns_fifo", "api_gateway":
		return []field{requests}
	case "cloudfront", "cloudfront_distribution", "kinesis_firehose":
		return []field{{"monthly_gb", cost.AssumedMonthlyGB, i18n.N("GB per month")}}
	case "cloudwatch_log_group":
		return []field{{"monthly_gb", cost.AssumedLogGBPerMonth, i18n.N("GB ingested per month")}}
	case "s3_bucket":
		return []field{{"monthly_stored_gb", cost.AssumedBucketGB, i18n.N("GB stored (S3 Standard)")}}
	case "ecr_repository":
		return []field{{"monthly_stored_gb", cost.AssumedECRGB, i18n.N("GB of images stored")}}
	case "ecr_public_repository":
		return []field{{"monthly_stored_gb", cost.AssumedECRPublicGB, i18n.N("GB of images stored")}}
	case "efs_file_system":
		return []field{{"monthly_stored_gb", cost.AssumedFileSystemGB, i18n.N("GB stored")}}
	case "guardduty", "cloudtrail":
		return []field{{"monthly_events", cost.AssumedMonthlyEvents, i18n.N("events per month")}}
	case "securityhub":
		return []field{{"monthly_checks", cost.AssumedMonthlyComplianceChecks, i18n.N("compliance checks per month")}}
	case "config":
		return []field{{"monthly_config_items", cost.AssumedMonthlyConfigItems, i18n.N("configuration items per month")}}
	case "dynamodb_table":
		if !strings.EqualFold(strings.TrimSpace(r.Resource.DynamoMode), "on-demand") {
			return nil // provisioned capacity is declared in the IaC, not here
		}
		return []field{
			{"monthly_dynamo_read_request_units", cost.AssumedMonthlyRequests, i18n.N("read request units per month")},
			{"monthly_dynamo_write_request_units", cost.AssumedMonthlyRequests, i18n.N("write request units per month")},
		}
	}
	return nil
}

// unpricedFieldsForType are the usage-file fields that give a price to a
// type left unpriced for lack of a volume (cost's usageOnlyNoFallbackTypes),
// each with what to write. There is no assumed value to start from.
// aurora_dsql_cluster is missing: no field is named after its unit (DPUs).
func unpricedFieldsForType(r cost.Breakdown) [][2]string {
	switch strings.ToLower(strings.TrimSpace(r.Resource.Type)) {
	case "step_functions":
		if strings.EqualFold(strings.TrimSpace(r.Resource.StepFunctionsType), "EXPRESS") {
			return [][2]string{{"monthly_requests", i18n.N("executions per month")}, {"avg_duration_ms", i18n.N("average duration in milliseconds")}}
		}
		return [][2]string{{"monthly_requests", i18n.N("state transitions per month")}}
	case "datasync_task":
		return [][2]string{{"monthly_gb", i18n.N("GB transferred per month")}}
	case "kinesis_video_stream":
		return [][2]string{{"monthly_gb", i18n.N("GB ingested per month")}}
	case "cloudwatch_log_group":
		return [][2]string{{"monthly_gb", i18n.N("GB ingested per month")}}
	case "backup_vault":
		stored := i18n.N("average GB stored")
		if gb := r.Resource.MonthlyUsageQuantity; gb > 0 {
			// The entry replaces the declared size, so it has to repeat it.
			stored = i18n.N("average GB stored; the configuration declares %s, write it here too", formatNumber(gb))
		}
		return [][2]string{{"monthly_gb", stored}, {"backup_resource_type", i18n.N("what it protects: s3, efs, dynamodb... (cloudcosttree usage init lists them)")}, {"backup_storage_tier", i18n.N("warm or cold")}}
	}
	return nil
}

// unpricedResources are the resources with no price that a usage file can
// give one, sorted by key.
func unpricedResources(root cost.Breakdown) []cost.Breakdown {
	var out []cost.Breakdown
	var walk func(b cost.Breakdown)
	walk = func(b cost.Breakdown) {
		if b.Unavailable && cost.NeedsUsageFile(b.UnavailableReason) && usageKey(b) != "" && len(unpricedFieldsForType(b)) > 0 {
			out = append(out, b)
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(root)
	sort.SliceStable(out, func(i, j int) bool { return usageKey(out[i]) < usageKey(out[j]) })
	return out
}

// assumedResources walks a cost tree and returns every resource priced
// from an assumption, sorted by key.
func assumedResources(root cost.Breakdown) []cost.Breakdown {
	var out []cost.Breakdown
	var walk func(b cost.Breakdown)
	walk = func(b cost.Breakdown) {
		// A deploy-time-only Lambda is already a real ~$0; giving it the
		// assumed traffic here would bring the phantom cost back.
		if b.AssumedVolume && !b.Unavailable && !b.Resource.DeployTimeOnly && usageKey(b) != "" {
			out = append(out, b)
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(root)
	sort.SliceStable(out, func(i, j int) bool { return usageKey(out[i]) < usageKey(out[j]) })
	return out
}

// usageKey is the key Apply matches: the Terraform address, else the
// resource name (a CloudFormation logical ID).
func usageKey(b cost.Breakdown) string {
	if b.Resource.Address != "" {
		return b.Resource.Address
	}
	return b.Resource.Name
}

func formatNumber(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// yamlKey quotes a key when YAML would otherwise misread it (Terraform
// addresses with ["for_each"] keys, for example).
func yamlKey(k string) string {
	if strings.ContainsAny(k, ":#[]{},&*!|>'\"%@`") || strings.HasPrefix(k, "-") {
		return strconv.Quote(k)
	}
	return k
}

// templateEntry is one key of the file. Resources can share a key (the same
// name in two modules, the same address in two stacks), and YAML takes it
// only once.
type templateEntry struct {
	key       string
	resources []cost.Breakdown
	assumed   []field
	unpriced  [][2]string
}

func (e *templateEntry) mixedTypes() bool {
	for _, r := range e.resources {
		if !strings.EqualFold(r.Resource.Type, e.resources[0].Resource.Type) {
			return true
		}
	}
	return false
}

func templateEntries(breakdown cost.Breakdown) []*templateEntry {
	var out []*templateEntry
	byKey := map[string]*templateEntry{}
	for _, r := range append(assumedResources(breakdown), unpricedResources(breakdown)...) {
		e := byKey[usageKey(r)]
		if e == nil {
			e = &templateEntry{key: usageKey(r)}
			byKey[e.key] = e
			out = append(out, e)
		}
		e.resources = append(e.resources, r)
		if r.Unavailable {
			for _, f := range unpricedFieldsForType(r) {
				if !slices.ContainsFunc(e.unpriced, func(have [2]string) bool { return have[0] == f[0] }) &&
					!slices.ContainsFunc(e.assumed, func(have field) bool { return have.name == f[0] }) {
					e.unpriced = append(e.unpriced, f)
				}
			}
			continue
		}
		for _, f := range fieldsForType(r) {
			if !slices.ContainsFunc(e.assumed, func(have field) bool { return have.name == f.name }) {
				e.assumed = append(e.assumed, f)
			}
		}
	}
	return out
}

// HasEntries reports whether RenderForInfrastructure would write at least
// one entry for breakdown, commented ones included.
func HasEntries(breakdown cost.Breakdown) bool {
	for _, r := range assumedResources(breakdown) {
		if len(fieldsForType(r)) > 0 {
			return true
		}
	}
	return len(unpricedResources(breakdown)) > 0
}

const forInfraHeader = `#
# Every resource below is priced from an assumed volume today. Each value is
# that assumption, so this file changes nothing until you edit it: replace
# a number with the traffic you expect. 0 means no traffic (a real $0 for
# the usage part). Deleting an entry, or a field, goes back to the
# assumption.
`

// RenderForInfrastructure builds a usage file for one infrastructure:
// an entry per resource priced from an assumed volume, keyed the way
// Apply matches it, pre-filled with the value the report assumes today.
// A resource with no price until its volume is declared gets a commented
// entry. Resources whose assumption has no usage-file field are listed as
// comments, so the file says what is still assumed.
func RenderForInfrastructure(source string, breakdown cost.Breakdown) string {
	var b strings.Builder
	b.WriteString("# " + i18n.T("CloudCostTree usage file for %s", source) + "\n")
	b.WriteString(helptext.File(helptext.FilePage(forInfraHeader)))
	b.WriteString("#\n# " + i18n.T("Then run: %s", "cloudcosttree "+source+" --usage "+i18n.T("<this file>")) + "\n")
	var noField []cost.Breakdown
	var body strings.Builder
	for _, e := range templateEntries(breakdown) {
		if len(e.assumed) == 0 && len(e.unpriced) == 0 {
			noField = append(noField, e.resources...)
			continue
		}
		body.WriteString("\n")
		for _, r := range e.resources {
			switch {
			case r.Unavailable:
				body.WriteString("  # " + i18n.T("%s, not priced until this is declared. Uncomment and fill in:", r.Resource.Type) + "\n")
			case len(fieldsForType(r)) > 0:
				body.WriteString("  # " + i18n.T("%s, assumed today: %s", r.Resource.Type, r.AssumedVolumeReason) + "\n")
			}
		}
		comment := ""
		if len(e.assumed) == 0 {
			comment = "# "
		}
		switch {
		case e.mixedTypes():
			// Active, one type's volume would also price the other.
			comment = "# "
			body.WriteString("  # " + i18n.T("%d resources of different types have this key and the entry would apply to all: rename one before using it.", len(e.resources)) + "\n")
		case len(e.resources) > 1:
			body.WriteString("  # " + i18n.T("%d resources have this key: the entry applies to each of them.", len(e.resources)) + "\n")
		}
		fmt.Fprintf(&body, "  %s%s:\n", comment, yamlKey(e.key))
		for _, f := range e.assumed {
			fmt.Fprintf(&body, "  %s  %s: %s  # %s\n", comment, f.name, formatNumber(f.assumed), i18n.Tr(f.unit))
		}
		for _, f := range e.unpriced {
			fmt.Fprintf(&body, "  #   %s:  # %s\n", f[0], i18n.Tr(f[1]))
		}
	}
	if len(noField) > 0 {
		b.WriteString("#\n# " + i18n.T("Also assumed; a usage file can't change these (see the report's note):") + "\n")
		for _, e := range noField {
			fmt.Fprintf(&b, "#   %s (%s): %s\n", usageKey(e), e.Resource.Type, i18n.Tr(e.AssumedVolumeReason))
		}
	}
	b.WriteString("\nversion: \"1.0\"\n")
	if body.Len() == 0 {
		b.WriteString("# " + i18n.T("No resource in this infrastructure reads a usage-file field.") + "\nresources: {}\n")
		return b.String()
	}
	b.WriteString("resources:")
	b.WriteString(body.String())
	return b.String()
}

// WriteFile writes content to path, refusing to overwrite an existing file
// unless force is true (same rule as Init).
func WriteFile(path, content string, force bool) error {
	if !force {
		if _, err := os.Stat(path); err == nil {
			return i18n.Errorf("%s already exists (use --force to overwrite)", path)
		}
	}
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return i18n.Errorf("could not create directory %s: %w", dir, err)
		}
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

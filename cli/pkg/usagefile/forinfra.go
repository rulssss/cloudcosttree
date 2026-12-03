package usagefile

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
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
	requests := field{"monthly_requests", cost.AssumedMonthlyRequests, "requests per month"}
	switch t {
	case "lambda_function":
		return []field{
			{"monthly_invocations", cost.AssumedMonthlyRequests, "invocations per month"},
			{"avg_duration_ms", cost.AssumedLambdaAvgDurationSeconds * 1000, "average duration in milliseconds"},
		}
	case "sqs", "sqs_fifo", "sns", "sns_fifo", "api_gateway":
		return []field{requests}
	case "cloudfront", "cloudfront_distribution", "kinesis_firehose":
		return []field{{"monthly_gb", cost.AssumedMonthlyGB, "GB per month"}}
	case "cloudwatch_log_group":
		return []field{{"monthly_gb", cost.AssumedLogGBPerMonth, "GB ingested per month"}}
	case "s3_bucket":
		return []field{{"monthly_stored_gb", cost.AssumedBucketGB, "GB stored (S3 Standard)"}}
	case "ecr_repository":
		return []field{{"monthly_stored_gb", cost.AssumedECRGB, "GB of images stored"}}
	case "ecr_public_repository":
		return []field{{"monthly_stored_gb", cost.AssumedECRPublicGB, "GB of images stored"}}
	case "efs_file_system":
		return []field{{"monthly_stored_gb", cost.AssumedFileSystemGB, "GB stored"}}
	case "guardduty", "cloudtrail":
		return []field{{"monthly_events", cost.AssumedMonthlyEvents, "events per month"}}
	case "securityhub":
		return []field{{"monthly_checks", cost.AssumedMonthlyComplianceChecks, "compliance checks per month"}}
	case "config":
		return []field{{"monthly_config_items", cost.AssumedMonthlyConfigItems, "configuration items per month"}}
	case "dynamodb_table":
		if !strings.EqualFold(strings.TrimSpace(r.Resource.DynamoMode), "on-demand") {
			return nil // provisioned capacity is declared in the IaC, not here
		}
		return []field{
			{"monthly_dynamo_read_request_units", cost.AssumedMonthlyRequests, "read request units per month"},
			{"monthly_dynamo_write_request_units", cost.AssumedMonthlyRequests, "write request units per month"},
		}
	}
	return nil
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

// RenderForInfrastructure builds a usage file for one infrastructure:
// an entry per resource priced from an assumed volume, keyed the way
// Apply matches it, pre-filled with the value the report assumes today.
// Resources whose assumption has no usage-file field are listed as
// comments, so the file says what is still assumed.
func RenderForInfrastructure(source string, breakdown cost.Breakdown) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# CloudCostTree usage file for %s\n", source)
	b.WriteString(`#
# Every resource below is priced from an assumed volume today. Each value is
# that assumption, so this file changes nothing until you edit it: replace
# a number with the traffic you expect. 0 means no traffic (a real $0 for
# the usage part). Deleting an entry, or a field, goes back to the
# assumption.
`)
	fmt.Fprintf(&b, "#\n# Then run: cloudcosttree %s --usage <this file>\n", source)
	entries := assumedResources(breakdown)
	var noField []cost.Breakdown
	var body strings.Builder
	for _, e := range entries {
		fields := fieldsForType(e)
		if len(fields) == 0 {
			noField = append(noField, e)
			continue
		}
		fmt.Fprintf(&body, "\n  # %s, assumed today: %s\n", e.Resource.Type, e.AssumedVolumeReason)
		fmt.Fprintf(&body, "  %s:\n", yamlKey(usageKey(e)))
		for _, f := range fields {
			fmt.Fprintf(&body, "    %s: %s  # %s\n", f.name, formatNumber(f.assumed), f.unit)
		}
	}
	if len(noField) > 0 {
		b.WriteString("#\n# Also assumed; a usage file can't change these (see the report's note):\n")
		for _, e := range noField {
			fmt.Fprintf(&b, "#   %s (%s): %s\n", usageKey(e), e.Resource.Type, e.AssumedVolumeReason)
		}
	}
	b.WriteString("\nversion: \"1.0\"\n")
	if body.Len() == 0 {
		b.WriteString("# No resource in this infrastructure reads a usage-file field.\nresources: {}\n")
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
			return fmt.Errorf("%s already exists (use --force to overwrite)", path)
		}
	}
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("could not create directory %s: %w", dir, err)
		}
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

package iam

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// createdWith returns the actions of a plan that creates typ with the given
// attributes; unknown ones are "known after apply", and code lists the ones
// the configuration sets.
func createdWith(t *testing.T, typ string, after map[string]any, unknown, code []string) []string {
	t.Helper()
	after2 := map[string]any{}
	for k, v := range after {
		after2[k] = v
	}
	afterUnknown, expressions := map[string]any{}, map[string]any{}
	for _, k := range unknown {
		afterUnknown[k] = true
	}
	for _, k := range code {
		expressions[k] = map[string]any{}
	}
	plan := map[string]any{
		"format_version": "1.2",
		"resource_changes": []any{map[string]any{
			"address": typ + ".x", "mode": "managed", "type": typ, "name": "x",
			"change": map[string]any{"actions": []string{"create"}, "before": nil, "after": after2, "after_unknown": afterUnknown},
		}},
		"configuration": map[string]any{"root_module": map[string]any{"resources": []any{map[string]any{
			"address": typ + ".x", "mode": "managed", "type": typ, "name": "x", "expressions": expressions,
		}}}},
	}
	body, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(p, body, 0o600); err != nil {
		t.Fatal(err)
	}
	scan, err := ScanTerraformPlan(p)
	if err != nil {
		t.Fatal(err)
	}
	return LookupInstances(scan.Instances).Actions
}

// Every rule: a create that declares the setting gets the actions, one that
// doesn't, or that sets the value which makes no call, doesn't.
func TestCreateFollowUps(t *testing.T) {
	for typ, rules := range createFollowUps {
		always := map[string]bool{}
		for _, a := range merge(Mappings[typ].Create, Mappings[typ].Read) {
			always[a] = true
		}
		plain := createdWith(t, typ, map[string]any{"name": "x"}, nil, nil)
		for _, r := range rules {
			if r.on != ActionCreate {
				t.Errorf("%s: a follow-up of a create on %v", typ, r.on)
			}
			for _, a := range r.actions {
				if !always[a] && contains(plain, a) {
					t.Errorf("%s: %s without %v", typ, a, r.when)
				}
			}
			for _, name := range r.when {
				got := createdWith(t, typ, map[string]any{name: "some-value"}, nil, []string{name})
				for _, a := range r.actions {
					if !contains(got, a) {
						t.Errorf("%s with %s lacks %s", typ, name, a)
					}
				}
				if r.exceptLiteral == "" {
					continue
				}
				got = createdWith(t, typ, map[string]any{name: r.exceptLiteral}, nil, []string{name})
				for _, a := range r.actions {
					if !always[a] && contains(got, a) {
						t.Errorf("%s with %s = %s doesn't call %s", typ, name, r.exceptLiteral, a)
					}
				}
			}
		}
	}
}

// Settings as a real plan writes them, with the provider's own names.
func TestCreateFollowUpsInAPlan(t *testing.T) {
	block := []any{map[string]any{"enabled": true}}
	for _, tt := range []struct {
		typ    string
		after  map[string]any
		action string
		want   bool
	}{
		{"aws_lb", nil, "elasticloadbalancing:ModifyLoadBalancerAttributes", true},
		{"aws_lb_target_group", nil, "elasticloadbalancing:ModifyTargetGroupAttributes", true},
		{"aws_sns_topic", nil, "sns:SetTopicAttributes", true},
		{"aws_kinesis_stream", nil, "kinesis:IncreaseStreamRetentionPeriod", true},
		{"aws_cloudtrail", map[string]any{"enable_logging": true}, "cloudtrail:StartLogging", true},
		{"aws_cloudtrail", map[string]any{"enable_logging": true}, "cloudtrail:StopLogging", false},
		{"aws_cloudtrail", map[string]any{"enable_logging": false}, "cloudtrail:StopLogging", true},
		{"aws_cloudwatch_log_group", map[string]any{"retention_in_days": 30}, "logs:PutRetentionPolicy", true},
		{"aws_cloudwatch_log_group", map[string]any{"retention_in_days": 0}, "logs:PutRetentionPolicy", false},
		{"aws_kms_key", map[string]any{"enable_key_rotation": true}, "kms:EnableKeyRotation", true},
		{"aws_kms_key", map[string]any{"enable_key_rotation": false, "is_enabled": true}, "kms:EnableKeyRotation", false},
		{"aws_kms_key", map[string]any{"is_enabled": true}, "kms:DisableKey", false},
		{"aws_lambda_function", map[string]any{"reserved_concurrent_executions": -1}, "lambda:PutFunctionConcurrency", false},
		{"aws_lambda_function", map[string]any{"reserved_concurrent_executions": 5}, "lambda:PutFunctionConcurrency", true},
		{"aws_dynamodb_table", map[string]any{"ttl": block}, "dynamodb:UpdateTimeToLive", true},
		{"aws_dynamodb_table", map[string]any{"ttl": []any{map[string]any{"enabled": false}}}, "dynamodb:UpdateTimeToLive", false},
		{"aws_dynamodb_table", map[string]any{"point_in_time_recovery": block}, "dynamodb:UpdateContinuousBackups", true},
		{"aws_route_table", map[string]any{"route": []any{map[string]any{"cidr_block": "0.0.0.0/0"}}}, "ec2:CreateRoute", true},
		{"aws_autoscaling_group", map[string]any{"enabled_metrics": []any{"GroupMinSize"}}, "autoscaling:EnableMetricsCollection", true},
		{"aws_autoscaling_group", map[string]any{"enabled_metrics": nil}, "autoscaling:EnableMetricsCollection", false},
		{"aws_s3_bucket", map[string]any{"object_lock_enabled": false}, "s3:PutBucketObjectLockConfiguration", false},
	} {
		if got := contains(createdWith(t, tt.typ, tt.after, nil, nil), tt.action); got != tt.want {
			t.Errorf("%s %v: %s = %v, want %v", tt.typ, tt.after, tt.action, got, tt.want)
		}
	}
}

// A plan marks the settings the provider fills in as unknown on every new
// resource; only the ones the code sets need the call.
func TestProviderFilledSettingsBringNoFollowUp(t *testing.T) {
	for _, tt := range []struct{ typ, attr, action string }{
		{"aws_s3_bucket", "policy", "s3:PutBucketPolicy"},
		{"aws_s3_bucket", "versioning", "s3:PutBucketVersioning"},
		{"aws_iam_role", "inline_policy", "iam:PutRolePolicy"},
		{"aws_iam_role", "managed_policy_arns", "iam:AttachRolePolicy"},
		{"aws_eip", "instance", "ec2:AssociateAddress"},
	} {
		if got := createdWith(t, tt.typ, nil, []string{tt.attr}, nil); contains(got, tt.action) {
			t.Errorf("%s without %s got %s", tt.typ, tt.attr, tt.action)
		}
		if got := createdWith(t, tt.typ, nil, []string{tt.attr}, []string{tt.attr}); !contains(got, tt.action) {
			t.Errorf("%s with a computed %s lacks %s", tt.typ, tt.attr, tt.action)
		}
	}
}

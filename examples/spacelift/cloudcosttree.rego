# A Spacelift plan policy reading the report the after_plan hook in
# .spacelift/config.yml writes (cloudcosttree.custom.spacelift.json).
# Plan policies are on Spacelift's paid plans. Written from Spacelift's
# documentation; NOT tested on a live Spacelift account.
package spacelift

cct := input.third_party_metadata.custom.cloudcosttree

# Fails the run when the change adds more than $500/month.
deny contains msg if {
	cct.delta_monthly_usd > 500
	msg := sprintf("CloudCostTree: this change adds $%.2f/month, over the $500/month limit", [cct.delta_monthly_usd])
}

# Flags it for review above $100/month.
warn contains msg if {
	cct.delta_monthly_usd > 100
	cct.delta_monthly_usd <= 500
	msg := sprintf("CloudCostTree: this change adds $%.2f/month", [cct.delta_monthly_usd])
}

# Every blocking CloudCostTree violation (caps, Roots policies.yaml rules).
deny contains msg if {
	some v in cct.policy_violations
	v.action in {"error", "deny"}
	msg := sprintf("CloudCostTree %s: %s", [v.policy, v.detail])
}

sample := true

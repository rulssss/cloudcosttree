package tree

import (
	"fmt"
	"io"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

// severityIcon maps a Violation's severity to the icon shown in the console
// POLICY VIOLATIONS section — critical/high get a distinct icon so the most
// urgent findings are scannable at a glance.
func severityIcon(severity string) string {
	switch severity {
	case policy.SeverityCritical:
		return "❌"
	case policy.SeverityHigh:
		return "⚠️ "
	case policy.SeverityMedium:
		return "🔶"
	case policy.SeverityLow:
		return "ℹ️ "
	default:
		return "•"
	}
}

// RenderPolicyViolations prints the "POLICY VIOLATIONS" console section for
// a policy evaluation result. Prints nothing and returns false when
// violations is empty — mirroring RenderFinOpsRecommendations, a clean
// infrastructure gets no section at all, not an empty header. When it
// returns true, the following Render*Legend call should be given
// precededByBar=false (this section's own closing bar already separates it
// from Legend) unless another section already printed one — pass
// `!(finopsPrinted || printed)`.
func RenderPolicyViolations(w io.Writer, violations []policy.Violation) bool {
	if len(violations) == 0 {
		return false
	}

	line := strings.Repeat("─", sectionWidth)
	fmt.Fprintln(w, line)
	fmt.Fprintln(w, centerText(i18n.T("🚨 POLICY VIOLATIONS (%d)", len(violations)), sectionWidth))
	fmt.Fprintln(w, line)
	fmt.Fprintln(w)

	for i, v := range violations {
		fmt.Fprintf(w, "%s [%s] %s\n", severityIcon(v.Policy.Severity), strings.ToUpper(v.Policy.Severity), v.Policy.Name)

		label := v.ResourceName
		if v.ModulePath != "" {
			label = fmt.Sprintf("%s (%s)", label, v.ModulePath)
		}
		printWrappedBullet(w, i18n.T("   → Resource: "), "     ", label)
		printWrappedBullet(w, "   → ", "     ", i18n.Tr(v.Detail))

		if i < len(violations)-1 {
			fmt.Fprintln(w)
		}
	}

	fmt.Fprintln(w, line)
	return true
}

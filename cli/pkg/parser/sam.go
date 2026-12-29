package parser

import (
	"fmt"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// samNotice names the SAM resources of the last template read, which are
// left out of the estimate (see TakeSAMNotice).
var samNotice string

// TakeSAMNotice returns and clears it, "" when the template had none. Pop
// semantics, same reason as TakeCredentialFallbackNotice.
func TakeSAMNotice() string {
	n := samNotice
	samNotice = ""
	return n
}

func isSAM(r cfnResource) bool { return strings.HasPrefix(r.Type, "AWS::Serverless::") }

// setSAMNotice records the AWS::Serverless::* resources of a template. AWS
// turns each into several real ones (a function, its role, an API) when it
// deploys, so they aren't in the template to price.
func setSAMNotice(resources map[string]cfnResource) {
	samNotice = ""
	var names []string
	for id, r := range resources {
		if isSAM(r) {
			names = append(names, fmt.Sprintf("%s (%s)", id, strings.TrimPrefix(r.Type, "AWS::Serverless::")))
		}
	}
	if len(names) == 0 {
		return
	}
	sort.Strings(names)
	samNotice = i18n.N(samNoticeStart+"%s.", strings.Join(names, ", "))
}

const samNoticeStart = "this template's SAM resources (AWS::Serverless::*) are not priced, so their cost is missing: "

// IsSAMNotice tells it from the other notice a load can leave (see
// TakeStandInData), where a caller gets one string for both.
func IsSAMNotice(notice string) bool { return strings.HasPrefix(notice, samNoticeStart) }

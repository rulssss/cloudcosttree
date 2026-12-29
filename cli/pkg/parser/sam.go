package parser

import (
	"fmt"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// samNotice names the SAM resources of the last template read that are left
// out of the estimate (see TakeSAMNotice).
var samNotice string

// TakeSAMNotice returns and clears it, "" when the template had none. Pop
// semantics, same reason as TakeCredentialFallbackNotice.
func TakeSAMNotice() string {
	n := samNotice
	samNotice = ""
	return n
}

// loopNotice names the Fn::ForEach loops of the last template read that
// aren't in the estimate (see TakeLoopNotice).
var loopNotice string

// TakeLoopNotice returns and clears it, "" when every loop was read.
func TakeLoopNotice() string {
	n := loopNotice
	loopNotice = ""
	return n
}

const loopNoticeStart = "these loops of the template are not priced, so their cost is missing, because what they repeat over isn't known before the deploy: "

func setLoopNotice(names []string) {
	loopNotice = ""
	if len(names) > 0 {
		loopNotice = i18n.N(loopNoticeStart+"%s. If it is a parameter, give its value with --params.", strings.Join(names, ", "))
	}
}

// templateNotice is what the last template left out, without clearing it.
func templateNotice() string {
	return joinNotices(samNotice, loopNotice)
}

func joinNotices(notices ...string) string {
	var said []string
	for _, n := range notices {
		if n != "" {
			said = append(said, n)
		}
	}
	return i18n.Join(said, " ")
}

func isSAM(r cfnResource) bool { return strings.HasPrefix(r.Type, "AWS::Serverless::") }

// setSAMNotice records the AWS::Serverless::* resources that pkg/cfntemplate
// doesn't turn into the real ones AWS makes of them. A Connector isn't named:
// it only gives permissions, which cost nothing.
func setSAMNotice(resources map[string]cfnResource) {
	samNotice = ""
	var names []string
	for id, r := range resources {
		if isSAM(r) && r.Type != "AWS::Serverless::Connector" {
			names = append(names, fmt.Sprintf("%s (%s)", id, strings.TrimPrefix(r.Type, "AWS::Serverless::")))
		}
	}
	if len(names) == 0 {
		return
	}
	sort.Strings(names)
	samNotice = i18n.N(samNoticeStart+"%s.", strings.Join(names, ", "))
}

const samNoticeStart = "these SAM resources of the template (AWS::Serverless::*) are not priced, so their cost is missing: "

// SplitNotice tells apart the notices a load can leave (TakeStandInData's,
// TakeSAMNotice's and TakeLoopNotice's), where a caller gets one string.
func SplitNotice(notice string) (standIn, sam, loops string) {
	if i := strings.Index(notice, loopNoticeStart); i >= 0 {
		notice, loops = strings.TrimSpace(notice[:i]), notice[i:]
	}
	if strings.HasPrefix(notice, samNoticeStart) {
		return "", notice, loops
	}
	return notice, "", loops
}

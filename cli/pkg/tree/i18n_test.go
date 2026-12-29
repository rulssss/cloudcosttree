package tree

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
)

func i18nBreakdown() (model.Infrastructure, cost.Breakdown) {
	node := func(typ, name, module string, monthly float64, children ...cost.Breakdown) cost.Breakdown {
		return cost.Breakdown{
			Resource: model.Resource{Type: typ, Name: name, ModulePath: module, InstanceType: "m5.large"},
			Monthly:  monthly, Weekly: monthly / 4, Hourly: monthly / cost.HoursPerMonth, Merged: 1, Children: children,
		}
	}
	scheduled := node("rds", "nightly", "module.data", 40)
	scheduled.Resource.ScheduledHours, scheduled.Resource.HoursPerMonth = true, 196
	odd := node("ec2", "odd", "", 0)
	odd.Unavailable = true
	odd.UnavailableReason = i18n.N("unsupported ec2 instance type %q", "zz9.large") + ": " + cost.ErrUnpriced.Error()
	queue := node("sqs", "jobs", "", 0.4)
	queue.AssumedVolume, queue.AssumedVolumeReason = true, i18n.N("%s requests/month", "1M")
	children := []cost.Breakdown{
		node("vpc", "main", "module.net", 0, node("nat_gateway", "nat", "module.net", 32.85), node("subnet", "a", "module.net", 0)),
		node("ec2", "web", "", 150000, node("ebs", "disk", "", 8), node("subnet", "b", "", 0)),
		node("security_group", "sg", "", 0),
		scheduled, odd, queue,
	}
	return model.Infrastructure{Name: "shop", Provider: "aws"},
		cost.Breakdown{Monthly: 150081.25, HasMonthlyRange: true, MonthlyRangeLow: 1, MonthlyRangeHigh: 2, Children: children}
}

func renderAll(detailed bool) string {
	infra, breakdown := i18nBreakdown()
	var buf bytes.Buffer
	Render(&buf, infra, breakdown, detailed, false, false)
	recs := []finops.Recommendation{{Severity: "high"}, {Severity: "low", Category: finops.CategoryGovernance}}
	RenderCostScore(&buf, ComputeCostScore(breakdown, recs, nil))
	RenderLegend(&buf, detailed, false)
	return buf.String()
}

var (
	amountRE = regexp.MustCompile(`\$[\d.]+`)
	// Three English words in a row: a sentence nobody translated.
	englishRE = regexp.MustCompile(`\b(?:the|of|to|is|are|with|and|for|from|not|be|or|this|your|real|see)\b(?: [a-z]+){2}`)
)

func TestReportInEveryLanguage(t *testing.T) {
	english := map[bool]string{false: renderAll(false), true: renderAll(true)}
	for _, l := range i18n.Langs[1:] {
		t.Run(string(l), func(t *testing.T) {
			i18n.Set(l)
			defer i18n.Set(i18n.English)
			for _, detailed := range []bool{false, true} {
				out := renderAll(detailed)
				if got, want := amountRE.FindAllString(out, -1), amountRE.FindAllString(english[detailed], -1); strings.Join(got, " ") != strings.Join(want, " ") {
					t.Errorf("amounts changed:\n%v\n%v", got, want)
				}
				if m := englishRE.FindString(out); m != "" {
					t.Errorf("left in English: %q in\n%s", m, out)
				}
				for _, en := range []string{"/month", "(free)", "[Not available]", "others", "Total resources", "Hour ", "networking", "h/month", "findings", "Legend:"} {
					if strings.Contains(out, en) {
						t.Errorf("left in English: %q in\n%s", en, out)
					}
				}
				checkAligned(t, out)
			}
		})
	}
}

// checkAligned: every tree row's right column (an amount per month, free or
// not available) starts at the same terminal column.
func checkAligned(t *testing.T, out string) {
	t.Helper()
	perMonthMark := strings.TrimPrefix(perMonth("$"), "$")
	col := -1
	for _, line := range strings.Split(out, "\n") {
		if !strings.ContainsAny(line, "├└") {
			continue
		}
		i := strings.LastIndex(line, "  ")
		if i < 0 {
			continue
		}
		right := line[i+2:]
		if !strings.HasSuffix(right, perMonthMark) && right != i18n.T("(free)") && right != i18n.T("[Not available]") {
			continue
		}
		if at := textwidth.Of(line[:i+2]); col >= 0 && at != col {
			t.Errorf("column %d, others at %d: %q", at, col, line)
		} else {
			col = at
		}
	}
	if col < 0 {
		t.Error("no tree rows found")
	}
}

// TestDataStaysInEnglish: JSON is read by programs, so it's the same in
// every language.
func TestDataStaysInEnglish(t *testing.T) {
	export := func() string {
		infra, breakdown := i18nBreakdown()
		doc := BuildTreeDocument(infra, breakdown, true, "main.tf", finops.Selection{}, nil, nil, false, false)
		doc.GeneratedAt = time.Time{}
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		// The FinOps table of the Markdown and HTML exports, with one row that
		// stands for three resources.
		one := finops.Recommendation{Resource: "web", Message: "m", EstimatedSavings: 10}
		one.Parts = []finops.Recommendation{one, one, one}
		_, table, _, _, ok := buildFinOpsSection(model.Infrastructure{}, finops.Selection{Total: 10, Entries: []finops.Recommendation{one}})
		if !ok || !strings.Contains(fmt.Sprint(table), "(") {
			t.Fatalf("no counted row: %v", table)
		}
		return string(data) + fmt.Sprint(table)
	}
	want := export()
	i18n.Set(i18n.Japanese)
	defer i18n.Set(i18n.English)
	if got := export(); got != want {
		t.Errorf("the export changed with the language:\n%s\n%s", got, want)
	}
}

// TestCostBlockKeepsColumnsApart: amounts of $1,000 or more used to run into
// the next column ("$1234.56$5349.76").
func TestCostBlockKeepsColumnsApart(t *testing.T) {
	var buf bytes.Buffer
	printCostBlockCompact(&buf, "", 205.48, 34520.55, 150000)
	want := "Hour    Week      Month      \n$205.48 $34520.55 $150000.00 \n"
	if buf.String() != want {
		t.Errorf("got\n%q\nwant\n%q", buf.String(), want)
	}
}

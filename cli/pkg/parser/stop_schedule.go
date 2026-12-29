package parser

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/iam"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Start/stop schedules of a Terraform plan or state or a Pulumi stack, read as
// the hours a month the resource they stop runs (model.Resource.HoursPerMonth):
//
//   - aws_scheduler_schedule calling RDS or EC2 directly (start/stopDBInstance,
//     start/stopDBCluster, start/stopInstances);
//   - aws_appautoscaling_scheduled_action taking an ECS service to 0 and back;
//   - aws_autoscaling_schedule doing the same with an Auto Scaling group.
//
// Only weekly schedules that say exactly when: one that can't be read in full
// (a rate, a day of the month, a step, two time zones, a stop with no start)
// leaves the resource as always on, never at a guess.

const minutesPerWeek = 7 * 24 * 60

// weeklyCron returns the minutes of the week (0 = Sunday 00:00) an expression
// fires at: "cron(0 9 ? * MON-FRI *)" (EventBridge and Application Auto
// Scaling, Sunday is 1) or, with unix set, "0 9 * * 1-5" (EC2 Auto Scaling,
// Sunday is 0 or 7).
func weeklyCron(expr string, unix bool) ([]int, bool) {
	expr = strings.TrimSpace(expr)
	if !unix {
		inner, ok := strings.CutPrefix(expr, "cron(")
		if !ok || !strings.HasSuffix(inner, ")") {
			return nil, false
		}
		expr = strings.TrimSuffix(inner, ")")
	}
	f := strings.Fields(expr)
	if unix && len(f) != 5 || !unix && len(f) != 6 {
		return nil, false
	}
	if f[2] != "*" && f[2] != "?" || f[3] != "*" || !unix && f[5] != "*" {
		return nil, false
	}
	minutes, ok1 := cronField(f[0], 0, 59, nil)
	hours, ok2 := cronField(f[1], 0, 23, nil)
	days, ok3 := weekDays(f[4], unix)
	if !ok1 || !ok2 || !ok3 {
		return nil, false
	}
	var out []int
	for _, d := range days {
		for _, h := range hours {
			for _, m := range minutes {
				out = append(out, (d*24+h)*60+m)
			}
		}
	}
	return out, true
}

var cronDayNames = map[string]int{"SUN": 0, "MON": 1, "TUE": 2, "WED": 3, "THU": 4, "FRI": 5, "SAT": 6}

// weekDays returns the days of a day-of-week field, 0 = Sunday.
func weekDays(field string, unix bool) ([]int, bool) {
	if field == "*" || field == "?" {
		return []int{0, 1, 2, 3, 4, 5, 6}, true
	}
	first, last := 1, 7
	names := map[string]int{}
	for name, d := range cronDayNames {
		names[name] = d + first
	}
	if unix {
		first, last = 0, 7
		names = cronDayNames
	}
	days, ok := cronField(field, first, last, names)
	if !ok {
		return nil, false
	}
	seen := map[int]bool{}
	var out []int
	for _, d := range days {
		if unix {
			d %= 7
		} else {
			d--
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out, true
}

// cronField reads a list of values and ranges ("1,3-5"). "*" is left out on
// purpose: a start or stop every hour or minute is no schedule.
func cronField(field string, lowest, highest int, names map[string]int) ([]int, bool) {
	value := func(s string) (int, bool) {
		if n, ok := names[strings.ToUpper(s)]; ok {
			return n, true
		}
		n, err := strconv.Atoi(s)
		return n, err == nil && n >= lowest && n <= highest
	}
	var out []int
	for _, part := range strings.Split(field, ",") {
		from, to, isRange := strings.Cut(part, "-")
		a, ok := value(from)
		if !ok {
			return nil, false
		}
		b := a
		if isRange {
			if b, ok = value(to); !ok || b < a {
				return nil, false
			}
		}
		for n := a; n <= b; n++ {
			out = append(out, n)
		}
	}
	return out, true
}

// stopSchedule collects what starts and stops one resource.
type stopSchedule struct {
	starts, stops []int
	zone          string
	any, invalid  bool
}

func (s *stopSchedule) add(expr, zone string, unix, start bool) {
	minutes, ok := weeklyCron(expr, unix)
	zone = strings.TrimSpace(zone)
	if zone == "" || strings.EqualFold(zone, "Etc/UTC") {
		zone = "UTC"
	}
	if !ok || s.any && s.zone != zone {
		s.invalid = true
	}
	s.any, s.zone = true, zone
	if start {
		s.starts = append(s.starts, minutes...)
	} else {
		s.stops = append(s.stops, minutes...)
	}
}

// hoursPerMonth is how long the resource runs, on a month of
// cost.HoursPerMonth hours.
func (s *stopSchedule) hoursPerMonth() (float64, bool) {
	if s.invalid || len(s.starts) == 0 || len(s.stops) == 0 {
		return 0, false
	}
	type event struct {
		at    int
		start bool
	}
	var events []event
	starting := map[int]bool{}
	for _, m := range s.starts {
		starting[m] = true
		events = append(events, event{m, true})
	}
	for _, m := range s.stops {
		if starting[m] {
			return 0, false // both at once
		}
		events = append(events, event{m, false})
	}
	sort.Slice(events, func(i, j int) bool { return events[i].at < events[j].at })
	running := 0
	for i, e := range events {
		next := events[(i+1)%len(events)].at
		if i == len(events)-1 {
			next += minutesPerWeek
		}
		if e.start {
			running += next - e.at
		}
	}
	return float64(running) / minutesPerWeek * cost.HoursPerMonth, true
}

// planScheduledHours is scheduledHours for a plan.
func planScheduledHours(show terraformShow) map[string]float64 {
	if show.PlannedValues.RootModule == nil {
		return nil
	}
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	return scheduledHours(flattenTerraformResources(show.PlannedValues.RootModule), configIndex)
}

// scheduledHours returns resource address -> hours a month, for the resources
// that schedules among flat stop. A schedule names its target by identifier,
// or, while a plan doesn't know it, by a reference in configIndex.
func scheduledHours(flat []terraformResource, configIndex map[string]terraformConfigResource) map[string]float64 {
	byType := map[string]plannedRefIndex{}
	planned := map[string]terraformResource{}
	for _, r := range flat {
		if r.Mode == "data" {
			continue
		}
		if byType[r.Type] == nil {
			byType[r.Type] = plannedRefIndex{}
		}
		byType[r.Type].add(r.Address)
		planned[r.Address] = r
	}

	schedules := map[string]*stopSchedule{}
	of := func(address string) *stopSchedule {
		if schedules[address] == nil {
			schedules[address] = &stopSchedule{}
		}
		return schedules[address]
	}
	// named returns the instances of typ an expression references, or nil when
	// one of its references could be more than one.
	named := func(from string, expr terraformExpression, typ string) []string {
		found := map[string]bool{}
		for _, ref := range expr.References {
			ref, ok := referencedResourceAddress(terraformExpression{References: []string{ref}}, typ)
			if !ok {
				continue
			}
			// Terraform lists a.b["k"].id, a.b["k"] and a.b: the last says
			// nothing the first ones don't.
			if ref == stripAllIndexes(ref) && indexedReference(expr.References, ref) {
				continue
			}
			address, ok := byType[typ].resolve(from, ref)
			if !ok {
				return nil
			}
			found[address] = true
		}
		var out []string
		for address := range found {
			out = append(out, address)
		}
		return out
	}
	// withValue returns the one planned typ whose attr is value.
	withValue := func(typ, attr, value string) []string {
		var out []string
		for address, r := range planned {
			if r.Type == typ && value != "" && getString(r.Values, attr) == value {
				out = append(out, address)
			}
		}
		if len(out) != 1 {
			return nil
		}
		return out
	}

	for _, r := range flat {
		cr := configIndex[stripAllIndexes(r.Address)]
		switch r.Type {
		case "aws_scheduler_schedule":
			if strings.EqualFold(getString(r.Values, "state"), "DISABLED") {
				continue
			}
			target := getNestedBlock(r.Values, "target")
			_, call, ok := strings.Cut(getString(target, "arn"), ":aws-sdk:")
			action, known := schedulerActions[strings.ToLower(call)]
			if !ok || !known {
				continue
			}
			input := terraformExpression{}
			if blocks := cr.Expressions["target"].NestedBlocks; len(blocks) == 1 {
				input = blocks[0]["input"]
			}
			var targets []string
			if ids := schedulerInputIDs(getString(target, "input"), action.key); len(ids) > 0 {
				for _, id := range ids {
					found := withValue(action.resourceType, action.attr, id)
					if len(found) == 0 {
						found = withValue(action.resourceType, "id", id)
					}
					targets = append(targets, found...)
				}
			} else {
				targets = named(r.Address, input, action.resourceType)
			}
			for _, address := range targets {
				of(address).add(getString(r.Values, "schedule_expression"), getString(r.Values, "schedule_expression_timezone"), false, action.start)
			}

		case "aws_appautoscaling_scheduled_action":
			if !strings.EqualFold(getString(r.Values, "service_namespace"), "ecs") {
				continue
			}
			start, ok := scaleAction(getNestedBlock(r.Values, "scalable_target_action"), "min_capacity", "max_capacity")
			if !ok {
				continue
			}
			var targets []string
			if parts := strings.Split(getString(r.Values, "resource_id"), "/"); len(parts) == 3 && parts[0] == "service" {
				targets = withValue("aws_ecs_service", "name", parts[2])
			}
			if len(targets) == 0 {
				targets = named(r.Address, cr.Expressions["resource_id"], "aws_ecs_service")
			}
			if len(targets) == 0 {
				// Usually through the scalable target.
				for _, t := range named(r.Address, cr.Expressions["resource_id"], "aws_appautoscaling_target") {
					targets = append(targets, named(t, configIndex[stripAllIndexes(t)].Expressions["resource_id"], "aws_ecs_service")...)
				}
			}
			for _, address := range targets {
				of(address).add(getString(r.Values, "schedule"), getString(r.Values, "timezone"), false, start)
			}

		case "aws_autoscaling_schedule":
			start, ok := scaleAction(r.Values, "min_size", "max_size")
			// Or by its size alone, with the limits left open (-1: unchanged).
			if desired, has := plannedNumber(r.Values["desired_capacity"]); !ok && has && desired >= 0 {
				start, ok = desired > 0, true
			}
			if !ok {
				continue
			}
			targets := withValue("aws_autoscaling_group", "name", getString(r.Values, "autoscaling_group_name"))
			if len(targets) == 0 {
				targets = named(r.Address, cr.Expressions["autoscaling_group_name"], "aws_autoscaling_group")
			}
			for _, address := range targets {
				of(address).add(getString(r.Values, "recurrence"), getString(r.Values, "time_zone"), true, start)
			}
		}
	}

	out := map[string]float64{}
	for address, s := range schedules {
		if hours, ok := s.hoursPerMonth(); ok {
			out[address] = hours
		}
	}
	// A stopped Aurora cluster stops its instances.
	for _, r := range flat {
		if r.Type != "aws_rds_cluster_instance" {
			continue
		}
		clusters := withValue("aws_rds_cluster", "cluster_identifier", getString(r.Values, "cluster_identifier"))
		if len(clusters) == 0 {
			clusters = named(r.Address, configIndex[stripAllIndexes(r.Address)].Expressions["cluster_identifier"], "aws_rds_cluster")
		}
		if len(clusters) == 1 {
			if hours, ok := out[clusters[0]]; ok {
				out[r.Address] = hours
			}
		}
	}
	return out
}

// indexedReference reports whether refs also names an instance of block.
func indexedReference(refs []string, block string) bool {
	for _, ref := range refs {
		if strings.HasPrefix(ref, block+"[") {
			return true
		}
	}
	return false
}

// schedulerActions are the AWS SDK calls EventBridge Scheduler makes to start
// or stop a resource, with the input field that names it.
var schedulerActions = map[string]struct {
	resourceType, attr, key string
	start                   bool
}{
	"rds:startdbinstance": {"aws_db_instance", "identifier", "DbInstanceIdentifier", true},
	"rds:stopdbinstance":  {"aws_db_instance", "identifier", "DbInstanceIdentifier", false},
	"rds:startdbcluster":  {"aws_rds_cluster", "cluster_identifier", "DbClusterIdentifier", true},
	"rds:stopdbcluster":   {"aws_rds_cluster", "cluster_identifier", "DbClusterIdentifier", false},
	"ec2:startinstances":  {"aws_instance", "id", "InstanceIds", true},
	"ec2:stopinstances":   {"aws_instance", "id", "InstanceIds", false},
}

func schedulerInputIDs(input, key string) []string {
	var fields map[string]interface{}
	if json.Unmarshal([]byte(input), &fields) != nil {
		return nil
	}
	for k, v := range fields {
		if !strings.EqualFold(k, key) {
			continue
		}
		switch v := v.(type) {
		case string:
			return []string{v}
		case []interface{}:
			var out []string
			for _, item := range v {
				if s, ok := item.(string); ok {
					out = append(out, s)
				}
			}
			return out
		}
	}
	return nil
}

// scaleAction tells a scheduled scaling to zero (start false) from one that
// brings the group back (start true). One that may leave it at zero, or that
// doesn't say, is neither.
func scaleAction(values map[string]interface{}, minAttr, maxAttr string) (start, ok bool) {
	least, hasLeast := plannedNumber(values[minAttr])
	most, hasMost := plannedNumber(values[maxAttr])
	switch {
	case hasMost && most == 0:
		return false, true
	case hasLeast && least > 0:
		return true, true
	}
	return false, false
}

// plannedNumber reads a number the provider may keep as text.
func plannedNumber(raw interface{}) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(v, 64)
		return f, err == nil
	}
	return 0, false
}

// applyScheduledHours sets the hours on the resources scheduledHours found. An
// Auto Scaling group's volumes go away with its instances.
func applyScheduledHours(resources []model.Resource, hours map[string]float64) {
	for i := range resources {
		r := &resources[i]
		if h, ok := hours[r.Address]; ok && r.HoursPerMonth == 0 {
			r.HoursPerMonth, r.ScheduledHours = h, true
			if r.AutoScaled || r.AutoScalingMax > 0 {
				for j := range r.Children {
					if r.Children[j].Type == "ebs" {
						r.Children[j].HoursPerMonth = h
					}
				}
			}
		}
		applyScheduledHours(r.Children, hours)
	}
}

// pulumiAsTerraform gives scheduledHours a stack's resources in the Terraform
// shape: Pulumi's AWS provider is generated from Terraform's, with camelCase
// names. Addresses are URNs.
func pulumiAsTerraform(all []pulumiResource) []terraformResource {
	var out []terraformResource
	for _, res := range all {
		tfType, ok := iam.TerraformTypeForPulumi(res.Type)
		if !ok || !res.Custom {
			continue
		}
		values := map[string]interface{}{}
		for _, source := range []map[string]interface{}{res.Inputs, res.Outputs} {
			for key, value := range source {
				values[snakeCase(key)] = snakeBlocks(value)
			}
		}
		out = append(out, terraformResource{Address: res.URN, Type: tfType, Values: values})
	}
	return out
}

func snakeBlocks(value interface{}) interface{} {
	object, ok := value.(map[string]interface{})
	if !ok {
		return value
	}
	block := map[string]interface{}{}
	for key, v := range object {
		block[snakeCase(key)] = v
	}
	return block
}

func snakeCase(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= 'A' && c <= 'Z' {
			b.WriteByte('_')
			c += 'a' - 'A'
		}
		b.WriteRune(c)
	}
	return b.String()
}

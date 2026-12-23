package parser

import (
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// ECS service <-> task definition through the plan's reference graph.
//
// A fresh Terraform plan's task_definition = aws_ecs_task_definition.app.arn
// (the standard way to wire an ECS service to its task definition) leaves
// the ARN "known after apply", so matching by resolved value
// (resolveTaskDefinitionFargateSize, used for CloudFormation, Pulumi, state
// files and re-plans) never fires. Without this the service fell back to
// the 0.25 vCPU / 0.5 GB minimum and its task definition was priced on its
// own line too, so the real size was lost or the compute counted twice.
//
// One pass reads every service's task_definition expression into an
// ecsServicePlan, and both decisions come from it, so they can't disagree:
//   - the service's size (resolved only when the expression names exactly
//     one task definition, never guessed), and
//   - which task definitions are priced through a service (free on their
//     own line): every one the expression can run.

// ecsServicePlan is what one aws_ecs_service config block can run.
type ecsServicePlan struct {
	// rel: the task definition the size comes from, relative to the
	// service's module ("aws_ecs_task_definition.api",
	// "aws_ecs_task_definition.api[1]", "data.aws_ecs_task_definition.x");
	// "" when the expression can pick more than one.
	rel string
	// abs: instead of rel, a task definition in another module, reached
	// through var./module. references (ecs_module_refs.go): its full config
	// address, with the literal resource index when the reference had one.
	abs string
	// fallback: when rel is a data source, the managed task definitions
	// (config addresses) it reads. On a first plan a data source that
	// depends on a task definition not created yet isn't read, so its size
	// comes from these instead.
	fallback map[string]bool
	// candidates: every managed task definition (config address, with the
	// literal resource index when the reference had one) the service can
	// run -> true when it is in the service's own module (then only the
	// same module instance counts), false when reached through a data
	// source's family (any planned instance of the service counts).
	candidates map[string]bool
	// eachValue: task_definition is each.value[.attr] of a for_each, so
	// each instance runs the task definition its own map entry names.
	eachValue bool
	// byKey (from the .tf source, see ecs_foreach_hcl.go) maps an instance
	// key to that task definition, relative to the module instance.
	byKey func(key string) (string, bool)
	// newOnly: without byKey, the task definitions (config addresses) the
	// for_each can name, when it references nothing else. An instance whose
	// task_definition is still unknown runs one whose ARN is unknown too
	// (one being created or replaced): a known one would make it known.
	newOnly map[string]bool
}

// ecsTaskDefPlans holds the plans and every size the plan can give.
type ecsTaskDefPlans struct {
	services map[string]ecsServicePlan
	// sizes: every planned managed task definition instance, and every data
	// source read during the plan (prior_state), by full address -> its
	// Fargate size (nil when it has none: not FARGATE-only, or cpu/memory
	// not exposed).
	sizes map[string]*taskDefinitionFargateSize
	// unknownARN: planned managed task definition instances whose arn isn't
	// known yet; unknownTaskDef: planned service instances whose
	// task_definition isn't known yet.
	unknownARN, unknownTaskDef map[string]bool
	// onFargate: planned service instances that declare Fargate themselves
	// (ecsServiceRunsOnFargate), for mixed-compatibility task definitions.
	onFargate map[string]bool
}

// buildECSTaskDefPlans reads the plan. Data sources (data
// "aws_ecs_task_definition", a task definition created elsewhere) come from
// prior_state: with AWS credentials Terraform reads them during the plan,
// and recent AWS providers expose cpu/memory/requires_compatibilities/
// runtime_platform there with the resource's own shapes.
func buildECSTaskDefPlans(show terraformShow) ecsTaskDefPlans {
	out := ecsTaskDefPlans{services: map[string]ecsServicePlan{}, sizes: map[string]*taskDefinitionFargateSize{}, unknownARN: map[string]bool{}, unknownTaskDef: map[string]bool{}, onFargate: map[string]bool{}}
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	if len(configIndex) == 0 {
		return out
	}
	families := map[string]map[string]bool{}
	addSizes := func(mod *terraformModule, wantData bool) {
		if mod == nil {
			return
		}
		for _, r := range flattenTerraformResources(mod) {
			if r.Type == "aws_ecs_service" && !wantData {
				if getString(r.Values, "task_definition") == "" {
					out.unknownTaskDef[r.Address] = true
				}
				if ecsServiceRunsOnFargate(getString(r.Values, "launch_type"),
					ecsCapacityProviders(getBlockList(r.Values, "capacity_provider_strategy"), "capacity_provider")) {
					out.onFargate[r.Address] = true
				}
			}
			if r.Type != "aws_ecs_task_definition" || (r.Mode == "data") != wantData {
				continue
			}
			if !wantData && getString(r.Values, "arn") == "" {
				out.unknownARN[r.Address] = true
			}
			if size, ok := fargateSizeFromTaskDefinition(r.Values); ok {
				out.sizes[r.Address] = &size
			} else {
				out.sizes[r.Address] = nil
			}
			if family := getString(r.Values, "family"); !wantData && family != "" {
				if families[family] == nil {
					families[family] = map[string]bool{}
				}
				families[family][stripAllIndexes(r.Address)] = true
			}
		}
	}
	addSizes(show.PlannedValues.RootModule, false)
	addSizes(show.PriorState.Values.RootModule, true)

	mappings := ecsForEachMappings(show)
	modules := buildConfigModuleIndex(show.Configuration.RootModule)
	for _, cr := range configIndex {
		if cr.Type == "aws_ecs_service" {
			plan := readECSServicePlan(cr, configIndex, families, modules)
			if m, ok := mappings[cr.Address]; ok && plan.eachValue {
				plan.byKey = m.resolver()
				prefix := ecsServiceModulePrefix(cr.Address)
				for _, rel := range m.rels() {
					plan.candidates[prefix+rel] = true
				}
			}
			out.services[cr.Address] = plan
		}
	}
	return out
}

// readECSServicePlan reads one service's task_definition expression.
//
// The size resolves only when the expression names exactly one task
// definition, at most one literal instance of it, and nothing else: a
// conditional (var.big ? a.arn : b.arn, api[0] vs api[1]) or a fallback to
// a variable (coalesce(var.td, api.arn)) picks from a value we don't see,
// so the service keeps the disclosed smallest size rather than taking the
// first. task_definition = each.value goes to readECSForEachPlan instead.
// count.index / each.key are allowed (they come from
// the service itself), but are not matched instance by instance: the plan
// can't tell api[count.index] from api[count.index + 1], so sizeFor then
// resolves only when every instance has the same size; next to a literal
// index they leave it unresolved.
//
// One mix resolves: a managed task definition plus a data source that reads
// that same one, the pattern Terraform's docs show
// ("${aws_ecs_task_definition.api.family}:${max(aws_ecs_task_definition.api.revision,
// data.aws_ecs_task_definition.api.revision)}"); the size is the managed one's.
func readECSServicePlan(cr terraformConfigResource, configIndex map[string]terraformConfigResource, families map[string]map[string]bool, modules map[string]configModuleEntry) ecsServicePlan {
	modulePrefix := ecsServiceModulePrefix(cr.Address)
	plan := ecsServicePlan{candidates: map[string]bool{}}
	managed, data := map[string]bool{}, map[string]bool{}
	// foreign: managed task definitions in another module, reached through
	// var./module. references (full config addresses).
	foreign := map[string]bool{}
	ownIndex, other := false, false
	refs := cr.Expressions["task_definition"].References
	if onlyEachValue(refs) && cr.ForEachExpression != nil {
		return readECSForEachPlan(cr, modulePrefix)
	}
	expanded := expandModuleRefs(refs, modulePrefix, modules)
	if expanded.dynamic {
		other = true
	}
	for _, r := range expanded.refs {
		if r == "count.index" || r == "each.key" {
			ownIndex = true
			continue
		}
		if tdPrefix := ecsModulePrefixBefore(r, "aws_ecs_task_definition"); tdPrefix != modulePrefix && (tdPrefix == "" || strings.HasPrefix(tdPrefix, "module.")) {
			if rel, isData, ok := ecsTaskDefRefRel(r, tdPrefix); ok && !isData && strings.HasPrefix(r, tdPrefix) {
				foreign[tdPrefix+rel] = true
				continue
			}
		}
		rel, isData, ok := ecsTaskDefRefRel(r, modulePrefix)
		switch {
		case !ok:
			other = true
		case isData:
			data[rel] = true
		default:
			managed[rel] = true
		}
	}

	// What the data sources read.
	dataReads := map[string]map[string]bool{}
	for d := range data {
		reads := ecsTaskDefinitionsReadBy(configIndex[modulePrefix+stripIndexSuffix(d)], families)
		dataReads[d] = reads
		for addr := range reads {
			if _, ok := plan.candidates[addr]; !ok {
				plan.candidates[addr] = strings.HasPrefix(addr, modulePrefix) && ecsModulePrefixBefore(addr, "aws_ecs_task_definition") == modulePrefix
			}
		}
	}

	// Task definitions in other modules: priced through this service
	// whichever instance of it is planned; the size only when they are
	// all there is and name exactly one.
	if len(foreign) > 0 {
		for addr := range foreign {
			if addr == stripIndexSuffix(addr) && !other && !ownIndex && len(data) == 0 {
				indexed := false
				for o := range foreign {
					if o != addr && stripIndexSuffix(o) == addr {
						indexed = true
					}
				}
				if indexed {
					continue
				}
			}
			plan.candidates[addr] = false
		}
		for rel := range managed {
			plan.candidates[modulePrefix+rel] = true
		}
		if target, ok := ecsSingleTarget(foreign); ok && !other && !ownIndex && len(managed) == 0 && len(data) == 0 {
			plan.abs = target
		}
		return plan
	}

	// Candidates from managed references. Terraform lists a literal index
	// both ways (api[1] and api): with nothing else in the expression the
	// indexed form alone is kept, so api[0] stays priced if nothing runs
	// it; next to anything else every instance may run, so all are kept.
	dynamic := ownIndex || other || len(data) > 0
	for rel := range managed {
		if rel == stripIndexSuffix(rel) && !dynamic {
			indexed := false
			for o := range managed {
				if o != rel && stripIndexSuffix(o) == rel {
					indexed = true
				}
			}
			if indexed {
				continue
			}
		}
		plan.candidates[modulePrefix+rel] = true
	}

	// The size.
	if other {
		return plan
	}
	target, ok := ecsSingleTarget(managed)
	switch {
	case !ok:
		return plan
	case target != "" && len(data) > 0:
		// Every data source must read exactly the managed target.
		for _, reads := range dataReads {
			if len(reads) != 1 || !reads[modulePrefix+target] {
				return plan
			}
		}
	case target == "":
		if target, ok = ecsSingleTarget(data); !ok || target == "" {
			return plan
		}
		plan.fallback = dataReads[target]
	}
	if target != stripIndexSuffix(target) && ownIndex {
		return plan
	}
	plan.rel = target
	return plan
}

// readECSForEachPlan is readECSServicePlan for task_definition =
// each.value[.attr]. Every managed task definition the for_each references
// is a candidate (priced through the service, like a direct reference);
// when it references nothing else, newOnly lets sizeFor resolve an
// instance whose value is unknown (see ecsServicePlan.newOnly).
func readECSForEachPlan(cr terraformConfigResource, modulePrefix string) ecsServicePlan {
	plan := ecsServicePlan{candidates: map[string]bool{}, eachValue: true}
	managed := map[string]bool{}
	pure := true
	for _, r := range cr.ForEachExpression.References {
		rel, isData, ok := ecsTaskDefRefRel(r, modulePrefix)
		if !ok || isData {
			pure = false
			continue
		}
		managed[rel] = true
	}
	for rel := range managed {
		if rel == stripIndexSuffix(rel) {
			indexed := false
			for o := range managed {
				if o != rel && stripIndexSuffix(o) == rel {
					indexed = true
				}
			}
			if indexed {
				continue
			}
		}
		plan.candidates[modulePrefix+rel] = true
	}
	if pure && len(plan.candidates) > 0 {
		plan.newOnly = map[string]bool{}
		for addr := range plan.candidates {
			plan.newOnly[addr] = true
		}
	}
	return plan
}

// onlyEachValue: every reference is each.value or an attribute of it.
func onlyEachValue(refs []string) bool {
	for _, r := range refs {
		if r != "each.value" && !strings.HasPrefix(r, "each.value.") {
			return false
		}
	}
	return len(refs) > 0
}

// ecsInstanceKey is a resource address's own for_each key
// (aws_ecs_service.svc["a"] -> "a"); "" when it has none.
func ecsInstanceKey(address string) (string, bool) {
	parts := splitAddressOutsideBrackets(address)
	last := parts[len(parts)-1]
	open := strings.Index(last, "[")
	if open < 0 || !strings.HasSuffix(last, "]") {
		return "", false
	}
	key, err := strconv.Unquote(last[open+1 : len(last)-1])
	if err != nil {
		return "", false
	}
	return key, true
}

// ecsSingleTarget picks the one task definition a set of relative
// references names: "" with ok when the set is empty, !ok when it names two
// different ones or two different literal instances of one.
func ecsSingleTarget(refs map[string]bool) (string, bool) {
	base, indexed := "", ""
	for rel := range refs {
		b := stripIndexSuffix(rel)
		if base != "" && b != base {
			return "", false
		}
		base = b
		if rel != b {
			if indexed != "" && indexed != rel {
				return "", false
			}
			indexed = rel
		}
	}
	if indexed != "" {
		return indexed, true
	}
	return base, true
}

// ecsTaskDefinitionsReadBy returns the managed task definitions (config
// addresses, with a literal index when the reference had one) a data
// "aws_ecs_task_definition" block reads: the ones its task_definition
// argument references, or every one whose family it names literally ("api"
// or "api:7"; blue/green task definitions can share a family).
func ecsTaskDefinitionsReadBy(ds terraformConfigResource, families map[string]map[string]bool) map[string]bool {
	out := map[string]bool{}
	expr := ds.Expressions["task_definition"]
	dsPrefix := ecsModulePrefixBefore(ds.Address, "data")
	named := map[string]bool{}
	for _, r := range expr.References {
		if rel, isData, ok := ecsTaskDefRefRel(r, dsPrefix); ok && !isData {
			named[dsPrefix+rel] = true
		}
	}
	for addr := range named {
		if addr == stripIndexSuffix(addr) {
			indexed := false
			for o := range named {
				if o != addr && stripIndexSuffix(o) == addr {
					indexed = true
				}
			}
			if indexed {
				continue
			}
		}
		out[addr] = true
	}
	if lit, ok := terraformExpressionConstantString(expr); ok {
		family, _, _ := strings.Cut(lit, ":")
		for addr := range families[family] {
			out[addr] = true
		}
	}
	return out
}

// sizeFor resolves one planned service instance. A target with a literal
// index ([0], ["a"]) names one task definition instance exactly. Otherwise
// every instance in the service's module instance must share one size; if
// they differ, which one runs is a runtime value, so nothing is resolved.
// A data source that wasn't read takes its managed task definition's size.
func (p ecsTaskDefPlans) sizeFor(serviceAddress string) (taskDefinitionFargateSize, bool) {
	plan, ok := p.services[stripAllIndexes(serviceAddress)]
	if ok && plan.eachValue {
		return p.forEachSizeFor(serviceAddress, plan)
	}
	if ok && plan.abs != "" {
		// Every planned instance of it (its module may have several)
		// must share one size.
		size, found, uniform := p.uniformSize(func(addr string) bool {
			if plan.abs != stripIndexSuffix(plan.abs) {
				return ecsConfigFormWithResourceIndex(addr) == plan.abs
			}
			return stripAllIndexes(addr) == plan.abs
		})
		return size, found && uniform
	}
	if !ok || plan.rel == "" {
		return taskDefinitionFargateSize{}, false
	}
	prefix := ecsServiceModulePrefix(serviceAddress)
	target := prefix + plan.rel
	if plan.rel != stripIndexSuffix(plan.rel) {
		if size := p.sizes[target]; size != nil {
			return *size, true
		}
		if _, read := p.sizes[target]; read || len(plan.fallback) == 0 {
			return taskDefinitionFargateSize{}, false
		}
	} else if size, found, uniform := p.uniformSize(func(addr string) bool {
		return addr == target || strings.HasPrefix(addr, target+"[")
	}); found {
		return size, uniform
	}
	if len(plan.fallback) == 0 {
		return taskDefinitionFargateSize{}, false
	}
	size, found, uniform := p.uniformSize(func(addr string) bool {
		if !(plan.fallback[addr] || plan.fallback[ecsConfigFormWithResourceIndex(addr)] || plan.fallback[stripAllIndexes(addr)]) {
			return false
		}
		// A task definition in the service's own module is the one in the
		// service's own module instance.
		tdPrefix := ecsModulePrefixBefore(addr, "aws_ecs_task_definition")
		return stripAllIndexes(tdPrefix) != stripAllIndexes(prefix) || tdPrefix == prefix
	})
	return size, found && uniform
}

// forEachSizeFor resolves one instance of a task_definition = each.value
// service: from its own map entry when the source says which one, else
// from the task definitions being created when its value is unknown and
// they all share one size.
func (p ecsTaskDefPlans) forEachSizeFor(serviceAddress string, plan ecsServicePlan) (taskDefinitionFargateSize, bool) {
	prefix := ecsServiceModulePrefix(serviceAddress)
	if plan.byKey != nil {
		key, ok := ecsInstanceKey(serviceAddress)
		if !ok {
			return taskDefinitionFargateSize{}, false
		}
		rel, ok := plan.byKey(key)
		if !ok {
			return taskDefinitionFargateSize{}, false
		}
		if size := p.sizes[prefix+rel]; size != nil {
			return *size, true
		}
		return taskDefinitionFargateSize{}, false
	}
	if len(plan.newOnly) == 0 || !p.unknownTaskDef[serviceAddress] {
		return taskDefinitionFargateSize{}, false
	}
	size, found, uniform := p.uniformSize(func(addr string) bool {
		if !p.unknownARN[addr] || !(plan.newOnly[ecsConfigFormWithResourceIndex(addr)] || plan.newOnly[stripAllIndexes(addr)]) {
			return false
		}
		tdPrefix := ecsModulePrefixBefore(addr, "aws_ecs_task_definition")
		return stripAllIndexes(tdPrefix) != stripAllIndexes(prefix) || tdPrefix == prefix
	})
	return size, found && uniform
}

// uniformSize reports the one size every matching entry shares: found is
// false when nothing matches, uniform false when one has no size or two
// differ.
func (p ecsTaskDefPlans) uniformSize(match func(string) bool) (size taskDefinitionFargateSize, found, uniform bool) {
	var first *taskDefinitionFargateSize
	uniform = true
	for addr, s := range p.sizes {
		if !match(addr) {
			continue
		}
		found = true
		if s == nil || (first != nil && *first != *s) {
			uniform = false
			continue
		}
		first = s
	}
	if !found || !uniform || first == nil {
		return taskDefinitionFargateSize{}, found, false
	}
	return *first, true, true
}

// applyECSTaskDefinitionPlans stamps both decisions onto the tree: the
// size of every "ecs_service" with none yet (a value the resolved-value
// path already found always wins; EC2/EXTERNAL launch types are left
// alone), and "ecs_task_definition_referenced" (no rate, priced as free)
// on every task definition a planned service instance runs.
func applyECSTaskDefinitionPlans(resources []model.Resource, plans ecsTaskDefPlans) {
	if len(plans.services) == 0 {
		return
	}
	// Module instances in which each service config block is planned.
	planned := map[string]map[string]bool{}
	var walkServices func([]model.Resource)
	walkServices = func(rs []model.Resource) {
		for i := range rs {
			r := &rs[i]
			if r.Type == "ecs_service" {
				cfg := stripAllIndexes(r.Address)
				if planned[cfg] == nil {
					planned[cfg] = map[string]bool{}
				}
				planned[cfg][ecsServiceModulePrefix(r.Address)] = true
				if !r.ECSEC2LaunchType && r.PodVCPU == 0 && r.PodMemoryGB == 0 {
					if size, ok := plans.sizeFor(r.Address); ok {
						applyServiceTaskDefinitionSize(r, size, plans.onFargate[r.Address])
					}
				}
			}
			walkServices(r.Children)
		}
	}
	walkServices(resources)

	runs := func(taskDefAddress string) bool {
		instance := ecsModulePrefixBefore(taskDefAddress, "aws_ecs_task_definition")
		keys := []string{ecsConfigFormWithResourceIndex(taskDefAddress), stripAllIndexes(taskDefAddress)}
		for svc, plan := range plans.services {
			for _, k := range keys {
				sameModule, ok := plan.candidates[k]
				if !ok {
					continue
				}
				// A service switched off (count = 0, nothing planned) still
				// marks its task definition: a task definition alone is
				// never billed. Where the service is planned in module
				// instances, only those instances' task definitions count.
				if len(planned[svc]) == 0 || !sameModule || planned[svc][instance] {
					return true
				}
			}
		}
		return false
	}
	var walkTaskDefs func([]model.Resource)
	walkTaskDefs = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "ecs_task_definition" && runs(rs[i].Address) {
				rs[i].Type = "ecs_task_definition_referenced"
			}
			walkTaskDefs(rs[i].Children)
		}
	}
	walkTaskDefs(resources)
}

// referencedFargateTaskDefinitionAddresses lists every managed task
// definition (config address) some service can run.
func referencedFargateTaskDefinitionAddresses(show terraformShow) map[string]bool {
	out := map[string]bool{}
	for _, plan := range buildECSTaskDefPlans(show).services {
		for addr := range plan.candidates {
			out[addr] = true
		}
	}
	return out
}

// ecsTaskDefRefRel reduces one reference to the task definition it names,
// relative to the referencing block's module ("aws_ecs_task_definition.api",
// "aws_ecs_task_definition.api[\"k\"]", "data.aws_ecs_task_definition.x").
// Managed references were module-qualified by flattenConfigResources; data
// references keep their module-relative form. The address is split on dots
// outside brackets, so a for_each key with a dot stays whole.
func ecsTaskDefRefRel(ref, modulePrefix string) (rel string, isData, ok bool) {
	parts := splitAddressOutsideBrackets(ref)
	if len(parts) >= 3 && parts[0] == "data" && stripIndexSuffix(parts[1]) == "aws_ecs_task_definition" {
		return strings.Join(parts[:3], "."), true, true
	}
	if !strings.HasPrefix(ref, modulePrefix+"aws_ecs_task_definition.") {
		return "", false, false
	}
	p := splitAddressOutsideBrackets(strings.TrimPrefix(ref, modulePrefix))
	if len(p) < 2 {
		return "", false, false
	}
	return strings.Join(p[:2], "."), false, true
}

// ecsServiceModulePrefix is everything before "aws_ecs_service." in a
// service address: "" at the root, "module.svc[\"a\"]." in a module
// instance, "module.svc." in a config address.
func ecsServiceModulePrefix(address string) string {
	return ecsModulePrefixBefore(address, "aws_ecs_service")
}

// ecsModulePrefixBefore is the module part of a resource address (with its
// trailing dot) in front of the last segment of type typ, found on the
// address split outside brackets, so a for_each key that happens to
// contain "aws_ecs_service." is never mistaken for the type.
func ecsModulePrefixBefore(address, typ string) string {
	parts := splitAddressOutsideBrackets(address)
	for i := len(parts) - 2; i >= 0; i-- {
		if parts[i] == typ {
			if i == 0 {
				return ""
			}
			return strings.Join(parts[:i], ".") + "."
		}
	}
	return ""
}

// ecsConfigFormWithResourceIndex drops module-instance indexes but keeps
// the task definition's own: module.svc["a"].aws_ecs_task_definition.api[1]
// -> module.svc.aws_ecs_task_definition.api[1].
func ecsConfigFormWithResourceIndex(address string) string {
	prefix := ecsModulePrefixBefore(address, "aws_ecs_task_definition")
	if prefix == "" {
		return address
	}
	return stripAllIndexes(prefix) + address[len(prefix):]
}

// splitAddressOutsideBrackets splits a Terraform address on the dots that
// are outside [...] (and outside quoted keys inside them).
func splitAddressOutsideBrackets(address string) []string {
	var parts []string
	var b strings.Builder
	depth, inQuote, escaped := 0, false, false
	for _, c := range address {
		switch {
		case depth > 0 && inQuote:
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inQuote = false
			}
		case depth > 0 && c == '"':
			inQuote = true
		case c == '[':
			depth++
		case c == ']' && depth > 0:
			depth--
		case depth == 0 && c == '.':
			parts = append(parts, b.String())
			b.Reset()
			continue
		}
		b.WriteRune(c)
	}
	return append(parts, b.String())
}

// stripAllIndexes removes every count/for_each index from an address, in
// module segments too: module.svc["a"].aws_ecs_service.api[0] ->
// module.svc.aws_ecs_service.api, the form configuration addresses use.
// Brackets inside a quoted for_each key are kept as part of the key.
func stripAllIndexes(address string) string {
	var b strings.Builder
	depth, inQuote, escaped := 0, false, false
	for _, c := range address {
		switch {
		case depth > 0 && inQuote:
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inQuote = false
			}
		case depth > 0 && c == '"':
			inQuote = true
		case c == '[':
			depth++
		case c == ']' && depth > 0:
			depth--
		case depth == 0:
			b.WriteRune(c)
		}
	}
	return b.String()
}

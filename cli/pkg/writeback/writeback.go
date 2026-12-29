// Package writeback implements --write-changes: turning a what-if
// simulation's already-computed result into a real, on-disk change — never
// to the user's original input, always to a fresh copy of it.
//
// Supported inputs: plain Terraform (.tf, including local modules),
// Terragrunt, and Atmos (all are, underneath, a directory this package
// copies and then patches in place), plus this tool's own YAML/JSON schema
// (see pkg/parser's package doc comment). A raw .tfstate file, a `pulumi
// stack export`, and a CloudFormation template all have no meaningful
// "source to write back to" (a deployed-state snapshot, an unparsed
// program, and a build artifact, respectively) and are rejected outright by
// GenerateChangedFiles rather than silently doing nothing.
//
// Even within a supported format, only a literal-valued attribute is ever
// overwritten. An attribute that's a variable reference, a resource
// reference, or any other expression is left untouched and reported as
// skipped — see hcl.go's patchAttribute, which mirrors the literal-vs-
// expression test pkg/parser/terragrunt.go's literalGoValue already applies
// on the read side.
//
// A plain-Terraform local module reused by two or more `module` blocks (or
// one `module` block with count/for_each) has the same all-instances-at-once
// footgun the count/for_each guard already covers for a single resource
// block: its .tf files back every instantiation. sharedLocalModuleDirs finds
// those directories up front and applyOne / applyRemove refuse to touch a
// resource in one — see hcl.go.
//
// For Terragrunt / Atmos, a resource's value most often lives not in the
// module .tf (which is shared across units) but in the owning unit's own
// terragrunt.hcl `inputs` block or the Atmos stack YAML's `vars` — so a
// `var.<name>` there is chased to that unit-local file and patched (see
// tryPatchTerragruntInputs / tryPatchAtmosVars). A plain literal in a
// shared module is refused, not patched, since it would change every unit.
package writeback

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cfnyaml"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

// WrittenChange is one --target/--scenario flag whose simulated value was
// successfully patched into outDir.
type WrittenChange struct {
	Target string
	Flag   string
	File   string // path relative to Result.OutDir
}

// SkippedChange is one flag GenerateChangedFiles could not safely translate
// back into source — Reason is always specific enough to act on (which
// attribute, and why), never a generic "failed".
type SkippedChange struct {
	Target string
	Flag   string
	Reason string
}

// Result is GenerateChangedFiles' full account of what happened — every
// change is either in Written or Skipped, never silently dropped.
type Result struct {
	OutDir  string
	Written []WrittenChange
	Skipped []SkippedChange
}

type inputKind int

const (
	kindUnsupported inputKind = iota
	kindHCL                   // plain Terraform or Terragrunt — a directory of .tf files to copy+patch
	kindOwnSchema             // this tool's own YAML/JSON schema
)

// GenerateChangedFiles patches every literal-valued attribute changes
// touched into a fresh copy of inputPath under outDir — inputPath itself is
// only ever opened for reading. simulated must be the WhatIfReport's own
// SimulatedInfra (RunWhatIf/RunWhatIfScenario's result): the already
// delta-resolved, final values, not the raw --flag strings (which may use
// "+20"/"-10" syntax that isn't a valid source literal on its own). changes
// is the same []tree.TargetChange the what-if run itself used (build a
// one-element slice for a plain --target run).
func GenerateChangedFiles(inputPath, outDir string, changes []tree.TargetChange, simulated model.Infrastructure) (Result, error) {
	return GenerateChangedFilesFrom(inputPath, outDir, changes, simulated, simulated)
}

// GenerateChangedFilesFrom is GenerateChangedFiles with the original
// infrastructure too: a removed resource is looked up there, since the
// simulation has already taken it out (looking it up in simulated skipped
// every Terraform/Terragrunt/Atmos removal as "not found").
func GenerateChangedFilesFrom(inputPath, outDir string, changes []tree.TargetChange, original, simulated model.Infrastructure) (Result, error) {
	kind, rootDir, err := detectInputKind(inputPath)
	if err != nil {
		return Result{}, err
	}
	if kind == kindUnsupported {
		return Result{}, i18n.Errorf("unsupported input format")
	}

	if kind == kindOwnSchema {
		// Unlike the Terraform/Terragrunt path below, this writes exactly
		// one uniquely-named file ("<name>_cct.<ext>", see
		// cctSuffixedName in schema.go) rather than copying a whole
		// directory tree, so there's no risk in outDir being the same
		// directory the input already lives in, and no reason to demand
		// it be empty — the _cct suffix is what keeps this from ever
		// colliding with (or looking like) something the user authored.
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return Result{}, err
		}
		written, skipped, err := patchOwnSchemaFile(rootDir, outDir, changes, simulated)
		if err != nil {
			return Result{}, err
		}
		result := Result{OutDir: outDir, Written: written, Skipped: skipped}
		return result, writeManifestBestEffort(result, "WHATIF_CHANGES_cct.md")
	}

	absIn, err := filepath.Abs(rootDir)
	if err != nil {
		return Result{}, err
	}
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return Result{}, err
	}
	if absOut == absIn || strings.HasPrefix(absOut+string(filepath.Separator), absIn+string(filepath.Separator)) {
		return Result{}, i18n.Errorf("--write-changes output directory must not be the input's own directory, or inside it")
	}

	if err := prepareOutDir(outDir); err != nil {
		return Result{}, err
	}
	if err := copyTree(rootDir, outDir); err != nil {
		return Result{}, err
	}

	// A plain-Terraform local module (`module "x" { source = "./modules/x" }`)
	// reused by two or more `module` blocks lives in one directory whose .tf
	// files back every instance — patching a resource there changes all of
	// them, not just the target. Terragrunt/Atmos have their own StackPath-
	// keyed guard below; this covers the plain-TF case, which has no
	// StackPath to anchor on. Computed once here, consulted by applyOne /
	// applyRemove.
	sharedMods := sharedLocalModuleDirs(outDir)

	result := Result{OutDir: outDir}
	for _, change := range changes {
		result.apply(outDir, change, original, simulated, sharedMods)
	}

	return result, writeManifestBestEffort(result, "WHATIF_CHANGES.md")
}

// apply patches one change into the copy at outDir.
func (result *Result) apply(outDir string, change tree.TargetChange, original, simulated model.Infrastructure, sharedMods map[string]bool) {
	// Synthesizing a brand-new resource into Terraform/Terragrunt HCL
	// needs generating a whole new resource block from scratch, not
	// patching one attribute on an existing one — a big enough step to
	// stay a documented gap rather than a guess at formatting/placement
	// (see the package doc comment above). Unlike Remove below, there's
	// no real caller waiting on this either — --optimize itself never
	// produces an Add entry.
	if change.Add != nil {
		result.Skipped = append(result.Skipped, SkippedChange{Target: change.Add.Name, Flag: "add", Reason: i18n.N("structural what-if changes (add:) aren't supported by --write-changes yet")})
		return
	}

	lookup := simulated
	if change.Remove {
		lookup = original
	}
	res, ok := findResource(lookup, change.Target)
	if !ok {
		reason := i18n.N("resource not found in the simulated infrastructure")
		if change.Remove {
			result.Skipped = append(result.Skipped, SkippedChange{Target: change.Target, Flag: "remove", Reason: reason})
			return
		}
		for flag := range change.Flags {
			result.Skipped = append(result.Skipped, SkippedChange{Target: change.Target, Flag: flag, Reason: reason})
		}
		return
	}
	tfType, tfName, ok := tfTypeName(res.Address)
	if !ok {
		reason := i18n.N("no Terraform resource address recorded for this target")
		if change.Remove {
			result.Skipped = append(result.Skipped, SkippedChange{Target: change.Target, Flag: "remove", Reason: reason})
			return
		}
		for flag := range change.Flags {
			result.Skipped = append(result.Skipped, SkippedChange{Target: change.Target, Flag: flag, Reason: reason})
		}
		return
	}

	if change.Remove {
		result.applyRemove(outDir, change.Target, tfType, tfName, res.StackPath, sharedMods)
		return
	}

	for _, flag := range volumeTypeFirst(change.Flags) {
		result.applyOne(outDir, change.Target, flag, tfType, tfName, res, sharedMods)
	}
}

// volumeTypeFirst is flags' names with volume-type at the front, since
// addsToNewVolumeType looks at whether it was written.
func volumeTypeFirst(flags map[string]string) []string {
	names := make([]string, 0, len(flags))
	for flag := range flags {
		names = append(names, flag)
	}
	sort.Slice(names, func(i, j int) bool {
		if first := names[i] == "volume-type"; first != (names[j] == "volume-type") {
			return first
		}
		return names[i] < names[j]
	})
	return names
}

// addsToNewVolumeType reports whether flag is an EBS volume's IOPS or
// throughput and the same change already wrote the volume's new type in file.
// Only then can the attribute be added where there was none: a gp2 volume
// declares neither, and AWS rejects a throughput on one that stays gp2.
func (result *Result) addsToNewVolumeType(target, flag, tfType, file string) bool {
	return tfType == "aws_ebs_volume" && (flag == "iops" || flag == "throughput") &&
		slices.Contains(result.Written, WrittenChange{Target: target, Flag: "volume-type", File: file})
}

func (result *Result) applyOne(outDir, target, flag, tfType, tfName string, res model.Resource, sharedMods map[string]bool) {
	skip := func(reason string) {
		result.Skipped = append(result.Skipped, SkippedChange{Target: target, Flag: flag, Reason: reason})
	}

	mapping, reason := resolveMapping(flag, tfType)
	if reason != "" {
		skip(reason)
		return
	}
	raw, ok := resolvedValue(flag, res)
	if !ok {
		skip(i18n.N("no resolved value to write for this flag"))
		return
	}
	// ElastiCache's and MemoryDB's model InstanceType is the composed
	// "<node type>_<engine>" key; the HCL "node_type" attribute is just
	// the bare node type. (The own-schema path keeps the composed value —
	// its instance_type field stores exactly what the parser re-reads.)
	if lt := strings.ToLower(res.Type); flag == "instance-class" && (strings.HasPrefix(lt, "elasticache") || lt == "memorydb_cluster") {
		if s, ok := raw.(string); ok {
			raw = strings.SplitN(s, "_", 2)[0]
		}
	}
	ctyVal, err := toCtyValue(raw)
	if err != nil {
		skip(err.Error())
		return
	}

	matches, err := findResourceBlocks(outDir, tfType, tfName)
	if err != nil {
		skip(i18n.N("error scanning source for %s.%s: %v", tfType, tfName, err))
		return
	}
	switch len(matches) {
	case 0:
		skip(i18n.N("no resource %q %q block found in any local .tf file", tfType, tfName))
		return
	case 1:
		// exactly one candidate — proceed below
	default:
		skip(i18n.N("ambiguous: %d resource blocks named %s.%s found across the source tree — apply this change by hand", len(matches), tfType, tfName))
		return
	}

	relMatch, err := filepath.Rel(outDir, matches[0])
	if err != nil {
		relMatch = matches[0]
	}

	if sharedMods[canonicalDir(filepath.Dir(matches[0]))] {
		skip(i18n.N("%s.%s is declared in %s, a local module instantiated more than once (by multiple `module` blocks, or one using count/for_each) — patching it there would change every instance, not just %q; edit that module by hand, or move the value into a per-instance variable", tfType, tfName, filepath.Dir(relMatch), target))
		return
	}

	// A resource that came from a Terragrunt unit / Atmos stack (StackPath
	// set) is defined in a module/component .tf, never in the unit's own
	// directory — and that module is potentially shared by other units. So
	// classify the attribute here rather than writing it: a `var.<name>`
	// gets routed to the unit's own terragrunt.hcl inputs / stack vars
	// below; a plain literal is refused, because patching the shared module
	// would silently change every unit that uses it, not just this target.
	sharedModule := res.StackPath != "" && !pathWithin(matches[0], filepath.Join(outDir, res.StackPath))

	patchResult, err := patchAttribute(matches[0], tfType, tfName, mapping, ctyVal, sharedModule, result.addsToNewVolumeType(target, flag, tfType, relMatch))
	if err != nil {
		skip(i18n.N("error patching %s: %v", matches[0], err))
		return
	}
	if patchResult.SkipReason == "" && !patchResult.IsLiteral {
		result.Written = append(result.Written, WrittenChange{Target: target, Flag: flag, File: relMatch})
		return
	}
	if patchResult.IsLiteral {
		skip(i18n.N("%s is a plain literal in %s, a module/component shared across units — patching it there would change every unit that uses it, not just %q; edit that file by hand, or override the value in this unit's own terragrunt.hcl inputs / Atmos stack vars", strings.Join(mapping, "."), relMatch, target))
		return
	}

	// The module attribute wasn't a literal but was recognizably
	// `var.<name>`, and this resource came from a Terragrunt unit or an
	// Atmos stack — the real value lives in that unit's own terragrunt.hcl
	// `inputs` block or the stack YAML's `vars`, so try there.
	if patchResult.VarRef != "" && res.StackPath != "" {
		if atmosRoot, isAtmos := atmosRootDir(outDir); isAtmos {
			writtenRel, atReason, err := tryPatchAtmosVars(atmosRoot, res.StackPath, patchResult.VarRef, ctyVal)
			if err != nil {
				skip(i18n.N("error patching Atmos stack vars: %v", err))
				return
			}
			if writtenRel != "" {
				result.Written = append(result.Written, WrittenChange{Target: target, Flag: flag, File: writtenRel})
				return
			}
			skip(i18n.N("%s (also checked %s's Atmos stack vars.%s: %s)", patchResult.SkipReason, res.StackPath, patchResult.VarRef, atReason))
			return
		}

		ok, tgReason, err := tryPatchTerragruntInputs(outDir, res.StackPath, patchResult.VarRef, ctyVal)
		if err != nil {
			skip(i18n.N("error patching terragrunt.hcl inputs: %v", err))
			return
		}
		if ok {
			rel := filepath.Join(res.StackPath, "terragrunt.hcl")
			result.Written = append(result.Written, WrittenChange{Target: target, Flag: flag, File: rel})
			return
		}
		skip(i18n.N("%s (also checked %s's terragrunt.hcl inputs.%s: %s)", patchResult.SkipReason, res.StackPath, patchResult.VarRef, tgReason))
		return
	}

	skip(patchResult.SkipReason)
}

// pathWithin reports whether file is dir itself or somewhere beneath it,
// both taken as absolute paths — the same containment test
// GenerateChangedFiles uses to reject an output dir inside the input.
func pathWithin(file, dir string) bool {
	af, err1 := filepath.Abs(file)
	ad, err2 := filepath.Abs(dir)
	if err1 != nil || err2 != nil {
		return false
	}
	return af == ad || strings.HasPrefix(af+string(filepath.Separator), ad+string(filepath.Separator))
}

// atmosRootDir returns outDir and true when it holds an atmos.yaml /
// atmos.yml — the one unambiguous signal (same as pkg/parser.LooksLikeAtmosRoot)
// that a StackPath means "<stack>/<component>" and the value to patch lives
// in a stack YAML's vars, not a terragrunt.hcl inputs block.
func atmosRootDir(outDir string) (string, bool) {
	for _, name := range []string{"atmos.yaml", "atmos.yml"} {
		if info, err := os.Stat(filepath.Join(outDir, name)); err == nil && !info.IsDir() {
			return outDir, true
		}
	}
	return "", false
}

// applyRemove deletes the whole `resource "tfType" "tfName"` block for a
// remove: entry — reuses findResourceBlocks for the exact same "0 found" /
// "ambiguous, found in N files" handling applyOne's flag path already has,
// since locating the right file is identical either way; only what happens
// once it's found differs (removeResourceBlock instead of patchAttribute).
func (result *Result) applyRemove(outDir, target, tfType, tfName, stackPath string, sharedMods map[string]bool) {
	skip := func(reason string) {
		result.Skipped = append(result.Skipped, SkippedChange{Target: target, Flag: "remove", Reason: reason})
	}

	matches, err := findResourceBlocks(outDir, tfType, tfName)
	if err != nil {
		skip(i18n.N("error scanning source for %s.%s: %v", tfType, tfName, err))
		return
	}
	switch len(matches) {
	case 0:
		skip(i18n.N("no resource %q %q block found in any local .tf file", tfType, tfName))
		return
	case 1:
		// exactly one candidate — proceed below
	default:
		skip(i18n.N("ambiguous: %d resource blocks named %s.%s found across the source tree — remove it by hand", len(matches), tfType, tfName))
		return
	}

	if sharedMods[canonicalDir(filepath.Dir(matches[0]))] {
		rel, relErr := filepath.Rel(outDir, matches[0])
		if relErr != nil {
			rel = matches[0]
		}
		skip(i18n.N("%s.%s is declared in %s, a local module instantiated more than once (by multiple `module` blocks, or one using count/for_each) — removing it there would remove it from every instance, not just %q; do this by hand", tfType, tfName, filepath.Dir(rel), target))
		return
	}

	// Same shared-module reasoning as applyOne: a resource that came from a
	// Terragrunt unit / Atmos stack lives in a module/component .tf that
	// other units may share — deleting the block there would remove it
	// everywhere, not just for this target.
	if stackPath != "" && !pathWithin(matches[0], filepath.Join(outDir, stackPath)) {
		rel, relErr := filepath.Rel(outDir, matches[0])
		if relErr != nil {
			rel = matches[0]
		}
		skip(i18n.N("%s.%s is declared in %s, a module/component shared across units — removing it there would remove it from every unit that uses it, not just %q; do this by hand", tfType, tfName, rel, target))
		return
	}

	removeResult, err := removeResourceBlock(matches[0], tfType, tfName)
	if err != nil {
		skip(i18n.N("error removing %s: %v", matches[0], err))
		return
	}
	if removeResult.SkipReason != "" {
		skip(removeResult.SkipReason)
		return
	}

	rel, err := filepath.Rel(outDir, matches[0])
	if err != nil {
		rel = matches[0]
	}
	result.Written = append(result.Written, WrittenChange{Target: target, Flag: "remove", File: rel})
}

// findResource resolves target the same way the what-if simulator itself
// does (tree.FindResourceByNameExact: exact Terraform address match first,
// falling back to a bare name match, with "name#N" disambiguation when
// several resources share a name) against the already-simulated
// infrastructure, so a resolved value always comes from the resource the
// report actually showed changing.
//
// This used to be a separate, simpler implementation that only checked
// r.Address == target / r.Name == target — it never understood the "#N"
// suffix at all, so --write-changes silently failed with "resource not
// found" for every target that needed disambiguation (any Terragrunt
// multi-env setup with the same resource name across dev/staging/prod
// units, or any Terraform count/for_each resource), even though the exact
// same target resolved correctly for the console report. Confirmed live
// against terragrunt-multi-env/: "-t web#2" (three "web" instances across
// dev/staging/prod) applied correctly in the console output but
// --write-changes reported "web#2: resource not found in the simulated
// infrastructure".
func findResource(infra model.Infrastructure, target string) (model.Resource, bool) {
	ref, err := tree.FindResourceByNameExact(infra.Resources, target)
	if err != nil {
		return model.Resource{}, false
	}
	return *ref, true
}

// tfTypeName splits a Terraform resource address ("aws_instance.web",
// "module.vpc.aws_instance.web[0]") into its type and name — the last two
// dot-separated segments are always the resource's own type.name, with any
// count/for_each index suffix on the name stripped; everything before that
// (a "module.<name>" chain) is deliberately ignored, since resource blocks
// are located by type+name signature across the whole copied tree (see
// findResourceBlocks), not by walking module source references.
func tfTypeName(address string) (tfType, tfName string, ok bool) {
	addr := strings.TrimSpace(address)
	if addr == "" {
		return "", "", false
	}
	// Drop every count/for_each key first (module ones too), honoring
	// quotes, so a key with a dot (web["a.b"]) doesn't split the name.
	segs := strings.Split(withoutInstanceKeys(addr), ".")
	if len(segs) < 2 {
		return "", "", false
	}
	tfType = segs[len(segs)-2]
	tfName = segs[len(segs)-1]
	return tfType, tfName, tfType != "" && tfName != ""
}

// withoutInstanceKeys removes every [...] from a Terraform address; a "]"
// or "." inside a quoted key stays part of the key being removed.
func withoutInstanceKeys(address string) string {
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

// detectInputKind decides what GenerateChangedFiles can do with inputPath.
// For the HCL cases, rootDir is the whole directory that must be copied
// (Terraform/Terragrunt always evaluate a directory as one config, never a
// single file in isolation); for kindOwnSchema, rootDir is inputPath itself.
//
// This intentionally duplicates a small slice of pkg/parser.LoadInfrastructure's
// own format sniffing (see parser.go's detectFormat) rather than exporting
// that package's internals just for this one caller — the two are allowed
// to drift independently since this one only ever needs "is there real
// source here to patch", not a full parse.
func detectInputKind(inputPath string) (inputKind, string, error) {
	info, err := os.Stat(inputPath)
	if err != nil {
		return kindUnsupported, "", err
	}
	if info.IsDir() {
		return kindHCL, inputPath, nil
	}
	if tfsource.IsSourceFile(inputPath) {
		return kindHCL, filepath.Dir(inputPath), nil
	}
	// A plan JSON (terraform/tofu show -json) is a computed snapshot like a
	// .tfstate: nothing to patch. Checked before the probe below, which a
	// plan with text before its JSON would otherwise send to the YAML path.
	if parser.IsTerraformPlanJSON(inputPath) {
		return kindUnsupported, "", nil
	}

	data, err := os.ReadFile(inputPath)
	if err != nil {
		return kindUnsupported, "", err
	}

	var probe struct {
		Resources        json.RawMessage `json:"Resources"`
		TerraformVersion json.RawMessage `json:"terraform_version"`
		LowerResources   json.RawMessage `json:"resources"`
		Deployment       json.RawMessage `json:"deployment"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		if cfnyaml.Is(data) {
			return kindUnsupported, "", nil // CloudFormation template in YAML
		}
		// Not JSON at all: this tool's own schema also accepts YAML, which
		// fails this probe immediately and falls through here, same as
		// detectFormat's own fallback.
		return kindOwnSchema, inputPath, nil
	}
	switch {
	case probe.Deployment != nil:
		return kindUnsupported, "", nil // Pulumi stack export
	case probe.Resources != nil:
		return kindUnsupported, "", nil // CloudFormation template
	case probe.TerraformVersion != nil && probe.LowerResources != nil:
		return kindUnsupported, "", nil // raw .tfstate
	default:
		return kindOwnSchema, inputPath, nil
	}
}

// writeManifestBestEffort records, in plain Markdown inside the generated
// output itself, exactly what got written and what didn't (and why) — the
// same "never a silent skip" posture WhatIfReport.SomeNotAvailable already
// uses for unpriced resources. Its own write failure (e.g. the disk filled
// up right after the real patched files were already written
// successfully) is deliberately swallowed rather than returned as
// GenerateChangedFiles' error: this manifest is a convenience summary, not
// the actual deliverable, and letting its failure make an otherwise-
// successful run look like nothing happened would be worse than a missing
// summary file.
func writeManifestBestEffort(result Result, filename string) error {
	_ = writeManifest(result, filename)
	return nil
}

func writeManifest(result Result, filename string) error {
	var b strings.Builder
	para := func(text string) {
		b.WriteString(strings.Join(textwidth.Wrap(text, 76), "\n") + "\n\n")
	}
	b.WriteString("# " + i18n.T("CloudCostTree — what-if changes written") + "\n\n")
	para(i18n.T("Every file this produced is either a copy of the original input with the simulated what-if changes applied, or (for this tool's own YAML/JSON schema) a new file with the suffix \"_cct\" next to it. The original input was never modified."))

	if len(result.Written) == 0 {
		b.WriteString(i18n.T("No change could be safely written back to source this run — see below.") + "\n\n")
	} else {
		b.WriteString("## " + i18n.T("Written") + "\n\n")
		for _, w := range result.Written {
			b.WriteString(i18n.T("- `--%s` on %q -> `%s`", w.Flag, w.Target, w.File) + "\n")
		}
		b.WriteString("\n")
	}

	if len(result.Skipped) > 0 {
		b.WriteString("## " + i18n.T("Skipped — apply these by hand") + "\n\n")
		for _, s := range result.Skipped {
			b.WriteString(i18n.T("- `--%s` on %q: %s", s.Flag, s.Target, s.Reason) + "\n")
		}
		b.WriteString("\n")
	}

	return os.WriteFile(filepath.Join(result.OutDir, filename), []byte(b.String()), 0o644)
}

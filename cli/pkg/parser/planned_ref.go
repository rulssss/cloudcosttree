package parser

import "strings"

// Resolving a configuration reference to the planned instance it names.
//
// referencedResourceAddress returns a reference in configuration form,
// qualified with the referencing block's module path but without module
// instance keys: "aws_kinesis_stream.s", `aws_kinesis_stream.s["a.b"]`,
// "module.app.aws_db_instance.src[0]". A planned child instance lives in
// one module instance (`module.app["eu"].aws_kinesis_stream_consumer.c`),
// and the parent it means is in that same module instance:
//
//   - a reference with its own index names exactly that instance;
//   - a reference to the whole block names it only when the block has a
//     single planned instance there (a block with count/for_each referenced
//     as a whole, e.g. through each.key, could be any of them: unresolved,
//     never "the last one").
//
// Callers key their per-parent values by the planned address, so two
// instances of one block never overwrite each other.

// plannedModulePrefix is the module part (with its trailing dot) of a
// planned resource address: `module.app["eu"].aws_x.y[0]` ->
// `module.app["eu"].`, "" at the root. Data sources keep their "data."
// marker out of it.
func plannedModulePrefix(address string) string {
	parts := splitAddressOutsideBrackets(address)
	end := len(parts) - 2
	if end > 0 && parts[end-1] == "data" {
		end--
	}
	if end <= 0 {
		return ""
	}
	return strings.Join(parts[:end], ".") + "."
}

// plannedRefIndex lists planned instances by block (stripAllIndexes form).
type plannedRefIndex map[string][]string

func (x plannedRefIndex) add(address string) {
	block := stripAllIndexes(address)
	x[block] = append(x[block], address)
}

// resolve returns the planned address of the instance ref names, seen from
// the planned child instance childAddress (see the comment above).
func (x plannedRefIndex) resolve(childAddress, ref string) (string, bool) {
	prefix := plannedModulePrefix(childAddress)
	cfgPrefix := stripAllIndexes(prefix)
	if !strings.HasPrefix(ref, cfgPrefix) {
		return "", false
	}
	full := prefix + ref[len(cfgPrefix):]
	var match []string
	for _, cand := range x[stripAllIndexes(full)] {
		if plannedModulePrefix(cand) != prefix {
			continue
		}
		if cand == full {
			return cand, true
		}
		if ref == stripAllIndexes(ref) {
			match = append(match, cand)
		}
	}
	if len(match) == 1 {
		return match[0], true
	}
	return "", false
}

// candidates is resolve for a conservative check (a disqualifier): the one
// instance ref names when it resolves, otherwise every instance of the
// named block in the child's module instance.
func (x plannedRefIndex) candidates(childAddress, ref string) []string {
	if one, ok := x.resolve(childAddress, ref); ok {
		return []string{one}
	}
	prefix := plannedModulePrefix(childAddress)
	cfgPrefix := stripAllIndexes(prefix)
	if !strings.HasPrefix(ref, cfgPrefix) {
		return nil
	}
	full := prefix + ref[len(cfgPrefix):]
	var out []string
	for _, cand := range x[stripAllIndexes(full)] {
		if plannedModulePrefix(cand) == prefix {
			out = append(out, cand)
		}
	}
	return out
}

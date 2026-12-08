package iam

// init adds providerReads (provider_reads_gen.go) to each type's Read set and
// providerTagUpdates to its Update set, so every consumer of Mappings (the
// policy, privilege-escalation review, ARN scoping) sees the calls the
// Terraform AWS provider really makes on refresh and on a tag change.
// Regenerate with scripts/gen-provider-reads.py when the pinned provider
// version moves.
func init() {
	for tfType, reads := range providerReads {
		entry, ok := Mappings[tfType]
		if !ok {
			continue
		}
		entry.Read = mergeActions(entry.Read, reads)
		Mappings[tfType] = entry
	}
	for tfType, tags := range providerTagUpdates {
		entry, ok := Mappings[tfType]
		if !ok {
			continue
		}
		entry.Update = mergeActions(entry.Update, tags)
		Mappings[tfType] = entry
	}
}

// mergeActions returns have plus every action of add it doesn't hold yet,
// in order, without touching have's backing array.
func mergeActions(have, add []string) []string {
	seen := make(map[string]bool, len(have))
	for _, a := range have {
		seen[a] = true
	}
	merged := append([]string(nil), have...)
	for _, a := range add {
		if !seen[a] {
			seen[a] = true
			merged = append(merged, a)
		}
	}
	return merged
}

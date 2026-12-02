# Provenance

This directory is a pinned, unmodified snapshot of
[iamatic](https://gitlab.com/skyline-labs/iamatic) by Skyline Labs, kept for
license/attribution provenance. It is not built as part of the
`cloudcosttree` Go module (it retains its own `go.mod`, so Go treats it as a
separate module boundary).

- Upstream commit: `47d37bdcbce8b6498d47b5bf64474c60ad1de447` (2026-03-22)
- Pulled: 2026-08-24
- License: MIT (see `LICENSE` in this directory) — permits copying,
  modifying, and rehosting under the terms in that file, which is preserved
  here unmodified.

CloudCostTree's actual, adapted IAM-policy-generation code lives at
`pkg/iam/` (package `iam`), rehosted under this repo's own module because Go
does not allow importing another module's `internal/` packages, which is
where iamatic's logic lives upstream (`internal/mapper`, `internal/policy`).
`pkg/iam/mappings.go`'s header comment documents this provenance chain in
the built code itself.

If Skyline Labs relicenses or removes the upstream repo, this snapshot
remains usable under the MIT terms it was obtained under (MIT grants are
irrevocable for code already obtained). To pick up upstream improvements
later, diff `third_party/iamatic-upstream/` against a fresh clone of
`https://gitlab.com/skyline-labs/iamatic` and port relevant changes into
`pkg/iam/` by hand — there is no automated sync.

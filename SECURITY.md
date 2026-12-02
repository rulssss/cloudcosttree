# Security policy

## Reporting a vulnerability

Please report security issues privately by email to
**cloudcosttree@gmail.com**, not in a public issue. Include what you found,
how to reproduce it, and the version (`cloudcosttree version`).

You'll get a reply as soon as possible. Once a fix is released, the report
can be credited to you if you want.

## Supported versions

Fixes go into the latest release. The installers, the VS Code extension and
the GitHub Action always install the latest release.

## What's in scope

- The `cloudcosttree` CLI and its MCP server, the VS Code extension, the
  installers (`install.sh`, `install.ps1`) and the GitHub Action in this
  repository.
- The integrity of the published releases: every release's `checksums.txt`
  is signed with Sigstore (see "Verifying downloads" in the README).

CloudCostTree reads your infrastructure files locally and never applies
infrastructure changes. Features that read your AWS account use your own
credentials, read-only, and none of that data is sent to this project.

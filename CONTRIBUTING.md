# Contributing to CloudCostTree

Thanks for helping. Bug reports, pricing corrections, new resource types,
new IAM mappings and fixes to the docs are all welcome.

## Before you start

- **Bugs and wrong prices:** open an issue with the input (a minimal `.tf`,
  template or YAML file is ideal), the command you ran, what you got and
  what you expected. For a price, link the AWS pricing page or the Price
  List entry it should match.
- **Larger changes** (a new input format, a new command): open an issue
  first so we can agree on the approach before you write the code.

## Building and testing

You need Go (the version in [`cli/go.mod`](cli/go.mod)) and, for the VS Code
extension, Node.js 20.

```sh
./scripts/build.sh          # builds bin/cloudcosttree from cli/
./scripts/check.sh          # what CI runs: gofmt, vet, golangci-lint, build,
                            # tests with -race, the core purity check,
                            # govulncheck, and the extension's lint/tests
```

`SKIP_VSCODE=1 ./scripts/check.sh` runs only the Go checks. Every pull
request must pass `./scripts/check.sh`; the CI workflow runs the same script.

A few rules the checks enforce or reviewers will ask for:

- **Prices are never guessed.** If a rate can't be confirmed from AWS's own
  price data, the resource stays unpriced and the report says so; a wrong
  number is worse than an honest gap.
- **Tests come with the change**, using real fixtures where possible
  (`examples/` and each package's own test fixtures).
- **The core stands on its own.** `scripts/check-core-purity.sh` checks that
  `cli/` builds and passes its tests by itself and imports no AWS SDK
  service client. Features that read a live AWS account, the policy engine
  and IAM ARN scoping belong to CloudCostTree Roots and are not part of this
  repository; `cli/pkg/edition` is the seam they plug into.
- **Never write to the user's original files.** Simulated changes go to a
  new file or directory (`--write-changes`), and nothing in this project
  applies infrastructure.

## Sign your commits (DCO)

Contributions are accepted under the [Developer Certificate of
Origin](https://developercertificate.org/): by signing off a commit you
certify that you wrote it, or otherwise have the right to submit it under
this project's license (Apache License 2.0). Add the sign-off with `-s`:

```sh
git commit -s -m "Fix the gp3 throughput price for io2-backed volumes"
```

which appends a line like `Signed-off-by: Your Name <you@example.com>`
(use the same name and email as the commit author). Pull requests with
unsigned commits can't be merged; `git commit --amend -s` or
`git rebase --signoff` fixes them.

## License

By contributing you agree that your contribution is licensed under the
Apache License 2.0, the license of this repository.

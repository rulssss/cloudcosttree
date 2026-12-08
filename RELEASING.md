# Releasing the CloudCostTree GitHub Action

The composite action at the repo root ([`action.yml`](action.yml)) is published
to the [GitHub Marketplace](https://github.com/marketplace/actions/cloudcosttree).

It is versioned **independently of the `cloudcosttree` CLI binary releases**.
The CLI binaries use the `v0.x` tag line in this same repo; the action uses its
own `v1.x` line. Both are cut by the same private release workflow, which only
ever auto-increments the newest `v0.*` release for the CLI, so the two lines
never collide.

## Tag scheme

| Tag                                              | Meaning                                              | Who pins it                                        |
| ------------------------------------------------ | --------------------------------------------------- | ------------------------------------------------- |
| `vX.Y.Z`: annotated, never moved                 | one exact action release                             | reproducible builds                               |
| `vX`: lightweight, **moved forward** on every compatible `vX.Y.Z` | latest compatible release in major `X`               | most users: `uses: rulssss/cloudcosttree@v1`      |
| `main`                                            | development tip                                      | `uses: rulssss/cloudcosttree@main`               |

`v1.0.0` to `v1.2.0` were cut by hand; `v1.2.0` ended up as a lightweight tag
and `v1` as an annotated one. Both resolve to the right commit, and tags are
never rewritten, so they stay as they are.

## How an action release is cut (automatic)

Every CLI release runs this right after the CLI release is published and its
real install is verified:

1. Compare `action.yml` between the newest `v1.X.Y` tag and the public commit
   that was just released. **No change → no action release** (one line in the
   log and the job summary says so).
2. Pick the version:
   - **MINOR** (`v1.3.0`) when `action.yml` has new keys under `inputs:`;
   - **PATCH** (`v1.2.1`) for any other change.
   Anything else you consider a feature still ships as a patch; cut a minor by
   hand if you want one (see below).
3. Create the annotated tag `vX.Y.Z` with the GitHub noreply tagger
   (`rulssss <95251822+rulssss@users.noreply.github.com>`), push it, then move
   `v1` to the same commit (force push).
4. Create the release **CloudCostTree Action vX.Y.Z** with `--latest=false`.
   Its notes list the new inputs, the commits that touched `action.yml` and the
   `uses:` line.
5. Check `releases/latest` still prints a CLI `v0.x` tag. `install.sh`,
   `install.ps1`, the VS Code extension and this action's
   `release-version: latest` all resolve the CLI through it, and an action
   release has no binaries. If it moved, the workflow restores the CLI release
   as latest and fails the step.

A dry run of the release workflow does all the checks and prints what it would
tag and release, but writes nothing to this repo.

A problem in this step is reported as an error annotation and in the job
summary, but it does not stop the CLI's other channels (Homebrew, apt, PyPI,
winget) for a CLI release that is already out.

## The one manual step: Marketplace

GitHub only offers Marketplace publishing in the web release form; there is no
API or `gh` option for it. The job summary prints the exact link to edit the
new release
(`https://github.com/rulssss/cloudcosttree/releases/edit/vX.Y.Z`). There:

1. Tick **Publish this Action to the GitHub Marketplace**.
2. Keep the categories (Primary **Continuous integration**, Secondary
   **Utilities**).
3. Leave **Set as the latest release** unticked.
4. **Update release**, then check:
   `gh api repos/rulssss/cloudcosttree/releases/latest -q .tag_name` must
   print a `v0.x` tag. If not:
   `gh release edit <latest v0.x tag> -R rulssss/cloudcosttree --latest`.

## Cutting one by hand (fallback, or to force a minor/major)

```sh
NEW=v1.3.0   # bump from the current newest v1.X.Y tag

# 1. immutable release tag. The noreply tagger matters: a tag whose tagger
#    is a private e-mail address is rejected on push (GH007).
GIT_COMMITTER_NAME=rulssss \
GIT_COMMITTER_EMAIL=95251822+rulssss@users.noreply.github.com \
  git tag -a "$NEW" -m "CloudCostTree Action $NEW"
git push origin "$NEW"

# 2. move the major tag forward (lightweight)
git tag -f v1 "$NEW^{commit}"
git push -f origin v1

# 3. release, never marked latest
gh release create "$NEW" -R rulssss/cloudcosttree --verify-tag --latest=false \
  --title "CloudCostTree Action $NEW" --notes "What changed, plus the uses: line"
```

Then do the Marketplace step above. If the next CLI release finds `action.yml`
unchanged since your tag, it does nothing.

A breaking change means a new major: cut `v2.0.0`, start a `v2` tag, and update
every doc/example that currently says `@v1`. The automatic step only follows the
`v1` line, so the first `v2` release and the switch to it are manual.

## Never

- Do **not** delete a `v1.x` release: the Marketplace listing is bound to it.
  The release workflow's `delete_old_releases` cleanup only removes old CLI
  `v0.x` releases and skips every other tag.
- Do **not** hand-cut a `v0.x` tag here; those are the CLI's, managed by the
  release workflow.

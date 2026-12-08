# Releasing the CloudCostTree GitHub Action

The composite action at the repo root ([`action.yml`](action.yml)) is listed on
the [GitHub Marketplace](https://github.com/marketplace/actions/cloudcosttree).
Nothing about it is released by hand.

## Which version people get

| Where the user copies it from                 | What they get                     | Behaviour                                         |
| --------------------------------------------- | --------------------------------- | ------------------------------------------------- |
| Marketplace "Use latest version"               | `@v0.X.Y` (the newest CLI release) | exact pin: the action as it was in that release   |
| README / examples                              | `@v1`                             | follows every compatible action update            |
| anyone who wants an exact action version       | `@v1.X.Y`                         | exact pin on the action's own line                |
| development                                    | `@main`                           | development tip                                   |

The Marketplace page always shows this repo's **Latest** release, which is the
CLI's `v0.x` release. Every CLI release commit carries the `action.yml` of that
moment, so `@v0.X.Y` is a valid, exact pin. Its tag stays even after the
release itself is pruned.

## How the v1 line moves (automatic)

Every CLI release, right after the CLI is published and its real install is
verified, the private release workflow:

1. Compares `action.yml` between the newest `v1.X.Y` tag and the public commit
   just released. **No change: nothing happens** (one line in the log and the
   job summary says so).
2. Picks the version: **MINOR** (`v1.3.0`) when `action.yml` has new keys under
   `inputs:`, **PATCH** (`v1.2.1`) for any other change.
3. Creates the annotated tag `vX.Y.Z` with the GitHub noreply tagger
   (`rulssss <95251822+rulssss@users.noreply.github.com>`); its message lists the
   new inputs and the commits that touched `action.yml`. Then it moves `v1`
   (lightweight) to the same commit with a force push.

No GitHub release is created for the action and there is no manual step. A dry
run of the release workflow only prints what it would tag.

A problem in this step is reported as an error annotation and in the job
summary, but it does not stop the CLI's other channels (Homebrew, apt, PyPI,
winget).

## Releases in this repo

- **The newest CLI `v0.x` release, marked Latest.** `install.sh`,
  `install.ps1`, the VS Code extension and this action's
  `release-version: latest` download the CLI through it. Each CLI release
  keeps the newest 5 `v0.x` releases and deletes older ones (tags stay), so a
  recent version can still be downloaded or rolled back to.
- **"CloudCostTree Action v1.0.0" to "v1.2.0".** They were published to the
  Marketplace by hand before this became automatic, and they anchor the
  listing. **Keep them**: removing every Marketplace-published release can take
  the action off the Marketplace. None is marked Latest and none should be.
  Newer action versions are tags only, without a release.

## By hand (only for a new major or a forced bump)

```sh
NEW=v1.3.0
# The noreply tagger matters: a private e-mail tagger is rejected on push (GH007).
GIT_COMMITTER_NAME=rulssss \
GIT_COMMITTER_EMAIL=95251822+rulssss@users.noreply.github.com \
  git tag -a "$NEW" -m "CloudCostTree Action $NEW"
git push origin "$NEW"
git tag -f v1 "$NEW^{commit}"
git push -f origin v1
```

A breaking change means a new major: tag `v2.0.0`, start a `v2` tag, and update
every doc and example that says `@v1`. The automatic step only follows the `v1`
line.

## Never

- Do not delete the "CloudCostTree Action v1.x" releases (see above).
- Do not mark an action release as Latest: Latest must stay the CLI `v0.x`.
- Do not hand-cut a `v0.x` tag here; those belong to the CLI release workflow.

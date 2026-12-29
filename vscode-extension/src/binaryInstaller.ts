// Resolves the cloudcosttree CLI binary the extension shells out to (see
// cliRunner.ts), downloading a prebuilt release into the extension's own
// storage as a last resort — so installing the extension is enough on its
// own, without a separate terminal step, for anyone who doesn't already
// have the CLI on PATH.
import * as fs from "fs";
import * as fsp from "fs/promises";
import * as https from "https";
import * as path from "path";
import { execFile } from "child_process";
import * as vscode from "vscode";
import { verifyAssetChecksum } from "./checksum";
import { tr } from "./l10n";

const RELEASES_REPO = "rulssss/cloudcosttree";
const MAX_REDIRECTS = 5;

// releaseAssetName maps Node's process.platform/process.arch to this
// project's release asset naming (see install.sh and action.yml, which
// both use the same convention) — undefined for any combination this
// project doesn't publish a binary for.
function releaseAssetName(): string | undefined {
  const osNames: Record<string, string> = { darwin: "darwin", linux: "linux", win32: "windows" };
  const archNames: Record<string, string> = { x64: "amd64", arm64: "arm64" };
  const os = osNames[process.platform];
  const arch = archNames[process.arch];
  if (!os || !arch) return undefined;
  return `cloudcosttree-${os}-${arch}${os === "windows" ? ".exe" : ""}`;
}

// commandExists reports whether bin can be executed at all (found on PATH
// and runnable) — any outcome other than Node's own "no such file" (ENOENT)
// means the binary exists, even if the exact args here made it exit
// non-zero.
function commandExists(bin: string): Promise<boolean> {
  return new Promise((resolve) => {
    execFile(bin, ["--help"], { timeout: 5000 }, (err) => {
      resolve(!(err && (err as NodeJS.ErrnoException).code === "ENOENT"));
    });
  });
}

function download(url: string, destPath: string, redirectsLeft = MAX_REDIRECTS): Promise<void> {
  return new Promise((resolve, reject) => {
    const file = fs.createWriteStream(destPath);
    // cleanup() must be awaited before destPath is touched again (a
    // redirect recurses into a fresh download() at the same destPath) --
    // the previous fire-and-forget version raced its own async
    // file.close()/fs.unlink() against the very next line reopening a
    // write stream on that same path, which on GitHub's release-asset
    // redirect (every real download hits this, not an edge case)
    // intermittently unlinked the second stream's target out from under it
    // mid-write, surfacing as "ENOENT ... chmod '....download'" once the
    // caller tried to chmod a file that no longer existed on disk.
    const cleanup = (): Promise<void> =>
      new Promise((resolveCleanup) => {
        file.close(() => fs.unlink(destPath, () => resolveCleanup()));
      });

    // The response handler is async but https.get's callback is void — wrap
    // it so a throw rejects the download() promise instead of becoming an
    // unhandled rejection. cleanup() itself never rejects, so the
    // `void cleanup().then(...)` handlers below can't leak either.
    const req = https.get(url, { headers: { "User-Agent": "cloudcosttree-vscode-extension" } }, (res) => {
      void (async () => {
        const { statusCode, headers } = res;
        if (statusCode && statusCode >= 300 && statusCode < 400 && headers.location) {
          await cleanup();
          if (redirectsLeft <= 0) {
            reject(new Error(tr("too many redirects downloading the CLI binary")));
            return;
          }
          download(headers.location, destPath, redirectsLeft - 1).then(resolve, reject);
          return;
        }
        if (statusCode !== 200) {
          await cleanup();
          reject(new Error(tr("download failed: HTTP {0}", statusCode ?? "?")));
          return;
        }
        res.pipe(file);
        file.on("finish", () => file.close(() => resolve()));
        file.on("error", (err) => {
          void cleanup().then(() => reject(err));
        });
      })().catch(reject);
    });
    req.on("error", (err) => {
      void cleanup().then(() => reject(err));
    });
  });
}

// releaseDownloadBase pins the asset and checksums.txt to the same release
// tag, so a release published between the two requests can never pair one
// release's binary with another's checksums. Falls back to the
// /releases/latest/download redirect only when the tag lookup itself
// failed (e.g. the unauthenticated API rate limit).
function releaseDownloadBase(tag: string | undefined): string {
  return tag
    ? `https://github.com/${RELEASES_REPO}/releases/download/${encodeURIComponent(tag)}`
    : `https://github.com/${RELEASES_REPO}/releases/latest/download`;
}

// downloadVerifiedAsset downloads asset into tmpPath and checks it against
// the same release's checksums.txt (see scripts/build-release.sh), deleting
// tmpPath and throwing on any mismatch or missing entry -- so a corrupt or
// tampered download never reaches the rename that installs it.
async function downloadVerifiedAsset(tag: string | undefined, asset: string, tmpPath: string): Promise<void> {
  const base = releaseDownloadBase(tag);
  await download(`${base}/${asset}`, tmpPath);
  const checksumsPath = `${tmpPath}.checksums.txt`;
  try {
    await download(`${base}/checksums.txt`, checksumsPath);
    await verifyAssetChecksum(tmpPath, asset, await fsp.readFile(checksumsPath, "utf8"));
  } catch (err) {
    await fsp.unlink(tmpPath).catch(() => undefined);
    throw err;
  } finally {
    await fsp.unlink(checksumsPath).catch(() => undefined);
  }
}

let cachedResolvedPath: string | undefined;
let inFlightDownload: Promise<string> | undefined;

// UPDATE_CHECK_INTERVAL_MS throttles how often resolveBinaryPath's case 3
// (an already-downloaded local copy) is willing to hit the network to ask
// GitHub for the latest release tag — every command invocation would
// otherwise mean an API call before every analyze/tree/diff, needlessly
// (GitHub's release cadence is nowhere near per-minute) and riskily (the
// unauthenticated releases API has a low, shared rate limit).
const UPDATE_CHECK_INTERVAL_MS = 24 * 60 * 60 * 1000;

// resolveBinaryPath decides which cloudcosttree binary a call should
// invoke, in priority order:
//   1. The user's own cloudcosttree.binaryPath setting, if they set one —
//      always wins, no download or update-check logic runs at all.
//   2. A "cloudcosttree" already on PATH (installed via install.sh, a
//      package manager, or built from source) — respects that instead of
//      shadowing it with a redundant private copy, and never auto-updates
//      it (it isn't this extension's file to overwrite).
//   3. A copy already downloaded into this extension's own global storage
//      from a previous run — checked against the latest GitHub release (at
//      most once per UPDATE_CHECK_INTERVAL_MS) and silently re-downloaded
//      if a newer one exists, so an extension installed once months ago
//      still picks up CLI fixes/new resource-type support without the user
//      having to reinstall the extension or manually delete the cached
//      binary. See checkForUpdate's doc comment for the failure posture.
//   4. Download one now, into that same storage directory, and use it from
//      here on.
export async function resolveBinaryPath(context: vscode.ExtensionContext, configuredPath: string): Promise<string> {
  const trimmed = configuredPath?.trim();
  if (trimmed && trimmed !== "cloudcosttree") {
    return trimmed;
  }

  if (cachedResolvedPath) {
    return cachedResolvedPath;
  }

  if (await commandExists("cloudcosttree")) {
    cachedResolvedPath = "cloudcosttree";
    return cachedResolvedPath;
  }

  const storageDir = context.globalStorageUri.fsPath;
  await fsp.mkdir(storageDir, { recursive: true });
  const localBinaryName = process.platform === "win32" ? "cloudcosttree.exe" : "cloudcosttree";
  const localPath = path.join(storageDir, localBinaryName);

  if (fs.existsSync(localPath)) {
    await checkForUpdate(localPath);
    cachedResolvedPath = localPath;
    return localPath;
  }

  // Two commands running back-to-back (e.g. analyze, then a what-if
  // simulation before the first download finished) must share one
  // download, not race two of them against the same destination file.
  if (!inFlightDownload) {
    inFlightDownload = downloadBinary(localPath).finally(() => {
      inFlightDownload = undefined;
    });
  }
  return inFlightDownload;
}

async function downloadBinary(localPath: string): Promise<string> {
  const asset = releaseAssetName();
  if (!asset) {
    throw new Error(
      tr("CloudCostTree has no prebuilt CLI binary for {0}/{1}. Install it manually (see https://github.com/{2}#readme) and set the cloudcosttree.binaryPath setting to its location.", process.platform, process.arch, RELEASES_REPO)
    );
  }

  let tag: string | undefined;
  await vscode.window.withProgress(
    {
      location: vscode.ProgressLocation.Notification,
      title: tr("CloudCostTree: downloading the cloudcosttree CLI (first run only)…"),
    },
    async () => {
      // Looked up before the download (not after, as a best-effort
      // afterthought) so the binary and its checksums.txt both come from
      // this one tag. Still best-effort: undefined falls back to the
      // /latest redirect, and checkForUpdate re-checks on its next pass.
      tag = await fetchLatestReleaseTag().catch(() => undefined);
      const tmpPath = `${localPath}.download`;
      try {
        await downloadVerifiedAsset(tag, asset, tmpPath);
      } catch (err) {
        throw new Error(
          tr("Could not download the cloudcosttree CLI ({0}). Install it manually from https://github.com/{1}/releases and set cloudcosttree.binaryPath, or try again once you have a network connection.", (err as Error).message, RELEASES_REPO)
        );
      }
      if (process.platform !== "win32") {
        await fsp.chmod(tmpPath, 0o755);
      }
      await fsp.rename(tmpPath, localPath);
    }
  );

  await writeUpdateMetadata(localPath, tag);
  cachedResolvedPath = localPath;
  return localPath;
}

// metadataPath returns the small JSON sidecar file resolveBinaryPath/
// checkForUpdate use to remember which release tag localPath was last
// downloaded from, and when it was last checked against GitHub — separate
// from the binary itself so a corrupt/missing metadata file never risks
// touching the (working) binary, and vice versa.
function metadataPath(localPath: string): string {
  return `${localPath}.update-check.json`;
}

interface UpdateMetadata {
  tag?: string;
  lastCheckedAt: number;
}

async function readUpdateMetadata(localPath: string): Promise<UpdateMetadata | undefined> {
  try {
    const raw = await fsp.readFile(metadataPath(localPath), "utf8");
    const parsed = JSON.parse(raw);
    if (typeof parsed.lastCheckedAt === "number") {
      return parsed;
    }
  } catch {
    // Missing or corrupt — treated as "never checked" by the caller.
  }
  return undefined;
}

async function writeUpdateMetadata(localPath: string, tag: string | undefined): Promise<void> {
  const metadata: UpdateMetadata = { tag, lastCheckedAt: Date.now() };
  await fsp.writeFile(metadataPath(localPath), JSON.stringify(metadata)).catch(() => {
    // Best-effort only — worst case, the next call re-checks sooner than
    // UPDATE_CHECK_INTERVAL_MS would otherwise allow, which is harmless.
  });
}

// fetchLatestReleaseTag calls GitHub's REST API (not the /releases/latest
// redirect downloadBinary uses for the asset itself) to read the latest
// release's tag_name as plain JSON.
function fetchLatestReleaseTag(): Promise<string> {
  return new Promise((resolve, reject) => {
    const req = https.get(
      `https://api.github.com/repos/${RELEASES_REPO}/releases/latest`,
      { headers: { "User-Agent": "cloudcosttree-vscode-extension", Accept: "application/vnd.github+json" } },
      (res) => {
        if (res.statusCode !== 200) {
          res.resume();
          reject(new Error(tr("GitHub API returned HTTP {0}", res.statusCode ?? "?")));
          return;
        }
        let body = "";
        res.on("data", (chunk) => (body += chunk));
        res.on("end", () => {
          try {
            const parsed = JSON.parse(body);
            if (typeof parsed.tag_name === "string" && parsed.tag_name) {
              resolve(parsed.tag_name);
            } else {
              reject(new Error(tr("GitHub API response had no tag_name")));
            }
          } catch (err) {
            reject(err);
          }
        });
      }
    );
    req.on("error", reject);
    req.setTimeout(8000, () => req.destroy(new Error(tr("timed out"))));
  });
}

// inFlightUpdateCheck dedups concurrent checkForUpdate calls the same way
// inFlightDownload above dedups concurrent first-time downloads, and for
// the same reason: two commands firing close together (e.g. the "Run Demo"
// welcome toast plus the user immediately clicking Analyze) can both reach
// resolveBinaryPath's case 3 (a binary from a previous session already on
// disk) at nearly the same time. Without this, both calls would run
// runCheckForUpdate concurrently and, if an update is due, both would
// download into the very same "${localPath}.download" temp file at once,
// corrupting it.
let inFlightUpdateCheck: Promise<void> | undefined;

async function checkForUpdate(localPath: string): Promise<void> {
  if (!inFlightUpdateCheck) {
    inFlightUpdateCheck = runCheckForUpdate(localPath).finally(() => {
      inFlightUpdateCheck = undefined;
    });
  }
  return inFlightUpdateCheck;
}

// runCheckForUpdate is resolveBinaryPath case 3's throttled, silent
// self-update check for a binary this extension downloaded itself (never
// applied to a system-installed "cloudcosttree" on PATH — see
// resolveBinaryPath's doc comment). Every failure mode here — offline, API
// rate-limited, corrupt metadata, a mid-download error — falls back to
// leaving the existing local binary exactly as it was and updating nothing,
// so a flaky network never turns "use the CLI" into "CLI is broken"; the
// existing binary, however stale, keeps working until a check actually
// succeeds. Missing metadata (a binary downloaded before this check
// existed, or one whose metadata write failed) is treated as "never
// checked" — due for one now — rather than "up to date", so an extension
// that's been sitting untouched since before this feature shipped still
// gets a chance to pick up the fix it exists to deliver.
async function runCheckForUpdate(localPath: string): Promise<void> {
  const metadata = await readUpdateMetadata(localPath);
  if (metadata && Date.now() - metadata.lastCheckedAt < UPDATE_CHECK_INTERVAL_MS) {
    return;
  }

  let latestTag: string;
  try {
    latestTag = await fetchLatestReleaseTag();
  } catch {
    return; // offline, rate-limited, or GitHub having a bad day — try again next time
  }

  if (metadata?.tag === latestTag) {
    await writeUpdateMetadata(localPath, latestTag); // just refresh lastCheckedAt
    return;
  }

  const asset = releaseAssetName();
  if (!asset) {
    return; // shouldn't happen (a local binary already exists for this platform), but never throw from a background check
  }

  try {
    await vscode.window.withProgress(
      {
        location: vscode.ProgressLocation.Notification,
        title: tr("CloudCostTree: updating the cloudcosttree CLI…"),
      },
      async () => {
        const tmpPath = `${localPath}.download`;
        await downloadVerifiedAsset(latestTag, asset, tmpPath);
        if (process.platform !== "win32") {
          await fsp.chmod(tmpPath, 0o755);
        }
        await fsp.rename(tmpPath, localPath);
      }
    );
    await writeUpdateMetadata(localPath, latestTag);
  } catch {
    // Re-download failed partway (network dropped, disk full, ...): the
    // pre-existing localPath is untouched (download() only ever renames
    // tmpPath over it after a full, successful write), so silently give up
    // and let the still-working old binary serve this and future calls
    // until a later check succeeds. Deliberately doesn't bump
    // lastCheckedAt, so the next call retries immediately instead of
    // waiting out the full throttle window on a failure.
  }
}

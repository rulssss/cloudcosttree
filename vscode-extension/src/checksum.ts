// Pure (no vscode import) SHA-256 verification of a downloaded release
// asset against the release's checksums.txt, so binaryInstaller.ts never
// installs a CLI binary whose bytes don't match what the release workflow
// published. Kept separate from binaryInstaller.ts so it's unit-testable
// without the VS Code API.
import * as crypto from "crypto";
import * as fs from "fs";
import { tr } from "./l10n";

// parseChecksums reads the `sha256sum` output format build-release.sh
// writes ("<64 hex>  <name>", optionally "<64 hex> *<name>" for binary
// mode) into a name → lowercase-hex map. Blank or malformed lines are
// skipped rather than fatal: the only thing that matters is whether the
// one asset being verified has a well-formed entry.
export function parseChecksums(text: string): Map<string, string> {
  const sums = new Map<string, string>();
  for (const rawLine of text.split(/\r?\n/)) {
    const match = /^([0-9a-fA-F]{64}) [ *](.+)$/.exec(rawLine.trim());
    if (match) {
      sums.set(match[2].trim(), match[1].toLowerCase());
    }
  }
  return sums;
}

export function sha256OfFile(filePath: string): Promise<string> {
  return new Promise((resolve, reject) => {
    const hash = crypto.createHash("sha256");
    const stream = fs.createReadStream(filePath);
    stream.on("error", reject);
    stream.on("data", (chunk) => hash.update(chunk));
    stream.on("end", () => resolve(hash.digest("hex")));
  });
}

// verifyAssetChecksum throws unless filePath's SHA-256 matches assetName's
// entry in checksumsText. A missing entry is a failure too, never a pass:
// an unverifiable download is treated exactly like a tampered one.
export async function verifyAssetChecksum(filePath: string, assetName: string, checksumsText: string): Promise<void> {
  const expected = parseChecksums(checksumsText).get(assetName);
  if (!expected) {
    throw new Error(tr("checksums.txt has no entry for {0}", assetName));
  }
  const actual = await sha256OfFile(filePath);
  if (actual !== expected) {
    throw new Error(tr("checksum mismatch for {0}: expected {1}, got {2}", assetName, expected, actual));
  }
}

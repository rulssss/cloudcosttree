import * as crypto from "crypto";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { parseChecksums, sha256OfFile, verifyAssetChecksum } from "../src/checksum";

const HASH_A = "a".repeat(64);
const HASH_B = "B".repeat(64);

describe("parseChecksums", () => {
  it("reads sha256sum text and binary mode lines, lowercasing the hash", () => {
    const sums = parseChecksums(`${HASH_A}  cloudcosttree-linux-amd64\n${HASH_B} *cloudcosttree-windows-amd64.exe\n`);
    expect(sums.get("cloudcosttree-linux-amd64")).toBe(HASH_A);
    expect(sums.get("cloudcosttree-windows-amd64.exe")).toBe("b".repeat(64));
  });

  it("tolerates CRLF, blank and malformed lines", () => {
    const sums = parseChecksums(`\r\nnot a checksum line\r\n${"c".repeat(63)}  short-hash\r\n${HASH_A}  prices.json\r\n`);
    expect([...sums.keys()]).toEqual(["prices.json"]);
  });
});

describe("verifyAssetChecksum", () => {
  let dir: string;
  let file: string;
  const content = "fake cloudcosttree binary bytes";
  const realHash = crypto.createHash("sha256").update(content).digest("hex");

  beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "cct-checksum-"));
    file = path.join(dir, "cloudcosttree.download");
    fs.writeFileSync(file, content);
  });

  afterEach(() => {
    fs.rmSync(dir, { recursive: true, force: true });
  });

  it("hashes the file like sha256sum", async () => {
    expect(await sha256OfFile(file)).toBe(realHash);
  });

  it("passes when the asset's entry matches", async () => {
    await expect(
      verifyAssetChecksum(file, "cloudcosttree-darwin-arm64", `${HASH_A}  prices.json\n${realHash}  cloudcosttree-darwin-arm64\n`)
    ).resolves.toBeUndefined();
  });

  it("fails on a mismatched hash", async () => {
    await expect(verifyAssetChecksum(file, "cloudcosttree-darwin-arm64", `${HASH_A}  cloudcosttree-darwin-arm64\n`)).rejects.toThrow(
      /checksum mismatch/
    );
  });

  it("fails when the asset has no entry, instead of silently passing", async () => {
    await expect(verifyAssetChecksum(file, "cloudcosttree-darwin-arm64", `${realHash}  cloudcosttree-linux-amd64\n`)).rejects.toThrow(
      /no entry/
    );
  });
});

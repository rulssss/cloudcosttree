// isPathInsideDir is the pure logic behind analysisCache.ts's directory-
// keyed lookup fallback (see that file's get()) -- kept free of any
// "vscode" import, the same way jsonUtil.ts/costLensMatching.ts are, so
// it's testable under plain vitest with no extension host.
import * as path from "path";
import { describe, expect, it } from "vitest";
import { isPathInsideDir } from "../src/pathContainment";

describe("isPathInsideDir", () => {
  it("is true for a file directly inside the directory", () => {
    expect(isPathInsideDir("/tmp/module", "/tmp/module/main.tf")).toBe(true);
  });

  it("is true for a file nested several levels deep", () => {
    expect(isPathInsideDir("/tmp/module", "/tmp/module/nested/deep/main.tf")).toBe(true);
  });

  it("is false for the exact same path (not 'inside', an exact match)", () => {
    expect(isPathInsideDir("/tmp/module", "/tmp/module")).toBe(false);
  });

  it("is false for a sibling directory that merely shares a string prefix", () => {
    // The real bug a naive startsWith(dirPath) check would have: "module"
    // is a string-prefix of "module-old" with no separator boundary
    // between them, even though it's a completely unrelated directory.
    expect(isPathInsideDir("/tmp/module", "/tmp/module-old/main.tf")).toBe(false);
  });

  it("is false for a parent directory of dirPath", () => {
    expect(isPathInsideDir("/tmp/module", "/tmp")).toBe(false);
  });

  it("is false for a completely unrelated path", () => {
    expect(isPathInsideDir("/tmp/module", "/var/log/main.tf")).toBe(false);
  });

  it("is false for a path that climbs back out via '..'", () => {
    expect(isPathInsideDir("/tmp/module", "/tmp/module/../other/main.tf")).toBe(false);
  });

  it("is unaffected by a trailing separator on dirPath", () => {
    expect(isPathInsideDir(`/tmp/module${path.sep}`, "/tmp/module/main.tf")).toBe(true);
  });
});

// Pulled out of analysisCache.ts so it's unit-testable directly -- that
// file imports "vscode" (for its EventEmitter), which only resolves inside
// the extension host, not a plain vitest run. Same split as
// costLensMatching.ts/costLensProvider.ts.
import * as path from "path";

// True when filePath resolves to somewhere underneath dirPath -- used by
// analysisCache.ts's get() to find a directory-keyed cache entry (a
// Terragrunt unit or multi-file Terraform module analyzed via
// "CloudCostTree: Analyze" on a folder, see extension.ts's
// resolveTargetPath) that a given file lives inside.
//
// path.relative is the only reliable cross-platform way to ask this: a
// plain filePath.startsWith(dirPath) check is wrong two different ways --
// "/foo/bar-baz" incorrectly "starts with" "/foo/bar" with no separator
// boundary between them, and it's fooled by differently-normalized inputs
// (a trailing slash, "./" segments, "..") that path.relative resolves
// correctly but a raw string prefix comparison would not.
export function isPathInsideDir(dirPath: string, filePath: string): boolean {
  const rel = path.relative(dirPath, filePath);
  // "" means dirPath and filePath are the same path -- that's an exact
  // match, not "inside" (callers that also want exact-match should check
  // that separately; analysisCache.ts's get() already does, before ever
  // calling this). A rel starting with ".." means filePath climbed back
  // out of dirPath. An absolute rel means the two paths don't even share a
  // root (e.g. different drive letters on Windows).
  return rel !== "" && rel !== ".." && !rel.startsWith(`..${path.sep}`) && !path.isAbsolute(rel);
}

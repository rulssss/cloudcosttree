import * as vscode from "vscode";
import { isPathInsideDir } from "./pathContainment";
import { AnalysisResult } from "./types";

// The last real `cloudcosttree analyze` result per file, kept purely in
// memory (never written to disk, matches this extension's own Privacy
// posture). CostTreePanel.runAnalysis() writes here after a successful
// run; CostLensProvider reads from here instead of ever invoking the CLI
// itself -- see costLensProvider.ts's own file comment for why.
const results = new Map<string, AnalysisResult>();

const emitter = new vscode.EventEmitter<string>();
export const onDidUpdate = emitter.event;

export function set(filePath: string, result: AnalysisResult): void {
  results.set(filePath, result);
  emitter.fire(filePath);
}

// get() checks for an exact key match first (a file analyzed directly --
// unchanged from before), then falls back to checking whether filePath
// falls inside any directory-keyed entry (set() was called with a folder
// path -- see panel.ts's runAnalysis, which keys on this.filePath, and
// that can be a directory: extension.ts's resolveTargetPath allows
// "CloudCostTree: Analyze" on a Terragrunt unit or multi-file Terraform
// module, not just a single supported-extension file). Without this
// fallback, costLensProvider.ts's per-open-file lookup (document.uri.fsPath)
// never matches a directory key, so CodeLens shows its placeholder forever
// for any file inside a folder that was analyzed as a whole, even with a
// perfectly good result already cached for it.
export function get(filePath: string): AnalysisResult | undefined {
  const exact = results.get(filePath);
  if (exact) return exact;
  for (const [key, result] of results) {
    if (isPathInsideDir(key, filePath)) return result;
  }
  return undefined;
}

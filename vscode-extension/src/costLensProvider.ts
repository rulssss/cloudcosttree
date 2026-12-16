import * as vscode from "vscode";
import * as analysisCache from "./analysisCache";
import { matchCostLabel, parseResourceBlocks } from "./costLensMatching";

// Inline "💰 $X/mo" lens above each `resource "type" "name" {` block in a
// .tf file -- the same information the panel already shows, just visible
// without opening it.
//
// Deliberately never calls the CLI itself: a .tf analyze shells out to a
// real `terraform plan`, which can be slow and touches the backend/state,
// so running it automatically on file-open (or on every keystroke) would
// contradict this project's "nothing happens without being asked" posture
// -- the same reasoning behind the demo welcome toast being a button, not
// automatic. Instead this only ever displays whatever the last *explicit*
// Analyze/Refresh already produced (see analysisCache.ts, written to by
// panel.ts's runAnalysis()); before that, each block shows a cheap
// placeholder that itself triggers a real analysis when clicked (it's
// bound to the existing cloudcosttree.analyzeFile command).
export class CostLensProvider implements vscode.CodeLensProvider {
  private readonly _onDidChangeCodeLenses = new vscode.EventEmitter<void>();
  readonly onDidChangeCodeLenses = this._onDidChangeCodeLenses.event;

  constructor() {
    analysisCache.onDidUpdate(() => this._onDidChangeCodeLenses.fire());
  }

  provideCodeLenses(document: vscode.TextDocument): vscode.CodeLens[] {
    if (!/\.tf$/i.test(document.fileName) && !document.fileName.endsWith(".tofu")) return [];

    const result = analysisCache.get(document.uri.fsPath);
    const blocks = parseResourceBlocks(document.getText());

    return blocks.map((block) => {
      const range = document.lineAt(block.line).range;
      return new vscode.CodeLens(range, {
        title: matchCostLabel(block.terraformType, block.terraformName, result),
        command: "cloudcosttree.analyzeFile",
        arguments: [document.uri],
      });
    });
  }
}

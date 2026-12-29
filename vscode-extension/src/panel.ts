// Owns the CloudCostTree analysis WebviewPanel: message passing with the
// webview (media/main.ts), and every action that needs Node/VS Code APIs
// the webview itself can't reach (spawning the CLI, file save dialogs).
import * as fs from "fs";
import * as path from "path";
import * as vscode from "vscode";
import * as analysisCache from "./analysisCache";
import {
  analyzeFile,
  compareFiles,
  compareSnapshots,
  exportReport as cliExportReport,
  exportReportScenario,
  generateIAMPolicy,
  generateWriteback,
  generateWritebackScenario,
  isFlowLogsEnabled,
  isReconcileEnabled,
  isUsageAwareEnabled,
  listInstanceTypes,
  listSnapshots,
  RequiresProError,
  runOrgReport,
  runScenario,
  runWhatIf,
  saveSnapshot,
  writeOrgReportSite,
  saveOrgReport,
} from "./cliRunner";
import {
  cctBaseName,
  cliErrorForDisplay,
  extractNotices,
  historySnapshotName,
  isSnapshotCollisionError,
  mergeOptimizeRound,
  nextAvailableSnapshotName,
  orgReportDownloadName,
  orgSaveFormat,
  parseOrgReportFile,
  pickAvailableDirName,
  upsertScenarioEntry,
} from "./jsonUtil";
import { cliLanguage, tr } from "./l10n";
import { track } from "./telemetry";
import {
  analyzeProps,
  classifyError,
  compareProps,
  fileKind,
  flagKeys,
  iamProps,
  orgReportProps,
  whatIfProps,
} from "./telemetryEvents";
import { AnalysisResult, ComparisonResult, HistoryCompareResult, InstanceTypesResult, OrgReport, ScenarioEntry, WhatIfFlag, WhatIfResult } from "./types";

// Where "Get Roots" sends a Free user from a Roots-only result.
const ROOTS_URL = "https://cloudcosttree.com/roots";
import { fieldsFor } from "./whatIf";

type InboundMessage =
  | { type: "ready" }
  | { type: "whatIf"; flags: WhatIfFlag[]; target?: string }
  | { type: "resetWhatIf" }
  | { type: "getWhatIfFields"; resourceType: string }
  // Opened from a "searchable-select" field's button (see whatIf.ts's
  // WhatIfFieldKind) — field is the WhatIfFieldDef.key ("instance-type" or
  // "instance-class") this picker's result should be written back into;
  // only one what-if form is ever on screen at once (state.selectedPath is
  // a single value — see media/main.ts), so field alone is enough to
  // correlate the reply, no request id needed.
  | { type: "openInstanceTypePicker"; field: string; catalog: "ec2" | "rds" }
  | { type: "exportReport"; format: "md" | "html" }
  | { type: "exportPng"; dataUrl: string }
  | { type: "generateFile" }
  | { type: "generateIAMPolicy" }
  // Organization report view only: write the static HTML site next to the
  // org file and open it in the browser.
  | { type: "openOrgReportHtml" }
  | { type: "saveOrgReport" }
  // No payload: the extension host prompts for the snapshot name itself
  // (pre-filled via historySnapshotName, editable) and asks whether to
  // include real usage data, both via native dialogs — nothing for the
  // webview to supply up front.
  | { type: "saveSnapshot" }
  // No payload: stages *the* single-resource change currently being
  // previewed (this.lastWhatIf) — the toolbar only offers this button
  // when that's actually what's being shown (see isScenarioResult below).
  | { type: "addToScenario" }
  | { type: "removeFromScenario"; index: number }
  | { type: "clearScenario" }
  | { type: "runScenario" }
  // "⚡ Optimize": the webview already built entries client-side from
  // state.analysis.finops.recommendations' target/flags/remove fields (see
  // main.ts's buildOptimizeEntries) — this bulk-replaces the staged
  // scenario (not an upsert-merge like addToScenario, since Optimize's
  // checklist is a fresh selection each time it's applied, not additive to
  // whatever was staged before) and immediately runs it.
  | { type: "applyOptimize"; entries: ScenarioEntry[] };

type OutboundMessage =
  | { type: "analysis"; data: AnalysisResult; filePath: string; usageNotices: string[] }
  | { type: "whatIfResult"; data: WhatIfResult; isScenario: boolean }
  | { type: "whatIfFields"; resourceType: string; fields: ReturnType<typeof fieldsFor> }
  // value is undefined when the user cancelled the QuickPick (Escape/click
  // away) — main.ts leaves the field's stored value untouched in that case,
  // the same "no-op" semantics every other cancel path in this webview has.
  | { type: "instanceTypePicked"; field: string; value: string | undefined }
  | { type: "comparison"; data: ComparisonResult; baselinePath: string; currentPath: string; usageNotices: string[] }
  | { type: "historyComparison"; data: HistoryCompareResult }
  // savedFile: the report came from a saved org-report.json, not a CLI run.
  | { type: "orgReport"; data: OrgReport; savedFile?: string }
  | { type: "error"; message: string }
  | { type: "loading"; loading: boolean; withUsage?: boolean }
  | { type: "scenarioUpdated"; scenario: ScenarioEntry[] };

/**
 * Generates the least-privilege IAM policy for filePath and opens it.
 * Shared by CostTreePanel's toolbar button (handleGenerateIAMPolicy below)
 * and the standalone "CloudCostTree: Generate IAM Policy" command
 * (extension.ts) — this doesn't need a cost analysis to exist at all, so
 * it shouldn't require opening that panel first.
 *
 * No save dialog — same "always lands next to the input" convention
 * handleGenerateFile uses (see its own comment). A fixed name means
 * clicking again just refreshes the same file in place, which is the
 * right behavior for "give me the current policy" — unlike Generate
 * File's writeback, there's no whole simulated project tree here that a
 * repeat run could clobber, so no cctBaseName/pickAvailableDirName
 * numbering is needed either.
 */
export async function generateIAMPolicyFor(filePath: string): Promise<void> {
  const base = path.basename(filePath, path.extname(filePath));
  const outPath = path.join(path.dirname(filePath), `${base}_cct-iam-policy.json`);
  const iamConfig = vscode.workspace.getConfiguration("cloudcosttree");
  const started = Date.now();

  try {
    const { reviewPath, scopeNotesPath } = await generateIAMPolicy(filePath, outPath);
    track(
      "iam_policy",
      iamProps({
        outcome: "success",
        durationMs: Date.now() - started,
        accountIdSet: !!iamConfig.get<string>("iamAccountId")?.trim(),
        regionSet: !!iamConfig.get<string>("iamRegion")?.trim(),
        hasPrivescReview: !!reviewPath,
        hasScopeNotes: !!scopeNotesPath,
      })
    );
    void vscode.window.showInformationMessage(tr("CloudCostTree: wrote IAM policy to {0}", outPath));
    const doc = await vscode.workspace.openTextDocument(vscode.Uri.file(outPath));
    await vscode.window.showTextDocument(doc, { preview: false });

    // Some Resource entries couldn't be scoped to a full per-instance ARN —
    // an identifier AWS only assigns on create, a computed value, or an
    // unconfirmed ARN format. The CLI wrote the per-resource reasons to a
    // sibling file; surface it so the user knows the policy isn't as tight
    // as it could be and that regenerating from a deployed terraform.tfstate
    // / Pulumi export resolves the knowable ones. (Info, not warning: unlike
    // the privesc review this is a precision note, not a security caveat.)
    if (scopeNotesPath) {
      const open = tr("Open scope notes");
      void vscode.window
        .showInformationMessage(
          tr('CloudCostTree: some Resource ARNs in this policy are scoped to the resource type only or left "*" — see the notes for why, and how deploying first tightens them.'),
          open
        )
        .then((choice) => {
          if (choice === open) {
            void vscode.workspace
              .openTextDocument(vscode.Uri.file(scopeNotesPath))
              .then((notesDoc) => vscode.window.showTextDocument(notesDoc, { preview: false, viewColumn: vscode.ViewColumn.Beside }));
          }
        });
    }

    // A non-empty review means the policy's action set enables a documented
    // privilege-escalation technique (iam:PassRole to compute, direct
    // principal mutation, ...). It's expected for a deployer that manages
    // IAM, but the user should attach it knowing that — so warn, and offer
    // to open the review the CLI wrote next to the policy.
    if (reviewPath) {
      const open = tr("Open review");
      void vscode.window
        .showWarningMessage(
          tr("CloudCostTree: this IAM policy grants actions that enable privilege escalation — review before attaching it."),
          open
        )
        .then((choice) => {
          if (choice === open) {
            void vscode.workspace
              .openTextDocument(vscode.Uri.file(reviewPath))
              .then((reviewDoc) => vscode.window.showTextDocument(reviewDoc, { preview: false, viewColumn: vscode.ViewColumn.Beside }));
          }
        });
    }
  } catch (err) {
    track(
      "iam_policy",
      iamProps({
        outcome: "error",
        errorKind: classifyError(err),
        durationMs: Date.now() - started,
        accountIdSet: !!iamConfig.get<string>("iamAccountId")?.trim(),
        regionSet: !!iamConfig.get<string>("iamRegion")?.trim(),
      })
    );
    void vscode.window.showErrorMessage(tr("CloudCostTree IAM policy generation failed: {0}", errorMessage(err)));
  }
}

export class CostTreePanel {
  public static currentPanel: CostTreePanel | undefined;

  private readonly panel: vscode.WebviewPanel;
  private readonly extensionUri: vscode.Uri;
  private filePath: string;
  private baselinePath: string | undefined;
  // Set only by createOrShowHistoryComparison — two saved-snapshot names
  // (plus an optional --group-by-tag key) rather than a live file/baseline
  // pair. Takes precedence over baselinePath in runCurrentMode: unlike
  // file-based analysis/comparison, there's no on-disk source for this mode
  // to fall back to, so filePath/baselinePath are left at whatever
  // placeholder createOrShowHistoryComparison passed in and are never read
  // in this mode.
  private historyCompare: { nameA: string; nameB: string; groupByTag?: string } | undefined;
  // Set only by createOrShowOrgReport: the cloudcosttree-org.yaml this panel
  // shows the organization report of. Takes precedence over every other
  // mode in runCurrentMode, like historyCompare.
  private orgFile: string | undefined;
  // Set only by createOrShowOrgReportFile: a saved org-report.json (e.g. the
  // weekly workflow's artifact) shown as is, with its trend and drift.
  private orgJsonFile: string | undefined;
  // The last org report shown, for "Save HTML report…"'s default file name.
  private lastOrgReport: OrgReport | undefined;
  // Guards against overlapping CLI invocations against the same file (e.g.
  // clicking "Refresh" again before the previous run finished): for
  // Terraform sources every run shells out to its own `terraform plan`,
  // which takes a lock on the local state file, so a second concurrent run
  // fails with "Error acquiring the state lock" instead of just being
  // redundant.
  private busy = false;
  // Set when the panel was pointed at something else while busy; see
  // runOrQueue.
  private pendingModeRun = false;
  private disposables: vscode.Disposable[] = [];
  // The flags/target of the most recently run what-if simulation — "Generate
  // File" re-invokes the CLI with these same flags plus --write-changes,
  // rather than requiring the webview to resend them. Cleared whenever
  // there's no active simulation to act on (runAnalysis/"resetWhatIf").
  private lastWhatIf: { flags: WhatIfFlag[]; target?: string } | undefined;
  // Staged multi-resource changes ("Add to Scenario" in the webview) and
  // the most recently *run* one — kept separate from the staged list the
  // same way lastWhatIf is separate from the live what-if form, and
  // separate from lastWhatIf itself: "Generate File" always acts on
  // whichever of the two flows (single or scenario) actually ran last.
  private scenario: ScenarioEntry[] = [];
  private lastScenario: ScenarioEntry[] | undefined;
  // Cached for this panel's lifetime (see openInstanceTypePicker) — a local
  // price catalog read is cheap, but there's no reason to shell out to the
  // CLI again on every picker click within the same session.
  private instanceTypesCache: InstanceTypesResult | undefined;

  static async createOrShow(extensionUri: vscode.Uri, filePath: string): Promise<void> {
    const column = vscode.window.activeTextEditor?.viewColumn;

    if (CostTreePanel.currentPanel) {
      CostTreePanel.currentPanel.panel.reveal(column);
      await CostTreePanel.currentPanel.setFile(filePath);
      return;
    }

    const panel = vscode.window.createWebviewPanel("cloudcosttree.analysis", "CloudCostTree", column ?? vscode.ViewColumn.One, {
      enableScripts: true,
      retainContextWhenHidden: true,
      localResourceRoots: [vscode.Uri.joinPath(extensionUri, "media")],
    });

    CostTreePanel.currentPanel = new CostTreePanel(panel, extensionUri, filePath);
  }

  static async createOrShowComparison(extensionUri: vscode.Uri, baselinePath: string, currentPath: string): Promise<void> {
    const column = vscode.window.activeTextEditor?.viewColumn;

    if (CostTreePanel.currentPanel) {
      CostTreePanel.currentPanel.panel.reveal(column);
      await CostTreePanel.currentPanel.setComparison(baselinePath, currentPath);
      return;
    }

    const panel = vscode.window.createWebviewPanel("cloudcosttree.analysis", "CloudCostTree", column ?? vscode.ViewColumn.One, {
      enableScripts: true,
      retainContextWhenHidden: true,
      localResourceRoots: [vscode.Uri.joinPath(extensionUri, "media")],
    });

    CostTreePanel.currentPanel = new CostTreePanel(panel, extensionUri, currentPath, baselinePath);
  }

  // Snapshot-vs-snapshot compare (cloudcosttree.compareSnapshots) has no
  // live file/baseline pair backing it — nameA/nameB/groupByTag are enough
  // to re-run `history compare` from scratch (see runHistoryComparison), so
  // this never touches this.filePath/this.baselinePath.
  static async createOrShowHistoryComparison(
    extensionUri: vscode.Uri,
    historyCompare: { nameA: string; nameB: string; groupByTag?: string }
  ): Promise<void> {
    const column = vscode.window.activeTextEditor?.viewColumn;

    if (CostTreePanel.currentPanel) {
      CostTreePanel.currentPanel.panel.reveal(column);
      await CostTreePanel.currentPanel.setHistoryComparison(historyCompare);
      return;
    }

    const panel = vscode.window.createWebviewPanel("cloudcosttree.analysis", "CloudCostTree", column ?? vscode.ViewColumn.One, {
      enableScripts: true,
      retainContextWhenHidden: true,
      localResourceRoots: [vscode.Uri.joinPath(extensionUri, "media")],
    });

    // filePath is a placeholder here: this mode never calls analyzeFile/
    // compareFiles/saveSnapshot, the only things that ever read it.
    CostTreePanel.currentPanel = new CostTreePanel(panel, extensionUri, historyCompare.nameB, undefined, historyCompare);
  }

  // Organization report (cloudcosttree.orgReport): `org report <orgFile>
  // --export json:-` (CloudCostTree Roots), re-run on Refresh.
  static async createOrShowOrgReport(extensionUri: vscode.Uri, orgFile: string): Promise<void> {
    const column = vscode.window.activeTextEditor?.viewColumn;

    if (CostTreePanel.currentPanel) {
      CostTreePanel.currentPanel.panel.reveal(column);
      await CostTreePanel.currentPanel.setOrgReport(orgFile);
      return;
    }

    const panel = vscode.window.createWebviewPanel("cloudcosttree.analysis", "CloudCostTree", column ?? vscode.ViewColumn.One, {
      enableScripts: true,
      retainContextWhenHidden: true,
      localResourceRoots: [vscode.Uri.joinPath(extensionUri, "media")],
    });

    // filePath is a placeholder: this mode never analyzes a file. orgFile
    // is set before the webview's "ready" message can arrive (it's async),
    // so its first runCurrentMode already runs the org report.
    const created = new CostTreePanel(panel, extensionUri, orgFile);
    created.orgFile = orgFile;
    created.panel.title = orgReportTitle(orgFile);
    CostTreePanel.currentPanel = created;
  }

  // A saved org-report.json (cloudcosttree.openOrgReportFile): read and
  // shown as is, re-read on Refresh. Nothing is estimated and no AWS call
  // is made; the trend and drift are whatever the run that wrote it had.
  static async createOrShowOrgReportFile(extensionUri: vscode.Uri, jsonFile: string): Promise<void> {
    const column = vscode.window.activeTextEditor?.viewColumn;

    if (CostTreePanel.currentPanel) {
      CostTreePanel.currentPanel.panel.reveal(column);
      await CostTreePanel.currentPanel.setOrgReportFile(jsonFile);
      return;
    }

    const panel = vscode.window.createWebviewPanel("cloudcosttree.analysis", "CloudCostTree", column ?? vscode.ViewColumn.One, {
      enableScripts: true,
      retainContextWhenHidden: true,
      localResourceRoots: [vscode.Uri.joinPath(extensionUri, "media")],
    });
    const created = new CostTreePanel(panel, extensionUri, jsonFile);
    created.orgJsonFile = jsonFile;
    created.panel.title = orgReportFileTitle(jsonFile);
    CostTreePanel.currentPanel = created;
  }

  private constructor(
    panel: vscode.WebviewPanel,
    extensionUri: vscode.Uri,
    filePath: string,
    baselinePath?: string,
    historyCompare?: { nameA: string; nameB: string; groupByTag?: string }
  ) {
    this.panel = panel;
    this.extensionUri = extensionUri;
    this.filePath = filePath;
    this.baselinePath = baselinePath;
    this.historyCompare = historyCompare;

    this.panel.title = historyCompare
      ? tr("CloudCostTree: History {0}", `${historyCompare.nameA} → ${historyCompare.nameB}`)
      : baselinePath
        ? tr("CloudCostTree: Compare {0}", comparisonTitle(baselinePath, filePath))
        : `CloudCostTree: ${path.basename(filePath)}`;
    this.panel.webview.html = this.buildHtml();
    this.panel.onDidDispose(() => this.dispose(), null, this.disposables);
    this.panel.webview.onDidReceiveMessage((message: InboundMessage) => this.handleMessage(message), null, this.disposables);
  }

  async refresh(): Promise<void> {
    await this.runCurrentMode();
  }

  private async setFile(filePath: string): Promise<void> {
    this.orgJsonFile = undefined;
    this.filePath = filePath;
    this.baselinePath = undefined;
    this.historyCompare = undefined;
    this.orgFile = undefined;
    this.panel.title = `CloudCostTree: ${path.basename(filePath)}`;
    await this.runOrQueue();
  }

  private async setComparison(baselinePath: string, currentPath: string): Promise<void> {
    this.orgJsonFile = undefined;
    this.filePath = currentPath;
    this.baselinePath = baselinePath;
    this.historyCompare = undefined;
    this.orgFile = undefined;
    this.panel.title = tr("CloudCostTree: Compare {0}", comparisonTitle(baselinePath, currentPath));
    await this.runOrQueue();
  }

  private async setHistoryComparison(historyCompare: { nameA: string; nameB: string; groupByTag?: string }): Promise<void> {
    this.orgJsonFile = undefined;
    this.baselinePath = undefined;
    this.orgFile = undefined;
    this.historyCompare = historyCompare;
    this.panel.title = tr("CloudCostTree: History {0}", `${historyCompare.nameA} → ${historyCompare.nameB}`);
    await this.runOrQueue();
  }

  private async setOrgReport(orgFile: string): Promise<void> {
    this.baselinePath = undefined;
    this.historyCompare = undefined;
    this.orgFile = orgFile;
    this.orgJsonFile = undefined;
    this.panel.title = orgReportTitle(orgFile);
    await this.runOrQueue();
  }

  private async setOrgReportFile(jsonFile: string): Promise<void> {
    this.baselinePath = undefined;
    this.historyCompare = undefined;
    this.orgFile = undefined;
    this.orgJsonFile = jsonFile;
    this.panel.title = orgReportFileTitle(jsonFile);
    await this.runOrQueue();
  }

  // A new file/comparison/org report asked for while a run is still going
  // (an org report can take minutes) runs as soon as that run ends, instead
  // of being dropped; the panel's title already shows the new one.
  private async runOrQueue(): Promise<void> {
    if (this.busy) {
      this.pendingModeRun = true;
      return;
    }
    await this.runCurrentMode();
  }

  // Ends a run: frees the panel and starts a mode switch that came in
  // during it, if any.
  private release(): void {
    this.busy = false;
    if (this.pendingModeRun) {
      this.pendingModeRun = false;
      void this.runCurrentMode();
    }
  }

  private post(message: OutboundMessage): void {
    void this.panel.webview.postMessage(message);
  }

  private async runCurrentMode(): Promise<void> {
    if (this.orgJsonFile) {
      await this.showOrgReportFile();
    } else if (this.orgFile) {
      await this.runOrgReportMode();
    } else if (this.historyCompare) {
      await this.runHistoryComparison();
    } else if (this.baselinePath) {
      await this.runComparison();
    } else {
      await this.runAnalysis();
    }
  }

  private async handleMessage(message: InboundMessage): Promise<void> {
    switch (message.type) {
      case "ready":
        await this.runCurrentMode();
        return;
      case "whatIf":
        await this.runWhatIfSimulation(message.flags, message.target);
        return;
      case "resetWhatIf":
        await this.runAnalysis();
        return;
      case "getWhatIfFields":
        this.post({ type: "whatIfFields", resourceType: message.resourceType, fields: fieldsFor(message.resourceType) });
        return;
      case "openInstanceTypePicker":
        await this.handleOpenInstanceTypePicker(message.field, message.catalog);
        return;
      case "exportReport":
        await this.handleExportReport(message.format);
        return;
      case "exportPng":
        await this.handleExportPng(message.dataUrl);
        return;
      case "generateFile":
        await this.handleGenerateFile();
        return;
      case "generateIAMPolicy":
        await this.handleGenerateIAMPolicy();
        return;
      case "saveOrgReport":
        await this.handleSaveOrgReport();
        return;
      case "openOrgReportHtml":
        await this.handleOpenOrgReportHtml();
        return;
      case "saveSnapshot":
        await this.handleSaveSnapshot();
        return;
      case "addToScenario":
        if (!this.lastWhatIf) return; // toolbar only offers this while a single-resource preview is showing
        this.scenario = upsertScenarioEntry(this.scenario, this.lastWhatIf.target ?? "", this.lastWhatIf.flags);
        this.post({ type: "scenarioUpdated", scenario: this.scenario });
        return;
      case "removeFromScenario":
        this.scenario.splice(message.index, 1);
        this.post({ type: "scenarioUpdated", scenario: this.scenario });
        return;
      case "clearScenario":
        this.scenario = [];
        this.post({ type: "scenarioUpdated", scenario: this.scenario });
        return;
      case "runScenario":
        await this.runScenarioSimulation();
        return;
      case "applyOptimize":
        // See jsonUtil.ts's mergeOptimizeRound for why this can't be a
        // wholesale per-target overwrite: Optimize can run again on top of
        // an already-applied scenario, and a later round restaging a
        // target already staged is often a DIFFERENT attribute fix, not a
        // revision of the same one.
        if (message.entries.length === 0) return;
        // Unlike every other case here, this one mutates this.scenario
        // itself (via mergeOptimizeRound) BEFORE handing off to
        // runScenarioSimulation -- which has its own `if (this.busy)
        // return;` guard, same idiom as runAnalysis/runWhatIfSimulation/
        // runComparison (see the "busy" field's doc comment: Terraform
        // sources take a real state lock per run, so overlapping runs
        // aren't just redundant, they fail). If a whatIf/scenario run is
        // already in flight when "Apply Selected" is clicked, letting the
        // merge happen anyway and relying on that inner guard would merge
        // message.entries into this.scenario right away but then silently
        // no-op the actual run -- the webview never hears back, yet
        // this.scenario now holds the merge, ready to surprise whichever
        // scenario action happens to run next. Guard here too, before the
        // mutation, so a busy hit is a clean no-op with a visible message
        // instead of silent state corruption.
        if (this.busy) {
          this.post({ type: "error", message: tr("CloudCostTree: still running the previous analysis — try again once it finishes.") });
          return;
        }
        this.scenario = mergeOptimizeRound(this.scenario, message.entries);
        await this.runScenarioSimulation();
        return;
    }
  }

  // targetFileKind classifies this.filePath for telemetry off its extension
  // alone (or "directory" for a Terragrunt/Atmos root) — never its contents.
  private targetFileKind(): string {
    let isDir = false;
    try {
      isDir = fs.statSync(this.filePath).isDirectory();
    } catch {
      // Unreadable/gone: treat as a file, the common case.
    }
    return fileKind(this.filePath, isDir);
  }

  private async runAnalysis(): Promise<void> {
    if (this.busy) return;
    this.busy = true;
    this.lastWhatIf = undefined;
    this.lastScenario = undefined;
    this.scenario = [];
    const withUsage = isUsageAwareEnabled();
    const reconcile = isReconcileEnabled();
    const flowLogs = isFlowLogsEnabled();
    const started = Date.now();
    this.post({ type: "loading", loading: true, withUsage });
    try {
      const { result, usageNotices } = await analyzeFile(this.filePath, withUsage, reconcile, flowLogs);
      analysisCache.set(this.filePath, result);
      this.post({ type: "analysis", data: result, filePath: this.filePath, usageNotices });
      track(
        "analyze",
        analyzeProps({
          outcome: "success",
          durationMs: Date.now() - started,
          withUsage,
          reconcile,
          flowLogs,
          fileKind: this.targetFileKind(),
          provider: result.provider,
          tier: result.tier,
          totalResources: result.total_resources,
          billableResources: result.billable_resources,
          hasFinops: !!result.finops,
          hasReconciliation: !!result.reconciliation,
          hasCommitmentCoverage: !!result.commitment_coverage,
          hasMeasuredDataTransfer: !!result.measured_data_transfer,
          hasPolicyViolations: (result.policy_violations?.length ?? 0) > 0,
        })
      );
    } catch (err) {
      this.post({ type: "error", message: errorMessage(err) });
      track(
        "analyze",
        analyzeProps({
          outcome: "error",
          errorKind: classifyError(err),
          durationMs: Date.now() - started,
          withUsage,
          reconcile,
          flowLogs,
          fileKind: this.targetFileKind(),
        })
      );
    } finally {
      this.post({ type: "loading", loading: false });
      this.release();
    }
  }

  private async runWhatIfSimulation(flags: WhatIfFlag[], target?: string): Promise<void> {
    if (this.busy) return;
    this.busy = true;
    this.lastWhatIf = { flags, target };
    this.lastScenario = undefined;
    const started = Date.now();
    this.post({ type: "loading", loading: true });
    try {
      const data = await runWhatIf(this.filePath, flags, target);
      this.post({ type: "whatIfResult", data, isScenario: false });
      track(
        "what_if",
        whatIfProps({
          outcome: "success",
          durationMs: Date.now() - started,
          mode: "single",
          flagKeys: flagKeys(flags),
          flagCount: flags.length,
          tier: data.tier,
          someNotAvailable: !!data.some_not_available,
        })
      );
    } catch (err) {
      this.post({ type: "error", message: errorMessage(err) });
      track(
        "what_if",
        whatIfProps({
          outcome: "error",
          errorKind: classifyError(err),
          durationMs: Date.now() - started,
          mode: "single",
          flagKeys: flagKeys(flags),
          flagCount: flags.length,
        })
      );
    } finally {
      this.post({ type: "loading", loading: false });
      this.release();
    }
  }

  private async runScenarioSimulation(): Promise<void> {
    if (this.busy || this.scenario.length === 0) return;
    this.busy = true;
    this.lastScenario = this.scenario.slice();
    this.lastWhatIf = undefined;
    const started = Date.now();
    const scenarioFlagKeys = flagKeys(this.scenario.flatMap((entry) => entry.flags));
    const scenarioFlagCount = this.scenario.reduce((sum, entry) => sum + entry.flags.length, 0);
    const entryCount = this.scenario.length;
    this.post({ type: "loading", loading: true });
    try {
      const data = await runScenario(this.filePath, this.scenario);
      this.post({ type: "whatIfResult", data, isScenario: true });
      track(
        "what_if",
        whatIfProps({
          outcome: "success",
          durationMs: Date.now() - started,
          mode: "scenario",
          flagKeys: scenarioFlagKeys,
          flagCount: scenarioFlagCount,
          entryCount,
          tier: data.tier,
          someNotAvailable: !!data.some_not_available,
        })
      );
    } catch (err) {
      this.post({ type: "error", message: errorMessage(err) });
      track(
        "what_if",
        whatIfProps({
          outcome: "error",
          errorKind: classifyError(err),
          durationMs: Date.now() - started,
          mode: "scenario",
          flagKeys: scenarioFlagKeys,
          flagCount: scenarioFlagCount,
          entryCount,
        })
      );
    } finally {
      this.post({ type: "loading", loading: false });
      this.release();
    }
  }

  private async runComparison(): Promise<void> {
    if (this.busy) return;
    this.busy = true;
    const withUsage = isUsageAwareEnabled();
    const started = Date.now();
    this.post({ type: "loading", loading: true, withUsage });
    try {
      const { result, usageNotices } = await compareFiles(this.baselinePath!, this.filePath, withUsage);
      this.post({ type: "comparison", data: result, baselinePath: this.baselinePath!, currentPath: this.filePath, usageNotices });
      track(
        "compare",
        compareProps({
          outcome: "success",
          durationMs: Date.now() - started,
          mode: "file",
          withUsage,
          added: result.added?.length ?? 0,
          modified: result.modified?.length ?? 0,
          removed: result.removed?.length ?? 0,
        })
      );
    } catch (err) {
      this.post({ type: "error", message: errorMessage(err) });
      track(
        "compare",
        compareProps({
          outcome: "error",
          errorKind: classifyError(err),
          durationMs: Date.now() - started,
          mode: "file",
          withUsage,
        })
      );
    } finally {
      this.post({ type: "loading", loading: false });
      this.release();
    }
  }

  // No --with-usage here: `history compare` diffs two already-saved
  // snapshots, each of which baked in its own usage data (or didn't) at
  // save time — there's no "live" call to make at compare time.
  private async runHistoryComparison(): Promise<void> {
    if (this.busy || !this.historyCompare) return;
    this.busy = true;
    const started = Date.now();
    const groupByTag = !!this.historyCompare.groupByTag;
    this.post({ type: "loading", loading: true });
    try {
      const data = await compareSnapshots(this.historyCompare.nameA, this.historyCompare.nameB, this.historyCompare.groupByTag);
      this.post({ type: "historyComparison", data });
      track(
        "compare",
        compareProps({
          outcome: "success",
          durationMs: Date.now() - started,
          mode: "snapshots",
          groupByTag,
        })
      );
    } catch (err) {
      this.post({ type: "error", message: errorMessage(err) });
      track(
        "compare",
        compareProps({
          outcome: "error",
          errorKind: classifyError(err),
          durationMs: Date.now() - started,
          mode: "snapshots",
          groupByTag,
        })
      );
    } finally {
      this.post({ type: "loading", loading: false });
      this.release();
    }
  }

  // Every stack with a "path" is estimated live, so this can take a while
  // on a large org file; stacks that fail come back as error rows, not as
  // a failed command.
  private async runOrgReportMode(): Promise<void> {
    if (this.busy || !this.orgFile) return;
    this.busy = true;
    const started = Date.now();
    this.post({ type: "loading", loading: true });
    try {
      const data = await runOrgReport(this.orgFile);
      this.lastOrgReport = data;
      this.post({ type: "orgReport", data });
      track(
        "orgReport",
        orgReportProps({
          outcome: "success",
          durationMs: Date.now() - started,
          stacks: data.totals.stacks,
          stacksFailed: data.totals.stacks_failed,
          liveStacks: data.stacks.filter((s) => s.source === "live").length,
          hasBudgets: data.by_team.some((g) => g.budget !== undefined) || data.stacks.some((s) => s.budget !== undefined),
          overBudget: data.totals.over_budget_teams + data.totals.over_budget_stacks > 0,
          action: "view",
        })
      );
    } catch (err) {
      this.post({ type: "error", message: errorMessage(err) });
      if (err instanceof RequiresProError) {
        void showRootsRequired(err.message);
      }
      track("orgReport", orgReportProps({ outcome: "error", errorKind: classifyError(err), durationMs: Date.now() - started, action: "view" }));
    } finally {
      this.post({ type: "loading", loading: false });
      this.release();
    }
  }

  private async showOrgReportFile(): Promise<void> {
    if (this.busy || !this.orgJsonFile) return;
    const jsonFile = this.orgJsonFile;
    this.busy = true;
    const started = Date.now();
    this.post({ type: "loading", loading: true });
    try {
      const data = parseOrgReportFile(await fs.promises.readFile(jsonFile, "utf8"));
      this.lastOrgReport = data;
      this.post({ type: "orgReport", data, savedFile: jsonFile });
      track(
        "orgReport",
        orgReportProps({
          outcome: "success",
          durationMs: Date.now() - started,
          stacks: data.totals.stacks,
          stacksFailed: data.totals.stacks_failed,
          hasTrend: data.trend !== undefined,
          hasDrift: data.drift !== undefined,
          action: "file",
        })
      );
    } catch (err) {
      this.post({ type: "error", message: tr("Could not open {0}: {1}", jsonFile, errorMessage(err)) });
      track("orgReport", orgReportProps({ outcome: "error", errorKind: classifyError(err), durationMs: Date.now() - started, action: "file" }));
    } finally {
      this.post({ type: "loading", loading: false });
      this.release();
    }
  }

  // "Save report…": a Save dialog whose file type picks the format (HTML,
  // one self-contained file, by default; JSON, CSV or Markdown), then that
  // file at the chosen path, with Open / Reveal afterwards.
  private async handleSaveOrgReport(): Promise<void> {
    if (this.busy || !this.orgFile) return;
    const name = orgReportDownloadName(this.lastOrgReport?.name ?? "", this.lastOrgReport?.generated_at);
    const target = await vscode.window.showSaveDialog({
      defaultUri: vscode.Uri.file(path.join(path.dirname(this.orgFile), name)),
      filters: { [tr("HTML report")]: ["html"], [tr("JSON data")]: ["json"], [tr("CSV (one row per stack)")]: ["csv"], Markdown: ["md"] },
      saveLabel: tr("Save report"),
      title: tr("Save the organization report"),
    });
    if (!target) return;
    const format = orgSaveFormat(target.fsPath);
    if (!format) {
      void vscode.window.showErrorMessage(tr("CloudCostTree: save the report as .html, .json, .csv or .md."));
      return;
    }
    this.busy = true;
    const started = Date.now();
    this.post({ type: "loading", loading: true });
    try {
      await saveOrgReport(this.orgFile, target.fsPath, format);
      track("orgReport", orgReportProps({ outcome: "success", durationMs: Date.now() - started, action: "save" }));
      const openLabel = format === "html" ? tr("Open in browser") : tr("Open");
      const revealLabel = tr("Reveal file");
      const choice = await vscode.window.showInformationMessage(tr("CloudCostTree: organization report saved to {0}", target.fsPath), openLabel, revealLabel);
      if (choice === openLabel && format === "html") await vscode.env.openExternal(target);
      if (choice === openLabel && format !== "html") await vscode.commands.executeCommand("vscode.open", target);
      if (choice === revealLabel) await vscode.commands.executeCommand("revealFileInOS", target);
    } catch (err) {
      if (err instanceof RequiresProError) {
        void showRootsRequired(err.message);
      } else {
        void vscode.window.showErrorMessage(tr("CloudCostTree: could not save the organization report: {0}", errorMessage(err)));
      }
      track("orgReport", orgReportProps({ outcome: "error", errorKind: classifyError(err), durationMs: Date.now() - started, action: "save" }));
    } finally {
      this.post({ type: "loading", loading: false });
      this.release();
    }
  }

  // Writes the static site (index.html + org-report.json) into
  // cloudcosttree-org-report/ next to the org file, the CLI's own default
  // folder name, and opens index.html in the default browser.
  private async handleOpenOrgReportHtml(): Promise<void> {
    if (this.orgJsonFile) {
      // A saved report: the index.html written next to it, only when the
      // file is the CLI's own org-report.json (a renamed copy can sit next
      // to another run's index.html).
      const indexPath = path.join(path.dirname(this.orgJsonFile), "index.html");
      if (path.basename(this.orgJsonFile) === "org-report.json" && fs.existsSync(indexPath)) {
        await vscode.env.openExternal(vscode.Uri.file(indexPath));
      } else {
        void vscode.window.showInformationMessage(
          tr('CloudCostTree: "Open HTML report" opens the index.html written together with org-report.json in the same folder; there is none for {0}.', this.orgJsonFile)
        );
      }
      return;
    }
    if (this.busy || !this.orgFile) return;
    const outDir = path.join(path.dirname(this.orgFile), "cloudcosttree-org-report");
    this.busy = true;
    const started = Date.now();
    this.post({ type: "loading", loading: true });
    try {
      const indexPath = await writeOrgReportSite(this.orgFile, outDir);
      await vscode.env.openExternal(vscode.Uri.file(indexPath));
      void vscode.window.showInformationMessage(tr("CloudCostTree: organization report written to {0}", outDir));
      track("orgReport", orgReportProps({ outcome: "success", durationMs: Date.now() - started, action: "html" }));
    } catch (err) {
      if (err instanceof RequiresProError) {
        void showRootsRequired(err.message);
      } else {
        void vscode.window.showErrorMessage(tr("CloudCostTree: could not write the organization report: {0}", errorMessage(err)));
      }
      track("orgReport", orgReportProps({ outcome: "error", errorKind: classifyError(err), durationMs: Date.now() - started, action: "html" }));
    } finally {
      this.post({ type: "loading", loading: false });
      this.release();
    }
  }

  // Bridges whatIf.ts's "searchable-select" fields (instance-type/
  // instance-class) to a native vscode.window.showQuickPick — free
  // fuzzy filter-as-you-type, and the only way to reach that API at all,
  // since it's extension-host-only and can't be called from webview JS
  // directly (see media/main.ts's click handler, which posts this message
  // instead of opening anything itself).
  private async handleOpenInstanceTypePicker(field: string, catalog: "ec2" | "rds"): Promise<void> {
    if (!this.instanceTypesCache) {
      try {
        this.instanceTypesCache = await listInstanceTypes();
      } catch (err) {
        void vscode.window.showErrorMessage(tr("CloudCostTree: could not load instance types: {0}", errorMessage(err)));
        this.post({ type: "instanceTypePicked", field, value: undefined });
        return;
      }
    }

    const items = catalog === "ec2" ? this.instanceTypesCache.ec2_instance_types : this.instanceTypesCache.rds_instance_classes;
    const picked = await vscode.window.showQuickPick(items, {
      placeHolder: catalog === "ec2" ? tr("Type to filter EC2 instance types…") : tr("Type to filter RDS instance classes…"),
      matchOnDescription: false,
    });
    this.post({ type: "instanceTypePicked", field, value: picked });
  }

  private async handleExportReport(format: "md" | "html"): Promise<void> {
    const defaultName = `cloudcosttree-report.${format}`;
    const uri = await vscode.window.showSaveDialog({
      filters: format === "md" ? { Markdown: ["md"] } : { HTML: ["html"] },
      defaultUri: vscode.Uri.file(path.join(path.dirname(this.filePath), defaultName)),
    });
    if (!uri) return;

    try {
      // Same "whichever flow actually ran most recently wins" precedence as
      // handleGenerateFile: the toolbar's Export MD/HTML buttons are always
      // visible (main.ts's buildToolbar renders them unconditionally, not
      // just for the base report), so with no such check here this used to
      // silently export the original analysis even while a what-if,
      // "Run Scenario", or "⚡ Optimize" result was what the panel was
      // actually showing on screen.
      if (this.lastScenario) {
        await exportReportScenario(this.filePath, format, uri.fsPath, this.lastScenario);
      } else if (this.lastWhatIf) {
        await cliExportReport(this.filePath, format, uri.fsPath, this.lastWhatIf.flags, this.lastWhatIf.target, this.baselinePath);
      } else {
        await cliExportReport(this.filePath, format, uri.fsPath, [], undefined, this.baselinePath);
      }
      void vscode.window.showInformationMessage(tr("CloudCostTree: exported {0} to {1}", format.toUpperCase(), uri.fsPath));
    } catch (err) {
      void vscode.window.showErrorMessage(tr("CloudCostTree export failed: {0}", errorMessage(err)));
    }
  }

  private async handleGenerateFile(): Promise<void> {
    // Whichever flow actually ran most recently wins — runWhatIfSimulation/
    // runScenarioSimulation each clear the other's "last" field, so at most
    // one of these is set at a time. Neither set means there's nothing to
    // generate a file for yet (the button is only shown while state.whatIf
    // is set, but that can reflect either flow).
    if (!this.lastScenario && !this.lastWhatIf) return;

    // No dialog at all: every real attempt at picking a location (or even
    // a location to create a fresh subfolder inside) ended up landing on,
    // or inside, the input's own directory — which CloudCostTree always
    // refuses, since it must never write into the tree it's reading from
    // (own-schema is the only exception, and it doesn't need this at all).
    // A sibling of the input, next to it, is structurally never "inside"
    // it, so there's nothing left for the user to get wrong here. The name
    // itself stays a clean "<name>_cct" unless that's already taken by a
    // previous run, in which case pickAvailableDirName adds "_2", "_3", ...
    const parentDir = path.dirname(this.filePath);
    const dirName = pickAvailableDirName(cctBaseName(this.filePath), (candidate) => fs.existsSync(path.join(parentDir, candidate)));
    const outDir = path.join(parentDir, dirName);

    try {
      const summary = this.lastScenario
        ? await generateWritebackScenario(this.filePath, this.lastScenario, outDir)
        : await generateWriteback(this.filePath, this.lastWhatIf!.flags, outDir, this.lastWhatIf!.target);
      void vscode.window.showInformationMessage(`CloudCostTree: ${summary} (${outDir})`);
      void vscode.commands.executeCommand("revealFileInOS", vscode.Uri.file(outDir));
    } catch (err) {
      if (err instanceof RequiresProError) {
        void vscode.window.showWarningMessage(`CloudCostTree: ${err.message}`);
        return;
      }
      void vscode.window.showErrorMessage(tr("CloudCostTree Generate File failed: {0}", errorMessage(err)));
    }
  }

  // Always acts on this.filePath itself, never this.lastWhatIf/lastScenario
  // — unlike Export/Generate File, "what IAM permissions does this need"
  // doesn't depend on any cost what-if simulation currently being
  // previewed. Only offered while !state.comparison (see main.ts's
  // buildToolbar), so filePath is never a baseline in practice. Delegates
  // to generateIAMPolicyFor, shared with extension.ts's standalone command
  // — this button doesn't require a cost analysis to exist at all, but a
  // user already looking at one shouldn't have to leave the panel for it.
  private async handleGenerateIAMPolicy(): Promise<void> {
    await generateIAMPolicyFor(this.filePath);
  }

  private async handleExportPng(dataUrl: string): Promise<void> {
    const uri = await vscode.window.showSaveDialog({
      filters: { PNG: ["png"] },
      defaultUri: vscode.Uri.file(path.join(path.dirname(this.filePath), "cloudcosttree-report.png")),
    });
    if (!uri) return;

    const base64 = dataUrl.replace(/^data:image\/png;base64,/, "");
    try {
      fs.writeFileSync(uri.fsPath, Buffer.from(base64, "base64"));
      void vscode.window.showInformationMessage(tr("CloudCostTree: exported PNG to {0}", uri.fsPath));
    } catch (err) {
      void vscode.window.showErrorMessage(tr("CloudCostTree PNG export failed: {0}", errorMessage(err)));
    }
  }

  // "history save" re-invokes loadAndEstimate server-side (a fresh
  // Terraform plan for a .tf input), the same real state-lock concern
  // runAnalysis/runWhatIfSimulation/runScenarioSimulation/runComparison
  // already guard against — so this takes the same this.busy guard/set/
  // clear those do, even though it's otherwise a "fire and forget, show a
  // native toast" action like handleExportReport/handleGenerateFile above.
  private async handleSaveSnapshot(): Promise<void> {
    if (this.busy) {
      void vscode.window.showErrorMessage(tr("CloudCostTree: still running the previous analysis — try again once it finishes."));
      return;
    }

    // Pre-filled with the old auto-generated "<file>-<date>-cct" default so
    // accepting as-is (Enter) reproduces the old one-click behavior; editing
    // it is how a user avoids today's/yesterday's same-file collision
    // instead of only meeting it after the fact via the overwrite/copy
    // prompt in trySaveSnapshot's catch block below.
    const name = await vscode.window.showInputBox({
      title: tr("Save Snapshot"),
      prompt: tr("Snapshot name"),
      value: historySnapshotName(this.filePath),
    });
    if (!name || !name.trim()) return; // dismissed or cleared: cancel, nothing saved

    const yes = tr("Yes");
    const choice = await vscode.window.showInformationMessage(
      tr("Include real usage data from AWS (--with-usage)? This requires CloudCostTree Roots; on Free, the snapshot still saves without it."),
      { modal: true },
      yes,
      tr("No")
    );
    if (choice === undefined) return; // dismissed: cancel, nothing saved

    this.busy = true;
    try {
      await this.trySaveSnapshot(name.trim(), choice === yes, false);
    } finally {
      this.release();
    }
  }

  // Split out from handleSaveSnapshot so the collision-retry path (below)
  // can re-run the save with -force without re-showing the usage question
  // or re-checking this.busy (handleSaveSnapshot already holds it for the
  // whole operation, retry included).
  private async trySaveSnapshot(name: string, withUsage: boolean, force: boolean): Promise<void> {
    // "Compare with another snapshot…" runs the same QuickPick flow as the
    // command palette's "CloudCostTree: Compare History Snapshots" (see
    // extension.ts) — clicking it doesn't need to know this snapshot's own
    // name, the flow re-lists everything saved and lets the user pick both
    // sides fresh.
    const compareAction = tr("Compare with another snapshot…");
    const runCompare = (choice: string | undefined) => {
      if (choice === compareAction) void vscode.commands.executeCommand("cloudcosttree.compareSnapshots");
    };
    try {
      const { stderr } = await saveSnapshot(this.filePath, name, { withUsage, force });
      const notices = extractNotices(stderr);
      if (notices.length > 0) {
        // Reached whenever stderr carried a note/warning on an otherwise-
        // successful save — Free's --with-usage upsell note (asked for
        // usage, didn't get it, saved anyway) or a partial CloudWatch/etc.
        // call failure on Roots (asked for usage, got most but not all of
        // it, saved anyway). Either way the snapshot itself is fine; only
        // the usage enrichment was incomplete, so this is a warning, not
        // an error.
        void vscode.window.showWarningMessage(tr('CloudCostTree: snapshot "{0}" saved — {1}', name, notices.join(" ")), compareAction).then(runCompare);
      } else if (withUsage) {
        void vscode.window.showInformationMessage(tr('CloudCostTree: snapshot "{0}" saved with real usage data.', name), compareAction).then(runCompare);
      } else {
        void vscode.window.showInformationMessage(tr('CloudCostTree: snapshot "{0}" saved.', name), compareAction).then(runCompare);
      }
    } catch (err) {
      const message = errorMessage(err);
      if (isSnapshotCollisionError(message)) {
        const saveCopyAction = tr("Save as Copy");
        const overwriteAction = tr("Overwrite");
        const pick = await vscode.window.showWarningMessage(
          tr('CloudCostTree: a snapshot named "{0}" already exists.', name),
          { modal: true },
          overwriteAction,
          saveCopyAction
        );
        if (pick === overwriteAction) {
          await this.trySaveSnapshot(name, withUsage, true);
        } else if (pick === saveCopyAction) {
          // listSnapshots() rather than a blind "(1)" guess: a third save
          // the same day would otherwise re-collide with "<name> (1)" too
          // and bounce the user right back into this same dialog.
          const taken = new Set((await listSnapshots()).map((s) => s.name));
          await this.trySaveSnapshot(nextAvailableSnapshotName(name, (candidate) => taken.has(candidate)), withUsage, false);
        }
        return;
      }
      void vscode.window.showErrorMessage(tr("CloudCostTree save snapshot failed: {0}", message));
    }
  }

  private buildHtml(): string {
    const webview = this.panel.webview;
    const scriptUri = webview.asWebviewUri(vscode.Uri.joinPath(this.extensionUri, "media", "main.js"));
    const styleUri = webview.asWebviewUri(vscode.Uri.joinPath(this.extensionUri, "media", "main.css"));
    const nonce = getNonce();
    // The panel's script can't reach vscode.l10n: it gets the texts here.
    // "<" is escaped so that no text can close the script element.
    const language = vscode.l10n.bundle ? cliLanguage(vscode.env.language) : "en";
    const texts = JSON.stringify(vscode.l10n.bundle ?? {}).replace(/</g, "\\u003c");

    return `<!DOCTYPE html>
<html lang="${language}">
<head>
  <meta charset="UTF-8" />
  <meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src ${webview.cspSource} data: blob:; style-src ${webview.cspSource} 'unsafe-inline'; script-src 'nonce-${nonce}';" />
  <link href="${styleUri}" rel="stylesheet" />
  <title>CloudCostTree</title>
</head>
<body>
  <div id="root"></div>
  <script nonce="${nonce}">window.cctTexts = ${texts};</script>
  <script nonce="${nonce}" src="${scriptUri}"></script>
</body>
</html>`;
  }

  dispose(): void {
    CostTreePanel.currentPanel = undefined;
    this.panel.dispose();
    while (this.disposables.length) {
      this.disposables.pop()?.dispose();
    }
  }
}

function orgReportTitle(orgFile: string): string {
  return tr("CloudCostTree: Org report ({0})", path.basename(path.dirname(orgFile)));
}

function orgReportFileTitle(jsonFile: string): string {
  return tr("CloudCostTree: Org report ({0})", `${path.basename(path.dirname(jsonFile))}/${path.basename(jsonFile)}`);
}

// A Roots-only result on Free: the CLI's own explanation, plus a way to
// read about Roots.
async function showRootsRequired(message: string): Promise<void> {
  const getRoots = tr("Get Roots");
  const choice = await vscode.window.showWarningMessage(`CloudCostTree: ${message}`, getRoots);
  if (choice === getRoots) {
    await vscode.env.openExternal(vscode.Uri.parse(ROOTS_URL));
  }
}

// basename alone is ambiguous when the baseline/current files share a name
// (e.g. two directories both holding "main.tf") — fall back to including
// the parent directory name in that case.
function comparisonTitle(baselinePath: string, currentPath: string): string {
  const baselineName = path.basename(baselinePath);
  const currentName = path.basename(currentPath);
  if (baselineName !== currentName) {
    return `${baselineName} → ${currentName}`;
  }
  const baselineLabel = path.join(path.basename(path.dirname(baselinePath)), baselineName);
  const currentLabel = path.join(path.basename(path.dirname(currentPath)), currentName);
  return `${baselineLabel} → ${currentLabel}`;
}

function errorMessage(err: unknown): string {
  return cliErrorForDisplay(err instanceof Error ? err.message : String(err));
}

function getNonce(): string {
  const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";
  let text = "";
  for (let i = 0; i < 32; i++) {
    text += chars.charAt(Math.floor(Math.random() * chars.length));
  }
  return text;
}

import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import * as vscode from "vscode";
import {
  hasFlowLogsConsent,
  hasReconcileConsent,
  hasUsageConsent,
  init as initCliRunner,
  listSnapshots,
  setFlowLogsConsent,
  setReconcileConsent,
  setUsageConsent,
} from "./cliRunner";
import { CostLensProvider } from "./costLensProvider";
import { setBundle, tr, trn } from "./l10n";
import { cliErrorForDisplay } from "./jsonUtil";
import { CostTreePanel, generateIAMPolicyFor } from "./panel";
import { init as initTelemetry, trackUsed } from "./telemetry";
import { HistorySnapshot } from "./types";

const SUPPORTED_EXTENSIONS = [".tf", ".tfstate", ".json", ".yaml", ".yml"];

// isSupportedFile matches the extensions above in any case, and ".tofu"
// exactly, as OpenTofu itself does ("main.TOFU" is not configuration).
function isSupportedFile(fsPath: string): boolean {
  return fsPath.endsWith(".tofu") || SUPPORTED_EXTENSIONS.some((ext) => fsPath.toLowerCase().endsWith(ext));
}

let baselinePath: string | undefined;

// package.json's activationEvents needs a real event ("onStartupFinished"),
// not the empty [] this extension used to get by on purely off its
// contributed commands' implicit activation — otherwise a user who opens
// Settings and turns on cloudcosttree.withUsage before ever running an
// analysis activates nothing at all, so the onDidChangeConfiguration
// listener below was never registered to catch that change and the consent
// modal silently never appears (confirmed via the exthost log while
// building test-e2e/withUsageConsent.test.ts: no cloudcosttree activation
// entry at all until a contributed command actually ran).
export function activate(context: vscode.ExtensionContext): void {
  setBundle(vscode.l10n.bundle);
  initCliRunner(context);
  initTelemetry(context);
  void ensureUsageConsent();
  void ensureReconcileConsent();
  void ensureFlowLogsConsent();
  void ensureWelcomeShown(context);

  context.subscriptions.push(
    vscode.languages.registerCodeLensProvider({ pattern: "**/*.{tf,tofu}" }, new CostLensProvider()),

    vscode.workspace.onDidChangeConfiguration((e) => {
      // Covers a checkbox click in the Settings UI, a hand-edited
      // settings.json, and a Settings Sync roundtrip alike — whichever way
      // the setting flipped to true, real AWS calls shouldn't start until
      // this specific machine has actually seen the consent dialog below.
      if (e.affectsConfiguration("cloudcosttree.withUsage")) void ensureUsageConsent();
      if (e.affectsConfiguration("cloudcosttree.reconcile")) void ensureReconcileConsent();
      if (e.affectsConfiguration("cloudcosttree.flowLogs")) void ensureFlowLogsConsent();
    }),

    vscode.commands.registerCommand("cloudcosttree.analyzeFile", async (uri?: vscode.Uri) => {
      trackUsed();
      const filePath = resolveTargetPath(uri);
      if (!filePath) {
        void vscode.window.showWarningMessage(tr("CloudCostTree: open or select an infrastructure file (.tf, .tofu, .tfstate, .json, .yaml) first."));
        return;
      }
      await CostTreePanel.createOrShow(context.extensionUri, filePath);
    }),

    vscode.commands.registerCommand("cloudcosttree.refresh", async () => {
      trackUsed();
      if (!CostTreePanel.currentPanel) {
        void vscode.window.showInformationMessage(tr("CloudCostTree: no analysis panel is open."));
        return;
      }
      await CostTreePanel.currentPanel.refresh();
    }),

    vscode.commands.registerCommand("cloudcosttree.selectAsBaseline", (uri?: vscode.Uri) => {
      trackUsed();
      const filePath = resolveTargetPath(uri);
      if (!filePath) {
        void vscode.window.showWarningMessage(tr("CloudCostTree: open or select an infrastructure file (.tf, .tofu, .tfstate, .json, .yaml) first."));
        return;
      }
      baselinePath = filePath;
      void vscode.commands.executeCommand("setContext", "cloudcosttree.hasBaseline", true);
      vscode.window.setStatusBarMessage(tr("CloudCostTree: baseline set to {0}", path.basename(filePath)), 5000);
    }),

    vscode.commands.registerCommand("cloudcosttree.compareWithBaseline", async (uri?: vscode.Uri) => {
      trackUsed();
      const currentPath = resolveTargetPath(uri);
      if (!currentPath) {
        void vscode.window.showWarningMessage(tr("CloudCostTree: open or select an infrastructure file (.tf, .tofu, .tfstate, .json, .yaml) first."));
        return;
      }
      if (!baselinePath) {
        void vscode.window.showWarningMessage(tr("CloudCostTree: select a baseline file first (right-click a file → Select as Baseline for Compare)."));
        return;
      }
      await CostTreePanel.createOrShowComparison(context.extensionUri, baselinePath, currentPath);
    }),

    vscode.commands.registerCommand("cloudcosttree.compareWithFile", async (uri?: vscode.Uri) => {
      trackUsed();
      const currentPath = resolveTargetPath(uri);
      if (!currentPath) {
        void vscode.window.showWarningMessage(tr("CloudCostTree: open or select an infrastructure file (.tf, .tofu, .tfstate, .json, .yaml) first."));
        return;
      }

      // One-click compare: no "Select as Baseline" step first. The dialog's
      // own title names the already-open file and calls the pick "baseline"
      // explicitly, so which file plays which role is never ambiguous —
      // and the resulting panel tab (see panel.ts's comparisonTitle) labels
      // both filenames as "baseline → current" for the same reason.
      const picked = await vscode.window.showOpenDialog({
        canSelectMany: false,
        openLabel: tr("Compare"),
        title: tr('Select the baseline to compare "{0}" against', path.basename(currentPath)),
        defaultUri: vscode.Uri.file(path.dirname(currentPath)),
        filters: { [tr("Infrastructure files")]: ["tf", "tofu", "tfstate", "json", "yaml", "yml"] },
      });
      if (!picked || picked.length === 0) return;

      await CostTreePanel.createOrShowComparison(context.extensionUri, picked[0].fsPath, currentPath);
    }),

    vscode.commands.registerCommand("cloudcosttree.compareSnapshots", async () => {
      trackUsed();
      await runCompareSnapshotsFlow(context.extensionUri);
    }),

    // Organization report (CloudCostTree Roots): an explicitly chosen
    // cloudcosttree-org.yaml (from the Explorer context menu), else the one
    // in the workspace, else a pick among several, else an Open dialog.
    vscode.commands.registerCommand("cloudcosttree.orgReport", async (uri?: vscode.Uri) => {
      trackUsed();
      const orgFile = uri?.fsPath && path.basename(uri.fsPath) === ORG_FILE_NAME ? uri.fsPath : await pickOrgFile();
      if (!orgFile) return;
      await CostTreePanel.createOrShowOrgReport(context.extensionUri, orgFile);
    }),

    // A saved org-report.json (the weekly workflow's artifact, or any
    // report folder): shown as is, with its trend and billed-vs-estimate.
    vscode.commands.registerCommand("cloudcosttree.openOrgReportFile", async (uri?: vscode.Uri) => {
      trackUsed();
      // The Explorer's file, else the org-report*.json open in the editor,
      // else an Open dialog.
      let jsonFile = uri?.fsPath && uri.fsPath.toLowerCase().endsWith(".json") ? uri.fsPath : undefined;
      const active = vscode.window.activeTextEditor?.document;
      if (!jsonFile && active?.uri.scheme === "file" && /^org-report.*\.json$/i.test(path.basename(active.uri.fsPath))) {
        jsonFile = active.uri.fsPath;
      }
      if (!jsonFile) {
        const picked = await vscode.window.showOpenDialog({
          title: tr("Open a saved organization report (org-report.json)"),
          canSelectMany: false,
          filters: { [tr("Org report")]: ["json"] },
        });
        jsonFile = picked?.[0]?.fsPath;
      }
      if (!jsonFile) return;
      await CostTreePanel.createOrShowOrgReportFile(context.extensionUri, jsonFile);
    }),

    vscode.commands.registerCommand("cloudcosttree.runDemo", async () => {
      trackUsed();
      await CostTreePanel.createOrShow(context.extensionUri, demoInfraPath(context));
    }),

    // Deliberately standalone — doesn't need CostTreePanel/a cost analysis
    // to exist at all (pkg/iam has no dependency on pkg/cost), so this
    // shouldn't force a user through "Analyze Current File" first just to
    // get an IAM policy. The panel's own toolbar button (panel.ts's
    // handleGenerateIAMPolicy) calls the same generateIAMPolicyFor, for
    // when a user already has the panel open anyway.
    vscode.commands.registerCommand("cloudcosttree.generateIAMPolicy", async (uri?: vscode.Uri) => {
      trackUsed();
      const filePath = resolveTargetPath(uri);
      if (!filePath) {
        void vscode.window.showWarningMessage(tr("CloudCostTree: open or select an infrastructure file (.tf, .tofu, .tfstate, .json, .yaml) or directory first."));
        return;
      }
      await generateIAMPolicyFor(filePath);
    }),

    // Clears the remembered "yes" from the withUsage / reconcile one-time
    // consent modals, so they ask again next time the setting is turned on.
    // Useful for a user who wants to re-read what each flag does before
    // re-enabling it, and what makes the consent E2E specs deterministic
    // (globalState persists across ExTester runs — without this, once any
    // run accepts a modal it never appears again).
    vscode.commands.registerCommand("cloudcosttree.resetConsentPrompts", async () => {
      await setUsageConsent(false);
      await setReconcileConsent(false);
      await setFlowLogsConsent(false);
      void vscode.window.showInformationMessage(tr("CloudCostTree: the usage-aware, reconcile and flow-logs consent prompts will show again the next time you enable those settings."));
    })
  );
}

// demoInfraPath materializes the extension's bundled media/demo.yaml (kept
// in sync with cmd/cloudcosttree/demo.yaml -- see that file's comment) as a
// real file on disk, so "Run Demo" can reuse CostTreePanel.createOrShow
// exactly as if the user had opened and analyzed a real file — no separate
// panel/CLI code path needed just for the demo. Rewritten on every call
// (idempotent, cheap) rather than cached, so a reinstalled/updated
// extension always demos its own current bundled content.
function demoInfraPath(context: vscode.ExtensionContext): string {
  const bundled = path.join(context.extensionPath, "media", "demo.yaml");
  const tempPath = path.join(os.tmpdir(), "cloudcosttree-vscode-demo.yaml");
  fs.copyFileSync(bundled, tempPath);
  return tempPath;
}

// ensureWelcomeShown shows a one-time, dismissible prompt on this machine's
// first-ever activation of the extension, offering the demo as the fastest
// way to see real output. Deliberately never auto-runs anything without a
// click — this project's whole positioning is "nothing happens without
// being asked" (see the CLI's own README), so onboarding follows the same
// rule: a toast with a button, not an automatic analysis.
async function ensureWelcomeShown(context: vscode.ExtensionContext): Promise<void> {
  if (context.globalState.get<boolean>("cloudcosttree.hasShownWelcome")) return;
  await context.globalState.update("cloudcosttree.hasShownWelcome", true);

  const runDemo = tr("Run Demo");
  const choice = await vscode.window.showInformationMessage(
    tr("CloudCostTree is ready. See a demo cost breakdown — no AWS account, no file of your own needed."),
    runDemo
  );
  if (choice === runDemo) {
    await vscode.commands.executeCommand("cloudcosttree.runDemo");
  }
}

// resolveTargetPath accepts a supported file extension, OR a directory —
// the CLI itself treats a directory as a Terragrunt root (or falls back to
// a plain Terraform directory, see pkg/parser.LoadInfrastructure), and the
// right-click "Analyze" command (explorer/context, gated on
// explorerResourceIsFolder in package.json) is the only way to reach that:
// there's no single file to open for a Terragrunt unit or a multi-file
// Terraform module the way there is for this tool's own YAML/JSON schema.
function resolveTargetPath(uri?: vscode.Uri): string | undefined {
  if (uri?.scheme === "file") {
    if (isSupportedFile(uri.fsPath)) {
      return uri.fsPath;
    }
    if (isDirectory(uri.fsPath)) {
      return uri.fsPath;
    }
  }
  const active = vscode.window.activeTextEditor?.document.uri;
  if (active?.scheme === "file") {
    return active.fsPath;
  }
  return undefined;
}

function isDirectory(fsPath: string): boolean {
  try {
    return fs.statSync(fsPath).isDirectory();
  } catch {
    return false;
  }
}

type SnapshotQuickPickItem = vscode.QuickPickItem & { snapshot: HistorySnapshot };

function snapshotQuickPickItem(s: HistorySnapshot): SnapshotQuickPickItem {
  return {
    label: s.name,
    description: `${tr("{0}/mo", `$${s.total_monthly.toFixed(2)}`)} · ${trn(s.resource_count, "{0} resource", "{0} resources", s.resource_count)}`,
    detail: new Date(s.saved_at).toLocaleString(vscode.env.language),
    snapshot: s,
  };
}

// "No grouping" first, so the flow works with zero extra keystrokes for
// anyone who doesn't care about tag-based allocation; every real tag key
// present on EITHER chosen snapshot's resources next (already in hand from
// the same `history list` call that populated the two snapshot pickers, no
// extra CLI round trip); "Other tag key…" last as an escape hatch for a key
// that exists in the real infrastructure but wasn't on either saved
// snapshot's resources (e.g. added after both were saved).
function availableTagKeys(a: HistorySnapshot, b: HistorySnapshot): string[] {
  const keys = new Set<string>();
  for (const snapshot of [a, b]) {
    for (const resource of snapshot.resources ?? []) {
      for (const key of Object.keys(resource.tags ?? {})) keys.add(key);
    }
  }
  return [...keys].sort();
}

/**
 * The "CloudCostTree: Compare History Snapshots" command and the "Save
 * Snapshot" toast's "Compare with another snapshot…" action both funnel
 * here. Two sequential QuickPicks (before/after) sourced from a single
 * `history list --export json:-` call, then an optional third QuickPick for
 * --group-by-tag, then CostTreePanel renders the result. See cliRunner.ts's
 * listSnapshots/compareSnapshots and panel.ts's createOrShowHistoryComparison.
 */
const ORG_FILE_NAME = "cloudcosttree-org.yaml";

async function pickOrgFile(): Promise<string | undefined> {
  const found = await vscode.workspace.findFiles(`**/${ORG_FILE_NAME}`, "**/{node_modules,.terraform,.git}/**", 50);
  if (found.length === 1) return found[0].fsPath;
  if (found.length > 1) {
    const items = found
      .map((u) => ({ label: vscode.workspace.asRelativePath(u), uri: u }))
      .sort((a, b) => a.label.localeCompare(b.label));
    const picked = await vscode.window.showQuickPick(items, {
      title: tr("Organization Report"),
      placeHolder: tr("Which org file?"),
    });
    return picked?.uri.fsPath;
  }
  const picked = await vscode.window.showOpenDialog({
    title: tr("Organization Report: choose an org file ({0})", ORG_FILE_NAME),
    canSelectMany: false,
    filters: { [tr("Org file")]: ["yaml", "yml"] },
  });
  return picked?.[0]?.fsPath;
}

async function runCompareSnapshotsFlow(extensionUri: vscode.Uri): Promise<void> {
  let snapshots: HistorySnapshot[];
  try {
    snapshots = await listSnapshots();
  } catch (err) {
    void vscode.window.showErrorMessage(tr("CloudCostTree: could not list saved snapshots: {0}", errorMessage(err)));
    return;
  }
  if (snapshots.length < 2) {
    void vscode.window.showWarningMessage(
      tr('CloudCostTree: save at least two snapshots first (the "Save Snapshot" button in an analysis panel).')
    );
    return;
  }

  const items = snapshots.map(snapshotQuickPickItem);
  const before = await vscode.window.showQuickPick(items, {
    title: tr("Compare History Snapshots (1/2)"),
    placeHolder: tr('Select the "before" snapshot'),
  });
  if (!before) return;

  const after = await vscode.window.showQuickPick(
    items.filter((i) => i.snapshot.name !== before.snapshot.name),
    { title: tr("Compare History Snapshots (2/2)"), placeHolder: tr('Select the "after" snapshot') }
  );
  if (!after) return;

  const noGrouping = tr("No grouping");
  const otherTagKey = tr("Other tag key…");
  const tagKeys = availableTagKeys(before.snapshot, after.snapshot);
  const tagChoice = await vscode.window.showQuickPick([noGrouping, ...tagKeys, otherTagKey], {
    title: tr("Group cost allocation by tag? (optional)"),
    placeHolder: noGrouping,
  });
  // Escape here falls back to "no grouping" rather than aborting the whole
  // flow, unlike an Escape on the two snapshot pickers above — the user has
  // already committed real choices by that point, and "compare with no tag
  // breakdown" is a perfectly good result to fall back to rather than
  // discarding all of it. Same "cancel = sensible default, not abort"
  // precedent as panel.ts's instanceTypePicked handling.
  let groupByTag: string | undefined;
  if (tagChoice && tagChoice !== noGrouping) {
    if (tagChoice === otherTagKey) {
      groupByTag = (await vscode.window.showInputBox({ prompt: tr("Tag key to group by (e.g. team, environment)") }))?.trim() || undefined;
    } else {
      groupByTag = tagChoice;
    }
  }

  await CostTreePanel.createOrShowHistoryComparison(extensionUri, { nameA: before.snapshot.name, nameB: after.snapshot.name, groupByTag });
}

// Gate for cloudcosttree.withUsage: the setting alone never starts making
// real AWS calls — cliRunner.isUsageAwareEnabled() also requires
// hasUsageConsent(), which only this one-time modal can set. Called both at
// activate() (in case the setting was already true — e.g. an older
// settings.json from before this modal existed, or a Settings Sync
// roundtrip — when no onDidChangeConfiguration ever fires for it) and from
// the onDidChangeConfiguration listener above.
async function ensureUsageConsent(): Promise<void> {
  const cfg = vscode.workspace.getConfiguration("cloudcosttree");
  if (!cfg.get<boolean>("withUsage", false) || hasUsageConsent()) return;

  const enable = tr("Enable");
  const choice = await vscode.window.showWarningMessage(
    tr("CloudCostTree: enable usage-aware analysis (Roots)?"),
    {
      modal: true,
      detail:
        tr("This calls your own AWS account — read-only — using the default credential chain the cloudcosttree CLI already uses (environment variables, a shared profile, SSO, or an instance role), inherited from however VS Code itself was launched.\n\nIt enriches Analyze/Compare with real CloudWatch, EC2, RDS, ELBv2, and Lambda data (right-sizing, live Spot pricing, orphaned EBS volumes/snapshots, unassociated Elastic IPs, empty-target-group load balancers, measured NAT/Transit Gateway data transfer, and more). It also reads your Savings Plan and Reserved Instance inventory (savingsplans:DescribeSavingsPlans/DescribeSavingsPlanRates, ec2/rds:DescribeReserved*) to show list price next to your effective rate. All of it is read-only and free to call; it can take noticeably longer than a normal analysis.\n\nCloudCostTree Roots only — on Free this setting is accepted but ignored (you'll see an upgrade note in the panel instead of a failure)."),
    },
    enable
  );

  if (choice === enable) {
    await setUsageConsent(true);
    await CostTreePanel.currentPanel?.refresh();
    return;
  }

  // Cancelled or dismissed: revert the setting at whichever level actually
  // holds the "true" that triggered this, so Settings UI never shows the
  // toggle on while nothing is actually happening underneath it.
  await revertBoolSetting(cfg, "withUsage");
}

// Gate for cloudcosttree.reconcile — same one-time-modal pattern as
// ensureUsageConsent, with one extra thing the user must acknowledge: Cost
// Explorer bills the account $0.01 per request (every other AWS call the
// CLI makes is free), which is why this has its own consent key rather than
// riding on withUsage's.
async function ensureReconcileConsent(): Promise<void> {
  const cfg = vscode.workspace.getConfiguration("cloudcosttree");
  if (!cfg.get<boolean>("reconcile", false) || hasReconcileConsent()) return;

  const enable = tr("Enable");
  const choice = await vscode.window.showWarningMessage(
    tr("CloudCostTree: enable reconciliation against your real bill (Roots)?"),
    {
      modal: true,
      detail:
        tr("This reads AWS Cost Explorer — read-only, your own default credential chain — and shows what AWS actually billed over the last 14 days next to the list-price estimate.\n\nUnlike every other AWS call this extension makes, Cost Explorer bills your account $0.01 per request. Results are cached ~12 hours on disk (~/.cloudcosttree/actuals), so a typical run costs a few cents and repeat runs cost nothing until the cache expires.\n\nNeeds ce:GetCostAndUsage and, for per-EC2-instance detail, ce:GetCostAndUsageWithResources plus your account's Cost Explorer resource-level-data opt-in (without it, reconciliation is at service resolution). CloudCostTree Roots only — on Free this is accepted but ignored."),
    },
    enable
  );

  if (choice === enable) {
    await setReconcileConsent(true);
    await CostTreePanel.currentPanel?.refresh();
    return;
  }
  await revertBoolSetting(cfg, "reconcile");
}

// Gate for cloudcosttree.flowLogs — same one-time-modal pattern. Two things
// the user must acknowledge: reading existing Flow Logs via CloudWatch Logs
// Insights is billed by AWS (~$0.005/GB scanned), and this tool never
// *enables* Flow Logs (that would change their infrastructure and carry its
// own ongoing cost).
async function ensureFlowLogsConsent(): Promise<void> {
  const cfg = vscode.workspace.getConfiguration("cloudcosttree");
  if (!cfg.get<boolean>("flowLogs", false) || hasFlowLogsConsent()) return;

  const enable = tr("Enable");
  const choice = await vscode.window.showWarningMessage(
    tr("CloudCostTree: read VPC Flow Logs for measured data transfer (Roots)?"),
    {
      modal: true,
      detail:
        tr("This reads your infrastructure's *existing* VPC Flow Logs (CloudWatch Logs destination) — read-only, your own default credential chain — to measure the data-transfer dimensions --with-usage's CloudWatch metrics can't isolate: cross-AZ / inter-AZ regional transfer, direct-to-internet egress from public-subnet instances (tiered rate), and inter-region egress. Egress through a NAT Gateway is already measured from CloudWatch and is not double-counted.\n\nIt also fetches AWS's public ip-ranges.json (cached ~7 days) to tell an internet destination apart from another AWS region.\n\nIt never enables Flow Logs. Turning Flow Logs on is a change to your infrastructure and has its own ongoing cost (log ingestion + storage) — that's your call to make in AWS, not something this extension does.\n\nReading them runs CloudWatch Logs Insights queries, which AWS bills at about $0.005 per GB scanned. Needs logs:StartQuery / logs:GetQueryResults and ec2:DescribeFlowLogs / DescribeNetworkInterfaces / DescribeSubnets / DescribeVpcs. Implies usage-aware analysis. CloudCostTree Roots only — on Free this is accepted but ignored."),
    },
    enable
  );

  if (choice === enable) {
    await setFlowLogsConsent(true);
    await CostTreePanel.currentPanel?.refresh();
    return;
  }
  await revertBoolSetting(cfg, "flowLogs");
}

// revertBoolSetting reverts a cloudcosttree boolean setting (withUsage /
// reconcile) back to false at
// whichever scope(s) actually hold "true". Global/Workspace are safe to
// update directly on `cfg` (obtained above with no resource scope), but
// WorkspaceConfiguration#update's own documented @throws list includes
// "configuration to workspace folder when WorkspaceConfiguration is not
// scoped to a resource" -- exactly what `cfg` is, since ensureUsageConsent
// has no particular file/folder to scope it to. A multi-root workspace
// with the setting on at the folder level would otherwise throw here,
// unhandled (the caller does `void ensureUsageConsent()`), leaving the
// toggle stuck on in the UI while cliRunner silently treats it as off.
// Fixed by re-fetching a folder-scoped configuration per workspace folder
// for that one case, so `update` always gets a WorkspaceConfiguration
// that's actually allowed to write at the target it's given. The
// try/catch below is a last-resort safety net on top of that -- so even
// an unanticipated failure here (e.g. no workspace folder settings file
// yet) surfaces as a visible error instead of an unhandled rejection.
async function revertBoolSetting(cfg: vscode.WorkspaceConfiguration, key: string): Promise<void> {
  const inspected = cfg.inspect<boolean>(key);

  if (inspected?.workspaceFolderValue === true) {
    for (const folder of vscode.workspace.workspaceFolders ?? []) {
      const folderCfg = vscode.workspace.getConfiguration("cloudcosttree", folder.uri);
      if (folderCfg.inspect<boolean>(key)?.workspaceFolderValue !== true) continue;
      try {
        await folderCfg.update(key, false, vscode.ConfigurationTarget.WorkspaceFolder);
      } catch (err) {
        void vscode.window.showErrorMessage(
          tr('CloudCostTree: could not revert the "{0}" setting for workspace folder "{1}": {2}. Turn it off manually in Settings to stop seeing this.', key, folder.name, errorMessage(err))
        );
      }
    }
    return;
  }

  const target = inspected?.workspaceValue === true ? vscode.ConfigurationTarget.Workspace : vscode.ConfigurationTarget.Global;
  try {
    await cfg.update(key, false, target);
  } catch (err) {
    void vscode.window.showErrorMessage(
      tr('CloudCostTree: could not revert the "{0}" setting: {1}. Turn it off manually in Settings to stop seeing this.', key, errorMessage(err))
    );
  }
}

function errorMessage(err: unknown): string {
  return cliErrorForDisplay(err instanceof Error ? err.message : String(err));
}

export function deactivate(): void {}

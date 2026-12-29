// The webview UI: renders the cost tree, charts, resource detail/what-if
// panel, and FinOps/policy sections. All data comes from postMessage
// exchanges with panel.ts — this file never talks to the CLI or the
// filesystem directly (the webview sandbox can't anyway).
import { Chart, registerables } from "chart.js";
import { toPng } from "html-to-image";
import type {
  AnalysisResult,
  CommitmentCoverage,
  ComparisonDelta,
  ComparisonResult,
  CostDistributionEntry,
  CostScore,
  DTBucket,
  MeasuredDataTransfer,
  FinOpsRecommendation,
  HistoryCompareResult,
  HistoryResourceDelta,
  HistoryTypeDelta,
  OrgChange,
  OrgDrift,
  OrgDriftRow,
  OrgReport,
  OrgReportGroup,
  OrgReportStack,
  OrgTeamChange,
  PolicyViolation,
  Reconciliation,
  ResourceCostNode,
  ResourceDiffNode,
  ResourceWhatIfNode,
  ScenarioEntry,
  TagGroupCompareResultData,
  TagGroupResourceDelta,
  WhatIfFlag,
  WhatIfResult,
} from "../src/types";
import type { WhatIfFieldDef } from "../src/whatIf";
import { isPreviewNotice } from "../src/cliMessages";
import { addCliTexts, cliText, mark, setBundle, tr, trn } from "../src/l10n";

Chart.register(...registerables);

// Put on the page by panel.ts, before this script.
setBundle((window as unknown as { cctTexts?: Record<string, string> }).cctTexts);

declare function acquireVsCodeApi(): {
  postMessage: (message: unknown) => void;
  getState: () => unknown;
  setState: (state: unknown) => void;
};
const vscode = acquireVsCodeApi();

type AnyResourceNode = ResourceCostNode | ResourceWhatIfNode | ResourceDiffNode;

interface State {
  loading: boolean;
  // Set alongside loading:true whenever the in-flight run passed
  // --with-usage — lets the loading overlay explain why this particular
  // run is taking longer than usual, instead of a generic "Working…".
  pendingWithUsage?: boolean;
  error?: string;
  // Non-fatal notes from the CLI's stderr for the active analysis/
  // comparison (extractNotices, panel.ts) — e.g. --with-usage's Free
  // upgrade nudge, or a missing-credentials/region warning. Dismissible,
  // same UX as state.error, but never implies the report itself failed.
  usageNotices?: string[];
  analysis?: AnalysisResult;
  whatIf?: WhatIfResult;
  comparison?: ComparisonResult;
  // Snapshot-vs-snapshot compare (`history compare`) — a materially
  // different report shape from `comparison` above (that's `diff`'s full
  // tree-shaped report; this is flat before/after aggregates, no tree, no
  // finops/policy section, see types.ts's HistoryCompareResult doc comment)
  // so it gets its own render path entirely (buildHistoryComparisonView),
  // not a branch inside the existing tree/toolbar layout.
  historyComparison?: HistoryCompareResult;
  orgReport?: OrgReport;
  // Set when orgReport came from a saved org-report.json (no CLI run).
  orgReportFile?: string;
  selectedPath?: string;
  // Cached per resource type (ec2, rds, ...), not a single flat list — a
  // flat list meant "once any resource's fields were fetched, every other
  // resource type's what-if form silently reused them," so switching from
  // an EC2 to an RDS resource, say, kept showing EC2's fields (Root volume
  // size) instead of RDS's own (Allocated storage), sending a flag the CLI
  // then rejected as not applying to "rds".
  whatIfFieldsByType: Record<string, WhatIfFieldDef[]>;
  collapsed: Set<string>;
  // Staged multi-resource changes ("--scenario", see panel.ts) — built up
  // by previewing a single resource's change with "Apply What-If" first,
  // then choosing "Add to Scenario" (in the toolbar, only offered for a
  // single-resource preview — see isScenarioResult below) once it's
  // confirmed to look right, rather than staging something blind.
  scenario: ScenarioEntry[];
  // True when whatIf reflects a combined "Run Scenario" report rather than
  // a single-resource "Apply What-If" preview — the toolbar's "Add to
  // Scenario" button (which stages *the* single change currently being
  // previewed) only makes sense in the latter case.
  isScenarioResult: boolean;
  // "⚡ Optimize": whether the checklist panel (buildOptimizePanel) is
  // currently expanded, and which of optimizeEligibleRecs()'s entries (by
  // index into that list, recomputed fresh every render from
  // activeFinOps()) are checked. Reset whenever a fresh analysis or
  // whatIf/scenario result arrives — the eligible list itself is about to
  // change (or the base view is no longer showing), so stale indices could
  // otherwise silently point at the wrong recommendation.
  showOptimize: boolean;
  optimizeChecked: Set<number>;
  // "searchable-select" fields (instance-type/instance-class) store their
  // picked value here instead of only in the DOM, keyed by WhatIfFieldDef.
  // key — unlike every other what-if field, whose value only ever lives in
  // its <input>/<select> element, a searchable-select's round trip through
  // panel.ts's native QuickPick (openInstanceTypePicker ->
  // instanceTypePicked) triggers its own render(), which rebuilds the
  // entire form from scratch (see render()'s `root.innerHTML = ""`) — so
  // without this, the very act of picking a value would wipe it out before
  // collectFlags ever saw it. Cleared whenever the selected resource
  // changes, same as whatIfFieldsByType is scoped per resource type.
  instanceTypePickerValues: Record<string, string>;
}

const state: State = {
  loading: true,
  whatIfFieldsByType: {},
  collapsed: new Set(),
  scenario: [],
  isScenarioResult: false,
  showOptimize: false,
  optimizeChecked: new Set(),
  instanceTypePickerValues: {},
};

let pieChart: Chart | undefined;
let barChart: Chart | undefined;

// ---- message plumbing ----

window.addEventListener("message", (event) => {
  const message = event.data;
  addCliTexts(message.data?.translations);
  switch (message.type) {
    case "loading":
      state.loading = message.loading;
      if (message.loading) state.pendingWithUsage = message.withUsage;
      break;
    case "analysis":
      state.analysis = message.data;
      state.whatIf = undefined;
      state.comparison = undefined;
      state.historyComparison = undefined;
      state.orgReport = undefined;
      state.error = undefined;
      state.selectedPath = undefined;
      state.instanceTypePickerValues = {};
      state.scenario = [];
      state.isScenarioResult = false;
      state.showOptimize = false;
      state.optimizeChecked = new Set();
      state.usageNotices = message.usageNotices;
      break;
    case "whatIfResult":
      state.whatIf = message.data;
      state.isScenarioResult = message.isScenario;
      state.error = undefined;
      state.showOptimize = false;
      state.optimizeChecked = new Set();
      break;
    case "whatIfFields":
      state.whatIfFieldsByType[message.resourceType] = message.fields;
      break;
    case "instanceTypePicked":
      // message.value is undefined when the user cancelled the QuickPick —
      // leave whatever was already picked (or unset) untouched, same
      // no-op-on-cancel behavior as every other field in this form.
      if (message.value !== undefined) {
        state.instanceTypePickerValues[message.field] = message.value;
      }
      break;
    case "scenarioUpdated":
      state.scenario = message.scenario;
      break;
    case "comparison":
      state.comparison = message.data;
      state.analysis = undefined;
      state.whatIf = undefined;
      state.historyComparison = undefined;
      state.orgReport = undefined;
      state.error = undefined;
      state.selectedPath = undefined;
      state.instanceTypePickerValues = {};
      state.usageNotices = message.usageNotices;
      break;
    case "historyComparison":
      state.historyComparison = message.data;
      state.analysis = undefined;
      state.whatIf = undefined;
      state.comparison = undefined;
      state.orgReport = undefined;
      state.error = undefined;
      break;
    case "orgReport":
      state.orgReport = message.data;
      state.orgReportFile = message.savedFile;
      state.historyComparison = undefined;
      state.analysis = undefined;
      state.whatIf = undefined;
      state.comparison = undefined;
      state.error = undefined;
      break;
    case "error":
      state.error = message.message;
      break;
  }
  render();
});

vscode.postMessage({ type: "ready" });

// ---- helpers ----

function usd(value: number): string {
  return `$${value.toFixed(2)}`;
}

function signedUsd(value: number): string {
  const sign = value > 0 ? "+" : value < 0 ? "-" : "";
  return `${sign}$${Math.abs(value).toFixed(2)}`;
}

// monthlyRange reads a node's real measured confidence range (see
// ResourceCostNode.monthly_range_low_usd's own doc comment) — present only
// when --with-usage found real day-to-day CloudWatch variance for this
// exact resource, never an invented +/-X% band. Returns undefined for every
// other node, including a node whose type structurally carries the field
// (ResourceWhatIfNode) but whose backing JSON never sets it.
function monthlyRange(node: AnyResourceNode): { low: number; high: number } | undefined {
  const low = "monthly_range_low_usd" in node ? node.monthly_range_low_usd : undefined;
  const high = "monthly_range_high_usd" in node ? node.monthly_range_high_usd : undefined;
  if (typeof low !== "number" || typeof high !== "number") return undefined;
  return { low, high };
}

// scoreClass maps a Cost Score grade to one of the three severity-derived
// accent colors in main.css (good/fair/poor) — A/B read as healthy, C as a
// middling warning, D/F as the same red used for high-severity findings
// elsewhere in this panel.
function scoreClass(grade: string): string {
  if (grade === "A" || grade === "B") return "cct-score-good";
  if (grade === "C") return "cct-score-fair";
  return "cct-score-poor";
}

function appendScoreTile(wrap: HTMLElement, score: CostScore): void {
  const tile = el("div", "cct-tile");
  tile.appendChild(el("div", "cct-tile-label", tr("Cost Score")));
  const value = el("div", `cct-tile-value ${scoreClass(score.grade)}`, `${score.grade} (${score.numeric}/100)`);
  if (score.breakdown && score.breakdown.length > 0) {
    // Native title tooltip: real subtotals of the same penalty math behind
    // the number (see pkg/score.Compute), not an invented category --
    // hover-to-explain rather than spending permanent panel space on it.
    value.title = score.breakdown.map((e) => `${e.points > 0 ? "-" : ""}${e.points} ${cliText(e.label)} (${e.count})`).join("\n");
  }
  tile.appendChild(value);
  wrap.appendChild(tile);
}

function nodeLabel(node: AnyResourceNode): string {
  const name = node.name?.trim() || node.type;
  return node.count && node.count > 1 ? `${name} ×${node.count}` : name;
}

function nodePath(node: AnyResourceNode, parentPath: string): string {
  return parentPath ? `${parentPath}/${nodeLabel(node)}` : nodeLabel(node);
}

function isWhatIfNode(node: AnyResourceNode): node is ResourceWhatIfNode {
  return "delta_monthly_usd" in node || "not_available" in node;
}

function activeResources(): AnyResourceNode[] {
  if (state.comparison) return state.comparison.current_tree;
  return state.whatIf ? state.whatIf.resources : state.analysis?.resources ?? [];
}

function activeFinOps(): FinOpsRecommendation[] {
  if (state.comparison) return state.comparison.finops?.recommendations ?? [];
  return (state.whatIf ? state.whatIf.finops : state.analysis?.finops)?.recommendations ?? [];
}

// The recommendations "⚡ Optimize" can turn into a what-if scenario entry —
// mirrors pkg/tree.BuildOptimizeChanges' own filter (a Fix must exist: a
// target plus either flags or a deletion), just client-side and without the
// same-target merge that function does server-side (unnecessary here: each
// checked recommendation becomes its own ScenarioEntry, and
// RunWhatIfScenario already applies several entries against the same target
// in sequence just fine — see cmd/cloudcosttree/scenario.go).
function optimizeEligibleRecs(): FinOpsRecommendation[] {
  return activeFinOps().filter((r) => r.target && (r.remove || (r.flags && Object.keys(r.flags).length > 0)));
}

// optimizeTargets splits the targets of rec's resources (target, then
// more_targets) into the ones a scenario can name and how many it can't. The
// CLI says which (unresolved_targets) and tells the others apart with "#N"; an
// older one repeats the target within the line, which doesn't say which
// resource it is.
export function optimizeTargets(rec: FinOpsRecommendation): { targets: string[]; repeated: number } {
  const all = rec.target ? [rec.target, ...(rec.more_targets ?? [])] : [];
  const key = (t: string) => t.trim().toLowerCase(); // as the CLI matches them
  const times = new Map<string, number>();
  for (const t of all) times.set(key(t), (times.get(key(t)) ?? 0) + 1);
  const targets = all.filter((t) => times.get(key(t)) === 1 && !rec.unresolved_targets?.includes(t));
  return { targets, repeated: all.length - targets.length };
}

// resourceCountText is " (3 resources)" for a saving summed over several.
export function resourceCountText(count: number | undefined): string {
  return count !== undefined && count > 1 ? ` ${tr("({0} resources)", count)}` : "";
}

// Whether the active report actually contains a --with-usage-sourced
// finding — not just whether the extension requested the flag. On Free,
// license_gate.go's fetchUsageRecommendations returns before making any AWS
// call at all (just the upgrade note in usageNotices), so state.withUsage
// alone (which only reflects the request) would show the "Usage-aware
// (Roots)" pill even when nothing was actually enriched. Every usage-aware
// rule's message literally embeds the substring "--with-usage" (see
// pkg/finops/rules.go) as part of citing which real AWS call backs it, so
// this is real evidence, not the request's mere presence. Narrow known
// miss: the two headline-number corrections (real Lambda cost, real
// mixed_instances_policy resolution) don't necessarily add a recommendation
// of their own, so a run where only one of those fired and nothing else did
// won't show the pill even though real data was used.
function hasRealUsageData(): boolean {
  return activeFinOps().some((r) => r.recommendation.includes("--with-usage"));
}

// The report's own "tier" field (pkg/tree/export_json.go's tierString) is
// the real, license-derived signal — set from license.IsPro() at build
// time, not guessed from finding/notice text. This replaced an older
// looksLikeFreeTier heuristic that scanned stderr notices and FinOps
// recommendation text for Free-tier-flavored wording: it misread a Free
// run with no such wording anywhere in it (e.g. only specific, non-gated
// findings like a t2->t3/gp2->gp3 suggestion) as Roots, flipping to the
// correct "Free" only once a later action (e.g. "⚡ Optimize") happened to
// surface a generic, gated recommendation.
function isFreeTier(): boolean {
  const tier = state.comparison ? state.comparison.tier : state.whatIf ? state.whatIf.tier : state.analysis?.tier;
  return tier !== "pro";
}

function activeViolations(): PolicyViolation[] {
  if (state.comparison) return state.comparison.policy_violations ?? [];
  return (state.whatIf ? state.whatIf.policy_violations : state.analysis?.policy_violations) ?? [];
}

// with_usage words the assumed-value nudge. A what-if run never reads
// --with-usage; a comparison carries its own flag.
function activeWithUsage(): boolean {
  if (state.comparison) return state.comparison.with_usage ?? false;
  if (state.whatIf) return false;
  return state.analysis?.with_usage ?? false;
}

// assumedVolumeTrailer mirrors pkg/tree/renderer.go's Go function of the
// same name for the console tree — keep the three cases in sync by hand.
//   - Free: nudge to upgrade (--with-usage itself is Roots-gated).
//   - Roots, --with-usage not passed this run: nudge to pass the flag.
//   - Roots, --with-usage passed: the flag is already on, so this resource
//     simply had no real CloudWatch data to use this run.
function assumedVolumeTrailer(node?: AnyResourceNode): string {
  // A size no IaC attribute declares: --with-usage can't measure it either
  // (the CLI console renderer skips the nudge the same way).
  if (node && "assumed_not_measurable" in node && node.assumed_not_measurable) return "";
  if (isFreeTier()) return tr("Add --with-usage for a real number (CloudCostTree Roots).");
  if (!activeWithUsage()) return tr("Add --with-usage to this run for a real number.");
  return tr("No real usage data was available for this resource this run — showing the assumed baseline.");
}

// assumedVolumeResources walks the active tree for every resource priced
// from cost.Breakdown.AssumedVolume's flat assumed-usage-volume fallback
// (see ResourceCostNode.assumed_volume's doc comment) — the tree-mode
// equivalent of activeViolations()/activeFinOps() gathering their own
// findings, just derived from the resource tree itself rather than a
// separate top-level array (there is no separate "assumed volume" JSON
// section, the signal lives on each resource node).
function assumedVolumeResources(): AnyResourceNode[] {
  const out: AnyResourceNode[] = [];
  const walk = (nodes: AnyResourceNode[]) => {
    for (const n of nodes) {
      if ("assumed_volume" in n && n.assumed_volume) out.push(n);
      walk(n.children ?? []);
    }
  };
  walk(activeResources());
  return out;
}

// The words of the CLI's JSON that are shown as they come.
mark("HIGH");
mark("MEDIUM");
mark("LOW");
mark("INFO");
mark("WARN");
mark("ERROR");
mark("DENY");
mark("config");
mark("price");
mark("usage");
mark("unknown");

// What the CLI calls the group of whatever has none; any other name is the
// user's own.
const NO_GROUP = [mark("(untagged)"), mark("(no team)"), mark("(no account)"), mark("(no env)")];

function groupName(name: string): string {
  return NO_GROUP.includes(name) ? tr(name) : name;
}

function stackCount(n: number): string {
  return trn(n, "{0} stack", "{0} stacks", n);
}

function severityColor(severity: string): string {
  switch (severity) {
    case "high":
      return "var(--cct-severity-high)";
    case "medium":
      return "var(--cct-severity-medium)";
    case "low":
      return "var(--cct-severity-low)";
    default:
      return "var(--cct-severity-info)";
  }
}

function violationColor(action: string): string {
  switch (action) {
    case "deny":
    case "error":
      return "var(--cct-severity-high)";
    case "warn":
      return "var(--cct-severity-medium)";
    default:
      return "var(--cct-severity-info)";
  }
}

function findNode(nodes: AnyResourceNode[], path: string, parentPath = ""): AnyResourceNode | undefined {
  for (const node of nodes) {
    const p = nodePath(node, parentPath);
    if (p === path) return node;
    const children = node.children ?? [];
    const found = findNode(children, path, p);
    if (found) return found;
  }
  return undefined;
}

function violationsFor(node: AnyResourceNode): PolicyViolation[] {
  // v.resource is "<name>" or "<name> (<module_path>)" (see
  // pkg/tree/export_policy.go) — startsWith catches both forms, same
  // best-effort matching strategy as recommendationsFor.
  const label = nodeLabel(node);
  return activeViolations().filter((v) => v.resource === label || v.resource.startsWith(`${label} (`));
}

function recommendationsFor(node: AnyResourceNode): FinOpsRecommendation[] {
  const label = nodeLabel(node);
  return activeFinOps().filter((r) => (r.resource ?? "").startsWith(label));
}

// ---- root render ----

function el<K extends keyof HTMLElementTagNameMap>(tag: K, className?: string, text?: string): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function render(): void {
  const root = document.getElementById("root");
  if (!root) return;
  root.innerHTML = "";

  if (state.error) {
    root.appendChild(buildErrorBanner(state.error));
  }

  if (state.usageNotices && state.usageNotices.length > 0) {
    // The auto credential-free-fallback notice (parser.go's
    // retryPlanCredentialFree) means something structurally different from
    // every other notice here (a Free-tier upgrade nudge, a missing-
    // credentials/region --with-usage warning): it's telling you the
    // report itself is a static preview because the real AWS account
    // couldn't be reached, not just that one enrichment was skipped. Split
    // it into its own blue banner instead of blending into the amber
    // "everything's still fine" one.
    const fallbackNotices = state.usageNotices.filter((n) => isPreviewNotice(n));
    const otherNotices = state.usageNotices.filter((n) => !isPreviewNotice(n));
    if (fallbackNotices.length > 0) {
      root.appendChild(buildNoticeBanner(fallbackNotices, "cct-notice-info"));
    }
    if (otherNotices.length > 0) {
      root.appendChild(buildNoticeBanner(otherNotices));
    }
  }

  // Bypasses the toolbar/charts/tree/detail-panel layout entirely: a saved
  // Snapshot only ever retains flat aggregate numbers (no resource tree, no
  // finops/policy section — see HistoryCompareResult's doc comment in
  // types.ts), so none of that layout has anything to show here even if
  // built.
  // Same bypass as the snapshot comparison below: an org report has its own
  // layout (no single resource tree to show).
  if (state.orgReport) {
    root.appendChild(buildOrgReportView(state.orgReport, state.orgReportFile));
    if (state.loading) {
      root.appendChild(el("div", "cct-loading-overlay", tr("Working…")));
    }
    return;
  }

  if (state.historyComparison) {
    root.appendChild(buildHistoryComparisonView(state.historyComparison));
    if (state.loading) {
      root.appendChild(el("div", "cct-loading-overlay", tr("Working…")));
    }
    return;
  }

  if (!state.analysis && !state.comparison) {
    root.appendChild(el("div", "cct-empty", state.loading ? tr("Analyzing…") : tr("No analysis loaded yet.")));
    return;
  }

  root.appendChild(buildToolbar());
  root.appendChild(buildSummary());

  if (!state.comparison && !state.whatIf && state.analysis?.commitment_coverage) {
    root.appendChild(buildCommitmentCoverage(state.analysis.commitment_coverage));
  }
  if (!state.comparison && !state.whatIf && state.analysis?.reconciliation) {
    root.appendChild(buildReconciliation(state.analysis.reconciliation));
  }
  if (!state.comparison && !state.whatIf && state.analysis?.measured_data_transfer) {
    root.appendChild(buildMeasuredDataTransfer(state.analysis.measured_data_transfer));
  }

  if (!state.comparison && state.scenario.length > 0) {
    root.appendChild(buildScenarioBar());
  }

  // Deliberately not gated on !state.whatIf — buildToolbar's own Optimize
  // button is reachable while a previous round's what-if is already active
  // (a t2->t3 fix can reveal a further t3->t4g Graviton fix), so this must
  // stay in sync with that condition or the button toggles to "Hide
  // Optimize" with nothing to hide: clicking it flips state.showOptimize to
  // true, but this check alone used to swallow the panel because state.whatIf
  // was already set from round 1.
  if (!state.comparison && state.showOptimize) {
    root.appendChild(buildOptimizePanel());
  }

  if (state.comparison) {
    root.appendChild(buildComparisonChanges(state.comparison));
  }

  const layout = el("div", "cct-layout");
  const left = el("div", "cct-left");
  left.appendChild(buildCharts());
  left.appendChild(buildTreeSection());
  layout.appendChild(left);

  if (!state.comparison) {
    const right = el("div", "cct-right");
    right.appendChild(state.selectedPath ? buildDetailPanel(state.selectedPath) : buildOverviewPanel());
    layout.appendChild(right);
  }

  root.appendChild(layout);

  if (state.loading) {
    const label = state.pendingWithUsage
      ? tr("Analyzing (calling your AWS account for real usage data — this can take longer)…")
      : tr("Working…");
    root.appendChild(el("div", "cct-loading-overlay", label));
  }
}

function buildErrorBanner(message: string): HTMLElement {
  const banner = el("div", "cct-error");
  banner.appendChild(el("span", "cct-error-message", `⚠️ ${message}`));
  const dismiss = el("button", "cct-error-dismiss", "×");
  dismiss.onclick = () => {
    state.error = undefined;
    render();
  };
  banner.appendChild(dismiss);
  return banner;
}

// Same dismiss-button UX as buildErrorBanner, but for non-fatal CLI notices
// (extractNotices, panel.ts) — --with-usage's Free upgrade nudge, or a
// missing-credentials/region/permission warning — that never mean the
// report itself failed, so they get the amber "medium" severity accent by
// default. variantClass swaps that accent (see buildRender's split-out blue
// "cct-notice-info" for the credential-free-fallback notice specifically).
// Dismissing only clears the notices this particular banner is showing, not
// every notice in state.usageNotices, so dismissing one banner never hides
// the other's.
function buildNoticeBanner(notices: string[], variantClass?: string): HTMLElement {
  const banner = el("div", `cct-notice${variantClass ? " " + variantClass : ""}`);
  for (const notice of notices) {
    banner.appendChild(el("div", "cct-notice-line", `ⓘ ${notice}`));
  }
  const dismiss = el("button", "cct-notice-dismiss", "×");
  dismiss.onclick = () => {
    state.usageNotices = (state.usageNotices ?? []).filter((n) => !notices.includes(n));
    render();
  };
  banner.appendChild(dismiss);
  return banner;
}

function buildToolbar(): HTMLElement {
  const bar = el("div", "cct-toolbar");
  const title = el("div", "cct-title", cliText(state.comparison ? state.comparison.title : state.analysis!.title));
  bar.appendChild(title);

  // Persistent plan indicator — Roots (amber) vs Free (green), regardless of
  // whether this particular run happened to include real --with-usage data
  // (hasRealUsageData() still exists for other UI, e.g. the "Usage-aware"
  // badge notes on individual recommendations).
  if (isFreeTier()) {
    const pill = el("div", "cct-usage-pill cct-usage-pill-free", tr("Free"));
    pill.title = tr("CloudCostTree Free. Upgrade for the full FinOps list, cost guardrails/tag policies, and --with-usage real AWS data.");
    bar.appendChild(pill);
  } else {
    const pill = el("div", "cct-usage-pill", tr("Roots"));
    pill.title = hasRealUsageData()
      ? tr("CloudCostTree Roots — this report includes real CloudWatch/EC2/RDS/ELBv2/Lambda data from your AWS account (--with-usage).")
      : tr("CloudCostTree Roots is active. Enable the with-usage setting to enrich this report with real CloudWatch/EC2/RDS/ELBv2/Lambda data.");
    bar.appendChild(pill);
  }

  const actions = el("div", "cct-actions");

  // Deliberately allowed while state.whatIf is already active (a previous
  // Optimize round applied) — activeFinOps() already reflects the
  // post-scenario recommendation list (e.g. a t2->t3 fix can reveal a
  // further t3->t4g Graviton fix only once t3 is the current state), so a
  // real further optimization should stay reachable without forcing the
  // user back through a fresh analyze. panel.ts's "applyOptimize" handler
  // merges this round's entries into the existing scenario by target
  // rather than replacing it, so the previous round's changes survive.
  if (!state.comparison) {
    const eligible = optimizeEligibleRecs();
    if (eligible.length > 0) {
      const btn = el("button", "cct-btn cct-btn-primary", state.showOptimize ? tr("⚡ Hide Optimize") : tr("⚡ Optimize ({0})", eligible.length));
      btn.title = tr("Auto-build a what-if scenario from the FinOps recommendations below and simulate applying them — reuses the same what-if engine as a manual scenario.");
      btn.onclick = () => {
        if (!state.showOptimize) {
          // Pre-check every fix safe to auto-apply; leave needs-review ones
          // (Graviton, Multi-AZ, an inference-based CPU resize, ...)
          // unchecked, same "offered, not assumed" posture --optimize's own
          // CLI flag uses.
          state.optimizeChecked = new Set(eligible.map((_, i) => i).filter((i) => !eligible[i].needs_review && optimizeTargets(eligible[i]).targets.length > 0));
        }
        state.showOptimize = !state.showOptimize;
        render();
      };
      actions.appendChild(btn);
    }
  }

  if (state.whatIf) {
    const reset = el("button", "cct-btn", tr("Reset What-If"));
    reset.onclick = () => vscode.postMessage({ type: "resetWhatIf" });
    actions.appendChild(reset);

    if (!state.isScenarioResult) {
      const addToScenario = el("button", "cct-btn", tr("＋ Add to Scenario"));
      addToScenario.title = tr("Stage the change you just previewed, then pick another resource and repeat — Run Scenario applies them all together.");
      addToScenario.onclick = () => vscode.postMessage({ type: "addToScenario" });
      actions.appendChild(addToScenario);
    }

    const generate = el("button", "cct-btn", tr("Generate File"));
    generate.title = tr("Write this simulated change into a new folder next to the original. Your original input is never modified, and no dialog is needed.");
    generate.onclick = () => vscode.postMessage({ type: "generateFile" });
    actions.appendChild(generate);
  }

  const refresh = el("button", "cct-btn", tr("↻ Refresh"));
  refresh.onclick = () => vscode.postMessage({ type: "ready" });
  actions.appendChild(refresh);

  for (const format of ["md", "html"] as const) {
    const btn = el("button", "cct-btn", tr("Export {0}", format.toUpperCase()));
    btn.onclick = () => vscode.postMessage({ type: "exportReport", format });
    actions.appendChild(btn);
  }

  const png = el("button", "cct-btn", tr("Export PNG"));
  png.onclick = () => exportPng();
  actions.appendChild(png);

  // Both buttons below only show for a plain analysis, not a comparison:
  // IAM permissions has no single obvious target between a baseline and a
  // current file yet (same reasoning "⚡ Optimize" above uses), and
  // "history save" snapshots one file — a comparison view's baseline AND
  // current file would be ambiguous which one this means.
  if (!state.comparison) {
    // "what IAM permissions does deploying this need" is orthogonal to any
    // cost what-if simulation, always answered against the real input file
    // — not gated on state.whatIf/state.isScenarioResult like "Generate
    // File" above.
    const iamBtn = el("button", "cct-btn", tr("🛡️ Generate IAM Policy"));
    iamBtn.title = tr("Generate the least-privilege IAM policy this deployment needs, without contacting AWS.");
    iamBtn.onclick = () => vscode.postMessage({ type: "generateIAMPolicy" });
    actions.appendChild(iamBtn);

    // All outcome handling (the usage-data question, the name, success/
    // collision/error) is native VS Code UI on the extension-host side
    // (panel.ts's handleSaveSnapshot) — same fire-and-forget shape as the
    // Export buttons above, nothing to await here.
    const save = el("button", "cct-btn", tr("💾 Save Snapshot"));
    save.title = tr("Save this analysis as a history snapshot (cloudcosttree history save) — track cost changes over time with 'history compare'.");
    save.onclick = () => vscode.postMessage({ type: "saveSnapshot" });
    actions.appendChild(save);
  }

  bar.appendChild(actions);
  return bar;
}

async function exportPng(): Promise<void> {
  const target = document.getElementById("root");
  if (!target) return;
  try {
    const dataUrl = await toPng(target, { backgroundColor: getComputedStyle(document.body).getPropertyValue("--vscode-editor-background") || "#1e1e1e" });
    vscode.postMessage({ type: "exportPng", dataUrl });
  } catch (err) {
    state.error = tr("PNG export failed: {0}", err instanceof Error ? err.message : String(err));
    render();
  }
}

function buildSummary(): HTMLElement {
  const wrap = el("div", "cct-summary");

  if (state.comparison) {
    const c = state.comparison;
    const tiles: [string, string][] = [
      [tr("Baseline"), usd(c.baseline_monthly_usd)],
      [tr("Current"), usd(c.current_monthly_usd)],
    ];
    for (const [label, value] of tiles) {
      const tile = el("div", "cct-tile");
      tile.appendChild(el("div", "cct-tile-label", label));
      tile.appendChild(el("div", "cct-tile-value", value));
      wrap.appendChild(tile);
    }
    const deltaTile = el("div", "cct-tile");
    deltaTile.appendChild(el("div", "cct-tile-label", tr("Delta")));
    deltaTile.appendChild(
      el(
        "div",
        `cct-tile-value ${c.delta_monthly_usd > 0 ? "cct-node-delta-up" : c.delta_monthly_usd < 0 ? "cct-node-delta-down" : ""}`,
        `${signedUsd(c.delta_monthly_usd)} (${c.delta_pct >= 0 ? "+" : ""}${c.delta_pct.toFixed(1)}%)`
      )
    );
    wrap.appendChild(deltaTile);
    appendScoreTile(wrap, c.score);
    return wrap;
  }

  const monthly = state.whatIf ? state.whatIf.new_total_usd : state.analysis!.monthly_usd;
  // Real measured ±1σ range on the total (--with-usage only, never invented);
  // only present on a plain analysis, not a what-if projection.
  const rLow = !state.whatIf ? state.analysis!.total_monthly_range_low_usd : undefined;
  const rHigh = !state.whatIf ? state.analysis!.total_monthly_range_high_usd : undefined;
  const monthlyValue = typeof rLow === "number" && typeof rHigh === "number" ? `${usd(monthly)}  (${usd(rLow)}–${usd(rHigh)})` : usd(monthly);
  const stats: [string, string, string?][] = [
    [tr("Monthly"), monthlyValue, typeof rLow === "number" ? tr("±1σ measured usage variance (--with-usage)") : undefined],
    [tr("Daily"), usd(monthly / 30)],
    [tr("Resources"), tr("{0} ({1} billable)", state.analysis!.total_resources, state.analysis!.billable_resources)],
    [tr("Provider"), state.analysis!.provider],
  ];

  const cov = !state.whatIf ? state.analysis!.commitment_coverage : undefined;
  if (cov && typeof cov.whole_stack_effective_monthly_usd === "number") {
    stats.push([
      tr("You pay"),
      usd(cov.whole_stack_effective_monthly_usd),
      tr("list total minus your Savings Plan / RI commitment savings (uncovered resources stay at list)"),
    ]);
  }

  if (state.whatIf) {
    stats.push([tr("Delta"), `${signedUsd(state.whatIf.delta_total_usd)} (${state.whatIf.delta_pct >= 0 ? "+" : ""}${state.whatIf.delta_pct.toFixed(1)}%)`]);
  }

  for (const [label, value, hint] of stats) {
    const tile = el("div", "cct-tile");
    tile.appendChild(el("div", "cct-tile-label", label));
    const v = el("div", "cct-tile-value", value);
    if (hint) v.title = hint;
    tile.appendChild(v);
    wrap.appendChild(tile);
  }
  appendScoreTile(wrap, state.whatIf ? state.whatIf.score : state.analysis!.score);
  return wrap;
}

// ---- commitment coverage (--with-usage: Savings Plan / RI) ----

// buildCommitmentCoverage renders the CLI's commitment_coverage section: the
// account's held Savings Plans / Reserved Instances matched against
// steady-state EC2/RDS, shown as list vs. effective — separate figures,
// never blended into the headline Monthly.
function buildCommitmentCoverage(cov: CommitmentCoverage): HTMLElement {
  const wrap = el("div", "cct-tree-section");
  wrap.appendChild(el("div", "cct-section-title", tr("Commitment Coverage")));

  const rows: [string, string][] = [
    [tr("Steady-state EC2/RDS, list price"), usd(cov.steady_state_list_monthly_usd)],
    [tr("With your commitments applied"), usd(cov.steady_state_effective_monthly_usd)],
    [tr("Your Savings Plans / RIs save"), usd(cov.commitment_savings_monthly_usd)],
  ];
  if (typeof cov.whole_stack_effective_monthly_usd === "number" && typeof cov.whole_stack_list_monthly_usd === "number") {
    rows.push([
      tr("Whole-stack effective total"),
      tr("{0}  (list {1} − {2} commitments)", usd(cov.whole_stack_effective_monthly_usd), usd(cov.whole_stack_list_monthly_usd), usd(cov.commitment_savings_monthly_usd)),
    ]);
  }
  const table = el("div", "cct-kv-table");
  for (const [k, v] of rows) {
    const line = el("div", "cct-field-row");
    line.appendChild(el("span", "cct-field-label", k));
    line.appendChild(el("span", "cct-node-cost", v));
    table.appendChild(line);
  }
  wrap.appendChild(table);

  if (typeof cov.whole_stack_effective_monthly_usd === "number") {
    wrap.appendChild(
      el(
        "div",
        "cct-note",
        tr("Everything outside the covered EC2/RDS units (Lambda, S3, data transfer, autoscaled or uncovered capacity) stays at list price — this is the list total minus only the real commitment savings, not a full effective bill."),
      ),
    );
  }

  if (cov.covered && cov.covered.length > 0) {
    wrap.appendChild(el("div", "cct-section-title", tr("Covered ({0})", cov.covered.length)));
    for (const c of cov.covered) {
      const row = el("div", "cct-field-row");
      row.appendChild(el("span", "cct-field-label", tr("{0}  ×{1} of {2}", c.resource, c.units_covered, c.units_declared)));
      row.appendChild(el("span", "cct-node-cost", tr("list {0} → you pay {1}  ({2})", usd(c.list_monthly_usd), usd(c.effective_monthly_usd), c.source)));
      wrap.appendChild(row);
    }
  }

  if (cov.savings_plans && cov.savings_plans.length > 0) {
    wrap.appendChild(el("div", "cct-section-title", tr("Active Savings Plans")));
    for (const sp of cov.savings_plans) {
      let line = tr("{0} Savings Plan — {1}/month committed", sp.type, usd(sp.commitment_monthly_usd));
      if (sp.ec2_instance_family) line += tr(", {0} family", sp.ec2_instance_family);
      if (sp.expires) line += tr(", expires {0}", sp.expires);
      wrap.appendChild(el("div", "cct-field-row", line));
    }
  }

  return wrap;
}

// ---- reconciliation (--reconcile: estimate vs. real bill) ----

function buildReconciliation(r: Reconciliation): HTMLElement {
  const wrap = el("div", "cct-tree-section");
  wrap.appendChild(el("div", "cct-section-title", tr("Reconciliation — estimate vs. actual")));

  const windowNote = [
    trn(
      r.window_days,
      "Window: last {0} day ({1} to {2}), scaled to a monthly run-rate",
      "Window: last {0} days ({1} to {2}), scaled to a monthly run-rate",
      r.window_days,
      r.window_start,
      r.window_end,
    ),
  ];
  if (r.from_cache) windowNote.push(tr("cached"));
  if (r.resource_level_skipped) {
    windowNote.push(tr("service resolution only (window longer than 14 days — per-instance data isn't retained that far back)"));
  } else if (!r.resource_level_available) {
    windowNote.push(tr("service resolution only (Cost Explorer resource-level data not enabled)"));
  }
  wrap.appendChild(el("div", "cct-note", windowNote.join(" · ")));

  const table = el("div", "cct-kv-table");
  for (const [k, v] of [
    [tr("IaC estimate (list price)"), usd(r.iac_estimate_monthly_usd)],
    [tr("AWS actually billed"), usd(r.actual_monthly_usd)],
    [tr("Delta"), signedUsd(r.actual_monthly_usd - r.iac_estimate_monthly_usd)],
  ] as [string, string][]) {
    const line = el("div", "cct-field-row");
    line.appendChild(el("span", "cct-field-label", k));
    line.appendChild(el("span", "cct-node-cost", v));
    table.appendChild(line);
  }
  wrap.appendChild(table);

  if (r.per_resource && r.per_resource.length > 0) {
    wrap.appendChild(el("div", "cct-section-title", tr("Per EC2 instance ({0})", r.per_resource.length)));
    for (const n of r.per_resource) {
      const row = el("div", "cct-field-row");
      row.appendChild(el("span", "cct-field-label", n.resource));
      row.appendChild(
        el("span", "cct-node-cost", tr("est {0} → actual {1}  (Δ {2})", usd(n.estimate_monthly_usd), usd(n.actual_monthly_usd), signedUsd(n.delta_monthly_usd))),
      );
      wrap.appendChild(row);
    }
  }

  if (r.by_service && r.by_service.length > 0) {
    wrap.appendChild(el("div", "cct-section-title", tr("By service ({0})", r.by_service.length)));
    for (const s of r.by_service) {
      const row = el("div", "cct-field-row");
      row.appendChild(el("span", "cct-field-label", s.service));
      const est = s.in_iac ? usd(s.estimate_monthly_usd) : "—";
      row.appendChild(el("span", "cct-node-cost", tr("est {0} → actual {1}  (Δ {2})", est, usd(s.actual_monthly_usd), signedUsd(s.delta_monthly_usd))));
      wrap.appendChild(row);
    }
  }

  if (r.billed_not_in_iac && r.billed_not_in_iac.length > 0) {
    wrap.appendChild(el("div", "cct-section-title", tr("Billed, not in your IaC ({0})", r.billed_not_in_iac.length)));
    for (const s of r.billed_not_in_iac) {
      const row = el("div", "cct-field-row");
      row.appendChild(el("span", "cct-field-label", s.service));
      row.appendChild(el("span", "cct-node-cost", tr("{0}/month", usd(s.actual_monthly_usd))));
      wrap.appendChild(row);
    }
  }

  const d = r.drift;
  if (d && ((d.by_service && d.by_service.length > 0) || (d.top_resources && d.top_resources.length > 0))) {
    wrap.appendChild(el("div", "cct-section-title", tr("Drift breakdown — where the delta comes from")));

    let head = tr("Total drift: {0}/month", signedUsd(d.total_drift_monthly_usd));
    if (d.direction !== "on_track" && r.iac_estimate_monthly_usd > 0) {
      const pct = Math.abs(Math.round(d.drift_pct_of_estimate));
      head += `  ${d.total_drift_monthly_usd < 0 ? tr("(actual is {0}% below the estimate)", pct) : tr("(actual is {0}% above the estimate)", pct)}`;
    }
    wrap.appendChild(el("div", "cct-note", head));

    for (const s of d.by_service ?? []) {
      const row = el("div", "cct-field-row");
      row.appendChild(el("span", "cct-field-label", s.service));
      const est = s.in_iac ? usd(s.estimate_monthly_usd) : "—";
      row.appendChild(
        el("span", "cct-node-cost", tr("est {0} → actual {1}  (Δ {2})  {3}", est, usd(s.actual_monthly_usd), signedUsd(s.delta_monthly_usd), s.class)),
      );
      wrap.appendChild(row);
    }
    if (d.on_track_service_count > 0) {
      wrap.appendChild(
        el(
          "div",
          "cct-note",
          trn(
            d.on_track_service_count,
            "{0} more service within the noise threshold (net {1})",
            "{0} more services within the noise threshold (net {1})",
            d.on_track_service_count,
            signedUsd(d.on_track_net_monthly_usd),
          ),
        ),
      );
    }

    if (d.top_resources && d.top_resources.length > 0) {
      wrap.appendChild(el("div", "cct-section-title", tr("Top resources by drift ({0})", d.top_resources.length)));
      for (const n of d.top_resources) {
        const row = el("div", "cct-field-row");
        const label = n.resource_id && n.resource_id !== n.resource ? `${n.resource} / ${n.resource_id}` : n.resource;
        row.appendChild(el("span", "cct-field-label", label));
        row.appendChild(
          el("span", "cct-node-cost", tr("est {0} → actual {1}  (Δ {2})", usd(n.estimate_monthly_usd), usd(n.actual_monthly_usd), signedUsd(n.delta_monthly_usd))),
        );
        wrap.appendChild(row);
      }
    }

    wrap.appendChild(
      el(
        "div",
        "cct-note",
        tr("unmodeled-service = real charges your IaC doesn't describe · under-estimate = usage dimensions list price doesn't cover · over-estimate = usually Savings Plans / RIs / credits"),
      ),
    );
  }

  if (r.tag_key) {
    wrap.appendChild(el("div", "cct-section-title", tr("By cost-allocation tag: {0}", r.tag_key)));
    if (!r.by_tag || r.by_tag.length === 0) {
      wrap.appendChild(
        el("div", "cct-note", tr('Cost Explorer returned nothing for "{0}" — activate it as a cost-allocation tag in the AWS billing console (can take ~24h to backfill).', r.tag_key)),
      );
    } else {
      for (const tg of r.by_tag) {
        const row = el("div", "cct-field-row");
        row.appendChild(el("span", "cct-field-label", groupName(tg.value || "(untagged)")));
        const est = tg.in_iac ? usd(tg.estimate_monthly_usd) : "—";
        row.appendChild(el("span", "cct-node-cost", tr("est {0} → actual {1}  (Δ {2})", est, usd(tg.actual_monthly_usd), signedUsd(tg.delta_monthly_usd))));
        wrap.appendChild(row);
      }
    }
  }

  return wrap;
}

// ---- cross-AZ data transfer (--flow-logs: measured from VPC Flow Logs) ----

function buildMeasuredDataTransfer(m: MeasuredDataTransfer): HTMLElement {
  const wrap = el("div", "cct-tree-section");
  wrap.appendChild(el("div", "cct-section-title", tr("Measured data transfer — from VPC Flow Logs")));
  wrap.appendChild(
    el(
      "div",
      "cct-note",
      trn(
        Math.round(m.window_days),
        "Window: last {0} day, scaled to a monthly run-rate · folded into the headline total and its ±1σ range",
        "Window: last {0} days, scaled to a monthly run-rate · folded into the headline total and its ±1σ range",
        Math.round(m.window_days),
      ),
    ),
  );

  appendDTBucket(wrap, tr("Cross-AZ / inter-AZ (regional)"), m.cross_az);
  appendDTBucket(wrap, tr("Direct-to-internet via Internet Gateway"), m.igw_egress);
  appendDTBucket(wrap, tr("Inter-region egress"), m.inter_region);

  const grand =
    (m.cross_az?.total_monthly_usd ?? 0) +
    (m.igw_egress?.total_monthly_usd ?? 0) +
    (m.inter_region?.total_monthly_usd ?? 0);
  const total = el("div", "cct-field-row");
  total.appendChild(el("span", "cct-field-label", tr("Total measured data transfer")));
  total.appendChild(el("span", "cct-node-cost", tr("{0}/month", usd(grand))));
  wrap.appendChild(total);

  for (const cav of m.caveats ?? []) {
    wrap.appendChild(el("div", "cct-note", cliText(cav)));
  }
  return wrap;
}

function appendDTBucket(wrap: HTMLElement, title: string, b: DTBucket | undefined): void {
  if (!b) return;
  wrap.appendChild(el("div", "cct-field-subtitle", title));
  for (const n of b.per_resource ?? []) {
    const row = el("div", "cct-field-row");
    row.appendChild(el("span", "cct-field-label", n.resource));
    row.appendChild(el("span", "cct-node-cost", tr("{0} → {1}/month", gb(n.gb), usd(n.monthly_usd))));
    wrap.appendChild(row);
  }
  for (const d of b.by_destination ?? []) {
    const row = el("div", "cct-field-row");
    row.appendChild(el("span", "cct-field-label", `→ ${d.region}`));
    row.appendChild(el("span", "cct-node-cost", tr("{0} → {1}/month", gb(d.gb), usd(d.monthly_usd))));
    wrap.appendChild(row);
  }
  if ((b.unattributed_gb ?? 0) > 0) {
    const row = el("div", "cct-field-row");
    row.appendChild(el("span", "cct-field-label", tr("(unattributed — sending ENI not in this IaC)")));
    row.appendChild(el("span", "cct-node-cost", tr("{0} → {1}/month", gb(b.unattributed_gb ?? 0), usd(b.unattributed_monthly_usd ?? 0))));
    wrap.appendChild(row);
  }
  const sub = el("div", "cct-field-row");
  sub.appendChild(el("span", "cct-field-label", tr("Subtotal")));
  sub.appendChild(el("span", "cct-node-cost", tr("{0} → {1}/month", gb(b.total_gb), usd(b.total_monthly_usd))));
  wrap.appendChild(sub);
}

function gb(v: number): string {
  return v >= 1024 ? `${(v / 1024).toFixed(2)} TB` : `${v.toFixed(1)} GB`;
}

// ---- history compare (snapshot vs snapshot) ----

function deltaClass(delta: number): string {
  return delta > 0 ? "cct-node-delta-up" : delta < 0 ? "cct-node-delta-down" : "";
}

function buildHistoryComparisonView(data: HistoryCompareResult): HTMLElement {
  const wrap = el("div", "cct-tree-section");
  wrap.appendChild(buildHistoryComparisonSummary(data));

  if (data.result.catalog_changed) {
    const note = el("div", "cct-notice cct-notice-info");
    note.appendChild(
      el(
        "div",
        "cct-notice-line",
        tr('ⓘ The AWS price catalog was also refreshed between these snapshots — some "Changed" deltas below may be a rate change, not a config change.')
      )
    );
    wrap.appendChild(note);
  }

  appendHistoryTypeSection(wrap, data.result.by_type ?? []);
  appendHistoryDeltaSection(wrap, tr("Added"), data.result.added ?? []);
  appendHistoryDeltaSection(wrap, tr("Removed"), data.result.removed ?? []);
  appendHistoryDeltaSection(wrap, tr("Changed"), data.result.changed ?? []);

  if (data.by_tag) {
    wrap.appendChild(buildAllocationByTagSection(data.by_tag));
  }

  return wrap;
}

function buildHistoryComparisonSummary(data: HistoryCompareResult): HTMLElement {
  const wrap = el("div", "cct-summary");
  const r = data.result;

  const beforeTile = el("div", "cct-tile");
  beforeTile.appendChild(el("div", "cct-tile-label", tr("Before ({0})", data.before.name)));
  beforeTile.appendChild(el("div", "cct-tile-value", usd(r.total_before)));
  wrap.appendChild(beforeTile);

  const afterTile = el("div", "cct-tile");
  afterTile.appendChild(el("div", "cct-tile-label", tr("After ({0})", data.after.name)));
  afterTile.appendChild(el("div", "cct-tile-value", usd(r.total_after)));
  wrap.appendChild(afterTile);

  const deltaTile = el("div", "cct-tile");
  deltaTile.appendChild(el("div", "cct-tile-label", tr("Delta")));
  deltaTile.appendChild(
    el("div", `cct-tile-value ${deltaClass(r.total_delta)}`, `${signedUsd(r.total_delta)} (${r.total_delta_pct >= 0 ? "+" : ""}${r.total_delta_pct.toFixed(1)}%)`)
  );
  wrap.appendChild(deltaTile);

  const scoreTile = el("div", "cct-tile");
  scoreTile.appendChild(el("div", "cct-tile-label", tr("Cost Score")));
  scoreTile.appendChild(
    el("div", `cct-tile-value ${scoreClass(r.grade_after)}`, `${r.grade_before} (${r.score_before}) → ${r.grade_after} (${r.score_after})`)
  );
  wrap.appendChild(scoreTile);

  return wrap;
}

// ---- organization report ----

let orgCharts: Chart[] = [];

// orgGroupCost is a team/account/env cost label: "not estimated" when every
// stack in it failed (there is no figure, not a $0 one), "≥" when something
// was left out (a failed or unpriced stack).
export function orgGroupCost(g: OrgReportGroup): string {
  if (g.stacks > 0 && g.stacks_failed === g.stacks) return tr("not estimated");
  return `${g.lower_bound ? "≥ " : ""}${usd(g.monthly)}`;
}

export function orgBudgetText(budget: number | undefined, status: string | undefined, pct: number | undefined): string {
  if (budget === undefined) return "";
  const p = pct === undefined ? "" : ` (${pct.toFixed(1)}%)`;
  switch (status) {
    case "over":
      return tr("OVER budget {0}", usd(budget)) + p;
    case "incomplete":
      return pct === undefined
        ? tr("budget {0} (incomplete: not every cost is known)", usd(budget))
        : tr("budget {0} (≥ {1}%, incomplete: not every cost is known)", usd(budget), pct.toFixed(1));
    default:
      return tr("budget {0}", usd(budget)) + p;
  }
}

export function orgStackCost(s: OrgReportStack): string {
  if (s.status !== "ok" || s.monthly === undefined) return tr("not estimated");
  if (s.unpriced_count === undefined) return tr("{0} (unpriced unknown)", usd(s.monthly));
  if (s.unpriced_count > 0) return tr("≥ {0} ({1} unpriced)", usd(s.monthly), s.unpriced_count);
  return (s.sam_not_priced || s.loops_not_priced ? "≥ " : "") + usd(s.monthly);
}

// Where a stack's figure comes from, as the CLI's JSON names it.
mark("live");
mark("snapshot");

export function orgStackSource(s: OrgReportStack): string {
  if (s.source !== "snapshot" || s.age_days === undefined) {
    const w: string[] = [];
    if (s.credential_free) w.push(tr("no AWS creds"));
    if (s.assumed_volume) w.push(tr("assumed usage"));
    if (s.stand_in_data) w.push(tr("stand-in data"));
    if (s.sam_not_priced) w.push(tr("SAM not priced"));
    if (s.loops_not_priced) w.push(tr("loops not priced"));
    if (s.notes?.length) w.push(tr("see notes"));
    return [tr(s.source), ...w].join(" · ");
  }
  const age = s.age_days === 0 ? tr("snapshot, today") : trn(s.age_days, "snapshot, {0} day old", "snapshot, {0} days old", s.age_days);
  return s.stale ? `${age} ${tr("(stale)")}` : age;
}

// The same warnings the CLI prints under the summary (render.go detailLines),
// failed stacks first.
export function orgNoticeLines(t: OrgReport["totals"]): string[] {
  const lines: string[] = [];
  if (t.stacks_failed > 0) {
    lines.push(
      trn(
        t.stacks_failed,
        "{0} stack could not be estimated and is left out of every total (never counted as $0). Its error is below.",
        "{0} stacks could not be estimated and are left out of every total (never counted as $0). Their errors are below.",
        t.stacks_failed,
      ),
    );
  }
  if (t.unpriced_resources > 0) {
    lines.push(
      trn(
        t.unpriced_resources,
        "{0} resource has no price for its configuration and is left out of the totals.",
        "{0} resources have no price for their configuration and are left out of the totals.",
        t.unpriced_resources,
      ),
    );
  }
  if (t.stacks_stale > 0) {
    lines.push(trn(t.stacks_stale, "{0} snapshot is stale (older than the allowed age).", "{0} snapshots are stale (older than the allowed age).", t.stacks_stale));
  }
  if ((t.stacks_credential_free ?? 0) > 0) {
    lines.push(
      trn(
        t.stacks_credential_free,
        "{0} stack was estimated without AWS credentials (a credential-free preview of the plan); run with credentials for the full plan.",
        "{0} stacks were estimated without AWS credentials (a credential-free preview of the plan); run with credentials for the full plan.",
        t.stacks_credential_free,
      ),
    );
  }
  if ((t.stacks_stand_in_data ?? 0) > 0) {
    lines.push(
      trn(
        t.stacks_stand_in_data!,
        "{0} stack used stand-in values for some data lookups, for lack of AWS credentials; its card below says which.",
        "{0} stacks used stand-in values for some data lookups, for lack of AWS credentials; each one's card below says which.",
        t.stacks_stand_in_data!,
      ),
    );
  }
  if ((t.stacks_sam_not_priced ?? 0) > 0) {
    lines.push(
      trn(
        t.stacks_sam_not_priced!,
        "{0} stack has SAM resources (AWS::Serverless::*) that are not priced and are left out of the totals; its card below names them.",
        "{0} stacks have SAM resources (AWS::Serverless::*) that are not priced and are left out of the totals; each one's card below names them.",
        t.stacks_sam_not_priced!,
      ),
    );
  }
  if ((t.stacks_loops_not_priced ?? 0) > 0) {
    lines.push(
      trn(
        t.stacks_loops_not_priced!,
        "{0} stack has template loops (Fn::ForEach) over something not known before the deploy, which are left out of the totals; its card below names them.",
        "{0} stacks have template loops (Fn::ForEach) over something not known before the deploy, which are left out of the totals; each one's card below names them.",
        t.stacks_loops_not_priced!,
      ),
    );
  }
  if ((t.stacks_with_notes ?? 0) > 0) {
    lines.push(
      trn(
        t.stacks_with_notes!,
        '{0} stack has something in its "usage:" or "params:" file that changed nothing or isn\'t known; its card below says what.',
        '{0} stacks have something in their "usage:" or "params:" file that changed nothing or isn\'t known; each one\'s card below says what.',
        t.stacks_with_notes!,
      ),
    );
  }
  if ((t.stacks_assumed_volume ?? 0) > 0) {
    lines.push(
      trn(
        t.stacks_assumed_volume,
        '{0} stack prices some usage-billed resources (Lambda, SQS, SNS, API Gateway, CloudFront...) from an assumed monthly volume; give it a "usage:" file for real figures.',
        '{0} stacks price some usage-billed resources (Lambda, SQS, SNS, API Gateway, CloudFront...) from an assumed monthly volume; give them a "usage:" file for real figures.',
        t.stacks_assumed_volume,
      ),
    );
  }
  return lines;
}

// ---- org report: month over month (--store) and billed vs estimate (--reconcile) ----
// Mirrors trend_render.go and drift.go, so the panel reads like the report.

// orgSignedUsd is "+$12.00" / "-$12.00" / "$0.00" (half a cent counts as 0).
export function orgSignedUsd(v: number): string {
  if (v > 0.004) return `+${usd(v)}`;
  if (v < -0.004) return `-${usd(-v)}`;
  return usd(0);
}

function pctSuffix(pct: number | undefined): string {
  return pct === undefined ? "" : ` (${pct >= 0 ? "+" : ""}${pct.toFixed(1)}%)`;
}

function incompleteSuffix(incomplete: boolean | undefined): string {
  return incomplete ? tr(", incomplete") : "";
}

export function orgChangeText(c: OrgChange | undefined): string {
  if (!c) return "—";
  return `${orgSignedUsd(c.delta)}${pctSuffix(c.delta_pct)}${incompleteSuffix(c.incomplete)}`;
}

export function orgTeamChangeText(tc: OrgTeamChange): string {
  if (tc.removed) return tr("no stack this month");
  if (tc.new) return tr("new");
  if (tc.current === undefined) return tr("not estimated this month");
  if (tc.previous === undefined || tc.delta === undefined) return tr("not estimated the previous month");
  return `${orgSignedUsd(tc.delta)}${pctSuffix(tc.delta_pct)}${incompleteSuffix(tc.incomplete)}`;
}

// The CLI's reports write a trend's months the same way ("Dec 2026"); in
// another language, the way that language abbreviates them.
const MONTHS = [
  mark("Jan {0}"),
  mark("Feb {0}"),
  mark("Mar {0}"),
  mark("Apr {0}"),
  mark("May {0}"),
  mark("Jun {0}"),
  mark("Jul {0}"),
  mark("Aug {0}"),
  mark("Sep {0}"),
  mark("Oct {0}"),
  mark("Nov {0}"),
  mark("Dec {0}"),
];

export function orgMonthLabel(m: string): string {
  const match = /^(\d{4})-(\d{2})$/.exec(m);
  if (!match) return m;
  const i = Number(match[2]) - 1;
  return i >= 0 && i < 12 ? tr(MONTHS[i], match[1]) : m;
}

export function orgTrendLines(rep: OrgReport): string[] {
  const t = rep.trend;
  if (!t) return [];
  const lines: string[] = [];
  if (t.since_prev_month) lines.push(tr("Change vs {0}: {1}", orgMonthLabel(t.since_prev_month.from_month), orgChangeText(t.since_prev_month)));
  if (t.since_last && (!t.since_prev_month || Date.parse(t.since_last.from) !== Date.parse(t.since_prev_month.from))) {
    lines.push(tr("Change since the last report ({0}): {1}", t.since_last.from.slice(0, 10), orgChangeText(t.since_last)));
  }
  if (!t.since_last) lines.push(tr("First report in the store: the trend starts with the next run"));
  return lines;
}

// orgTrendNotes: savedFile says whether the report was opened from a file
// (it was written without --store) or run by the panel (which never
// passes --store, so the trend never piles up a report per panel open).
export function orgTrendNotes(rep: OrgReport, savedFile: boolean): string[] {
  const t = rep.trend;
  if (!t) {
    return [
      savedFile
        ? tr("No month-over-month trend: this report was written without --store.")
        : tr("No month-over-month trend here: the panel runs the report without --store, so opening it never adds a report to your history. To see the trend, open the org-report.json of a run with --store (CloudCostTree: Open Saved Organization Report), e.g. the weekly workflow's."),
    ];
  }
  const notes = [tr("Trend: each month is that month's latest report in the store ({0}); this report is the current month's.", t.store)];
  if (t.months.some((m) => m.change?.incomplete) || t.since_last?.incomplete) {
    notes.push(tr('A change marked "incomplete" compares a report that left costs out (a failed stack, an unpriced resource or an old snapshot): part of the difference can be what was left out.'));
  }
  if ((t.skipped ?? []).length > 0) {
    notes.push(
      trn(
        t.skipped!.length,
        "{0} file in the store was not used: {1}.",
        "{0} files in the store were not used: {1}.",
        t.skipped!.length,
        t.skipped!.map(cliText).join("; "),
      ),
    );
  }
  return notes;
}

export function orgDriftStatusText(r: OrgDriftRow): string {
  switch (r.status) {
    case "on-track":
      return tr("on track");
    case "under-estimate":
      return tr("billed more than estimated");
    case "over-estimate":
      return tr("billed less than estimated");
    case "no-estimate":
      return tr("not estimated (every stack failed)");
    case "no-tagged-spend":
      return tr("no spend with this tag value");
    case "not-visible":
      return tr("no spend seen: none, or not visible to these credentials");
    case "unmodeled":
      return tr("billed, no team uses this value");
  }
  return r.status;
}

export function orgDriftDiffText(r: OrgDriftRow): string {
  if (r.delta === undefined) return "—";
  return `${orgSignedUsd(r.delta)}${pctSuffix(r.delta_pct)}${incompleteSuffix(r.incomplete)}`;
}

// orgDriftWindow is "2026-11-15 to 2026-12-14, 30 days" (end is exclusive).
export function orgDriftWindow(d: OrgDrift): string {
  let last = d.end;
  const end = Date.parse(`${d.end}T00:00:00Z`);
  if (!Number.isNaN(end)) last = new Date(end - 86400000).toISOString().slice(0, 10);
  return trn(d.days, "{0} to {1}, {2} day", "{0} to {1}, {2} days", d.start, last, d.days);
}

export function orgDriftLine(d: OrgDrift): string {
  const rows = [...(d.teams ?? []), ...d.accounts];
  const compared = rows.filter((r) => r.delta !== undefined).length;
  const off = rows.filter((r) => r.status === "under-estimate" || r.status === "over-estimate").length;
  const what =
    compared === 0
      ? tr("nothing to compare yet, no team or account has both figures (see the notes)")
      : off === 0
        ? trn(compared, "the {0} team or account with both figures is on track", "all {0} teams and accounts with both figures are on track", compared)
        : trn(off, "{0} team or account off by more than max($1, 3%)", "{0} teams and accounts off by more than max($1, 3%)", off);
  return tr("Billed vs estimate (Cost Explorer, {0}): {1}", orgDriftWindow(d), what);
}

export function orgDriftNotes(d: OrgDrift): string[] {
  const w = orgDriftWindow(d);
  const notes = [
    tr("Billed is Cost Explorer's unblended cost over {0}, scaled to a 30.44-day month: what AWS charged, after any credits and discounts on the bill. The estimate is list price from each stack's IaC; spend no stack describes (resources made by hand, data transfer, support) is billed but never estimated.", w),
    trn(
      d.cost_explorer_requests,
      "Reading it took {0} Cost Explorer request, which AWS charges at $0.01.",
      "Reading it took {0} Cost Explorer requests, which AWS charges at $0.01 each.",
      d.cost_explorer_requests,
    ),
  ];
  if (d.tag_not_on_bill) {
    notes.push(tr('No spend in the window carries the tag "{0}". Cost Explorer only shows a tag after it is activated as a cost-allocation tag (Billing → Cost allocation tags), and only from then on.', d.tag_key ?? ""));
  }
  if (d.only_account) {
    notes.push(tr("Cost Explorer returned spend only for account {0}, the credentials' own. Either the other accounts had no spend in the window, or these are a member account's credentials, which only see their own account; run with the management (payer) account's to know which.", d.only_account));
  }
  if ((d.not_account_ids ?? []).length > 0) {
    notes.push(tr("Not compared per account (not a 12-digit AWS account ID): {0}.", d.not_account_ids!.join(", ")));
  }
  if (d.aws_estimated_days) notes.push(tr("AWS still marks some of the window's most recent days as estimated; those amounts can change."));
  return notes;
}

function orgTrendSection(wrap: HTMLElement, rep: OrgReport): void {
  const t = rep.trend;
  if (!t || t.months.length === 0) return;
  wrap.appendChild(el("div", "cct-section-title", tr("Month over month")));
  for (const line of orgTrendLines(rep)) wrap.appendChild(el("div", "cct-card-body", line));
  const months = el("div", "cct-list");
  for (const m of t.months) {
    const card = el("div", "cct-card");
    const header = el("div", "cct-card-header");
    header.appendChild(el("span", "cct-card-resource", orgMonthLabel(m.month)));
    header.appendChild(el("span", "cct-card-savings", `${m.lower_bound ? "≥ " : ""}${usd(m.monthly)}`));
    card.appendChild(header);
    card.appendChild(el("div", "cct-card-body", tr("Change: {0}", orgChangeText(m.change))));
    months.appendChild(card);
  }
  wrap.appendChild(months);
  if (t.since_prev_month && t.teams.length > 0) {
    const prev = orgMonthLabel(t.since_prev_month.from_month);
    wrap.appendChild(el("div", "cct-section-title", tr("By team, vs {0}", prev)));
    const teams = el("div", "cct-list");
    for (const tc of t.teams) {
      const card = el("div", "cct-card");
      const header = el("div", "cct-card-header");
      header.appendChild(el("span", "cct-card-resource", groupName(tc.team)));
      header.appendChild(el("span", "cct-card-savings", orgTeamChangeText(tc)));
      card.appendChild(header);
      card.appendChild(el("div", "cct-card-body", tr("This month: {0} · {1}: {2}", tc.current === undefined ? "—" : usd(tc.current), prev, tc.previous === undefined ? "—" : usd(tc.previous))));
      teams.appendChild(card);
    }
    wrap.appendChild(teams);
  }
}

function orgDriftSection(wrap: HTMLElement, d: OrgDrift): void {
  wrap.appendChild(el("div", "cct-section-title", tr("Billed vs estimate")));
  wrap.appendChild(el("div", "cct-card-body", orgDriftLine(d)));
  const list = el("div", "cct-list");
  const row = (label: string, r: OrgDriftRow) => {
    const off = r.status === "under-estimate" || r.status === "over-estimate";
    const card = el("div", off ? "cct-card cct-card-alert" : "cct-card");
    const header = el("div", "cct-card-header");
    header.appendChild(el("span", "cct-card-resource", label));
    header.appendChild(el("span", off ? "cct-org-error" : "cct-card-savings", orgDriftStatusText(r)));
    card.appendChild(header);
    const est = r.estimate === undefined ? "—" : `${r.incomplete ? "≥ " : ""}${usd(r.estimate)}`;
    card.appendChild(el("div", "cct-card-body", tr("Estimate {0} · Billed {1} · Difference {2}", est, r.billed === undefined ? "—" : usd(r.billed), orgDriftDiffText(r))));
    list.appendChild(card);
  };
  for (const r of d.teams ?? []) {
    const team = tr("Team {0}", groupName(r.key));
    row(r.tag_value && r.tag_value !== r.key ? `${team} (tag ${d.tag_key}=${r.tag_value})` : team, r);
  }
  for (const r of d.other_tag_values ?? []) row(`${d.tag_key}=${r.tag_value ?? r.key}`, r);
  if (d.untagged_billed !== undefined) {
    const card = el("div", "cct-card");
    const header = el("div", "cct-card-header");
    header.appendChild(el("span", "cct-card-resource", tr("(untagged)")));
    header.appendChild(el("span", "cct-card-savings", usd(d.untagged_billed)));
    card.appendChild(header);
    card.appendChild(el("div", "cct-card-body", tr('Spend without the tag "{0}"', d.tag_key ?? "")));
    list.appendChild(card);
  }
  for (const r of d.accounts) row(tr("Account {0}", groupName(r.key)), r);
  wrap.appendChild(list);
}

function buildOrgReportView(rep: OrgReport, savedFile?: string): HTMLElement {
  const wrap = el("div", "cct-tree-section");

  const bar = el("div", "cct-toolbar");
  bar.appendChild(el("div", "cct-title", rep.name));
  const actions = el("div", "cct-actions");
  const open = el("button", "cct-btn cct-btn-primary", tr("Open HTML report"));
  open.title = savedFile
    ? tr("Open the index.html saved next to this org-report.json in your browser")
    : tr("Write the static report (index.html + org-report.json) next to the org file and open it in your browser");
  open.onclick = () => vscode.postMessage({ type: "openOrgReportHtml" });
  if (!savedFile) {
    // A saved report is already a file; saving re-runs the org file.
    const save = el("button", "cct-btn", tr("Save report…"));
    save.title = tr("Save the report wherever you choose: HTML (one self-contained file, opens offline), JSON, CSV or Markdown");
    save.onclick = () => vscode.postMessage({ type: "saveOrgReport" });
    actions.appendChild(save);
  }
  actions.appendChild(open);
  bar.appendChild(actions);
  wrap.appendChild(bar);

  const t = rep.totals;
  const tiles = el("div", "cct-summary");
  const tile = (label: string, value: string, alert = false) => {
    const node = el("div", alert ? "cct-tile cct-tile-alert" : "cct-tile");
    node.appendChild(el("div", "cct-tile-label", label));
    node.appendChild(el("div", "cct-tile-value", value));
    tiles.appendChild(node);
  };
  tile(trn(t.stacks, "Monthly cost ({0} of {1} stack)", "Monthly cost ({0} of {1} stacks)", t.stacks_ok, t.stacks), `${t.lower_bound ? "≥ " : ""}${usd(t.monthly)}`);
  tile(tr("Potential savings / month"), usd(t.potential_savings));
  tile(tr("Stacks failed"), String(t.stacks_failed), t.stacks_failed > 0);
  tile(tr("Teams over budget"), String(t.over_budget_teams), t.over_budget_teams > 0);
  wrap.appendChild(tiles);

  const notices = orgNoticeLines(t);
  if (notices.length > 0) {
    const note = el("div", "cct-notice");
    for (const line of notices) note.appendChild(el("div", "cct-notice-line", `⚠ ${line}`));
    wrap.appendChild(note);
  }

  const charts = el("div", "cct-charts");
  const specs: { id: string; title: string; groups: OrgReportGroup[] }[] = [
    { id: "cct-org-team", title: tr("Monthly cost by team"), groups: rep.by_team },
    { id: "cct-org-account", title: tr("Monthly cost by account"), groups: rep.by_account },
    { id: "cct-org-env", title: tr("Monthly cost by environment"), groups: rep.by_env },
  ];
  for (const spec of specs) {
    const box = el("div", "cct-chart-box");
    box.style.height = `${Math.max(160, 70 + spec.groups.length * BAR_ROW_PX)}px`;
    box.appendChild(el("div", "cct-chart-title", spec.title));
    const canvas = el("canvas", "cct-chart-canvas");
    canvas.id = spec.id;
    box.appendChild(canvas);
    charts.appendChild(box);
  }
  wrap.appendChild(charts);
  setTimeout(() => renderOrgCharts(specs), 0);

  orgTrendSection(wrap, rep);
  if (rep.drift) orgDriftSection(wrap, rep.drift);

  appendOrgGroups(wrap, tr("Teams"), rep.by_team, true);
  appendOrgGroups(wrap, tr("Accounts"), rep.by_account, false);
  appendOrgGroups(wrap, tr("Environments"), rep.by_env, false);

  wrap.appendChild(el("div", "cct-section-title", tr("Stacks ({0})", rep.stacks.length)));
  const stacks = el("div", "cct-list");
  for (const s of rep.stacks) {
    const failed = s.status !== "ok";
    const card = el("div", failed || s.budget_status === "over" ? "cct-card cct-card-alert" : "cct-card");
    const header = el("div", "cct-card-header");
    header.appendChild(el("span", "cct-card-resource", s.name));
    header.appendChild(el("span", failed ? "cct-org-error" : "cct-card-savings", orgStackCost(s)));
    card.appendChild(header);
    const meta = [groupName(s.team), groupName(s.account), groupName(s.env), orgStackSource(s)];
    if (!failed && s.potential_savings !== undefined && s.potential_savings > 0) meta.push(`savings ${usd(s.potential_savings)}/mo`);
    const budget = orgBudgetText(s.budget, s.budget_status, s.budget_pct);
    if (budget) meta.push(budget);
    card.appendChild(el("div", "cct-card-body", meta.join(" · ")));
    for (const note of [s.stand_in_data, s.sam_not_priced, s.loops_not_priced, ...(s.notes ?? [])]) {
      if (note) card.appendChild(el("div", "cct-card-body cct-muted", cliText(note)));
    }
    if (failed && s.error) {
      card.appendChild(el("div", "cct-card-body cct-org-error", tr("Not estimated: {0}", cliText(s.error_summary ?? s.error))));
      if (s.error_summary) {
        const details = document.createElement("details");
        details.className = "cct-org-error-full";
        details.appendChild(el("summary", "", tr("Full error")));
        details.appendChild(el("pre", "", cliText(s.error)));
        card.appendChild(details);
      }
    }
    stacks.appendChild(card);
  }
  wrap.appendChild(stacks);

  wrap.appendChild(el("div", "cct-section-title", tr("Top savings ({0})", rep.top_savings.length)));
  if (rep.top_savings.length === 0) {
    wrap.appendChild(el("div", "cct-muted", tr("No cost-saving recommendations in the stacks that were estimated.")));
  } else {
    const list = el("div", "cct-list");
    for (const sv of rep.top_savings) {
      const card = el("div", "cct-card");
      const header = el("div", "cct-card-header");
      header.appendChild(el("span", "cct-card-resource", `${sv.stack} / ${cliText(sv.resource)}`));
      header.appendChild(el("span", "cct-card-savings", tr("{0}/mo{1}", usd(sv.monthly_savings), resourceCountText(sv.resource_count))));
      card.appendChild(header);
      card.appendChild(el("div", "cct-card-body", cliText(sv.message)));
      list.appendChild(card);
    }
    wrap.appendChild(list);
  }

  if (rep.by_tag) {
    wrap.appendChild(el("div", "cct-section-title", tr('By tag "{0}" across all stacks', rep.by_tag.key)));
    const list = el("div", "cct-list");
    for (const g of rep.by_tag.groups) {
      const card = el("div", "cct-card");
      const header = el("div", "cct-card-header");
      header.appendChild(el("span", "cct-card-resource", groupName(g.value)));
      header.appendChild(el("span", "cct-card-savings", usd(g.monthly)));
      card.appendChild(header);
      card.appendChild(el("div", "cct-card-body", `${trn(g.resources, "{0} resource", "{0} resources", g.resources)} · ${stackCount(g.stacks)}`));
      list.appendChild(card);
    }
    wrap.appendChild(list);
  }

  const notes = [...(rep.notes ?? []).map(cliText), ...orgTrendNotes(rep, savedFile !== undefined)];
  if (rep.drift) notes.push(...orgDriftNotes(rep.drift));
  if ((rep.unassigned_snapshots ?? []).length > 0) {
    notes.push(tr("Snapshot files that belong to no stack in the org file (not counted): {0}.", (rep.unassigned_snapshots ?? []).join(", ")));
  }
  if (notes.length > 0) {
    wrap.appendChild(el("div", "cct-section-title", tr("Notes")));
    for (const n of notes) wrap.appendChild(el("div", "cct-note", n));
  }
  const generated = rep.cli_version
    ? tr("Generated {0} by CloudCostTree {1} from {2}.", rep.generated_at, rep.cli_version, rep.org_file)
    : tr("Generated {0} from {1}.", rep.generated_at, rep.org_file);
  const meta = el("div", "cct-note", savedFile ? `${generated} ${tr("Opened from {0}.", savedFile)}` : generated);
  wrap.appendChild(meta);
  return wrap;
}

function appendOrgGroups(container: HTMLElement, title: string, groups: OrgReportGroup[], withBudget: boolean): void {
  container.appendChild(el("div", "cct-section-title", `${title} (${groups.length})`));
  const list = el("div", "cct-list");
  for (const g of groups) {
    const over = withBudget && g.budget_status === "over";
    const card = el("div", over ? "cct-card cct-card-alert" : "cct-card");
    const header = el("div", "cct-card-header");
    header.appendChild(el("span", "cct-card-resource", groupName(g.key)));
    header.appendChild(el("span", "cct-card-savings", orgGroupCost(g)));
    card.appendChild(header);
    const parts = [stackCount(g.stacks) + (g.stacks_failed > 0 ? tr(", {0} failed", g.stacks_failed) : "")];
    if (g.potential_savings > 0) parts.push(`savings ${usd(g.potential_savings)}/mo`);
    const budget = withBudget ? orgBudgetText(g.budget, g.budget_status, g.budget_pct) : "";
    if (budget) parts.push(budget);
    card.appendChild(el("div", over ? "cct-card-body cct-org-error" : "cct-card-body", parts.join(" · ")));
    list.appendChild(card);
  }
  container.appendChild(list);
}

// One horizontal bar chart per dimension, the same Chart.js setup as "Cost
// by Resource Type"; an over-budget team's bar is drawn in the theme's
// error color (and says OVER in its card, so color never carries it alone).
function renderOrgCharts(specs: { id: string; groups: OrgReportGroup[] }[]): void {
  for (const c of orgCharts) c.destroy();
  orgCharts = [];
  const errorColor = getComputedStyle(document.body).getPropertyValue("--vscode-errorForeground").trim() || "#f14c4c";
  for (const spec of specs) {
    const canvas = document.getElementById(spec.id) as HTMLCanvasElement | null;
    if (!canvas) continue;
    const groups = spec.groups.filter((g) => !(g.stacks > 0 && g.stacks_failed === g.stacks));
    const hasBudget = groups.some((g) => g.budget !== undefined);
    // Same reading as the HTML report: the budget is a gray track behind
    // the cost bar (not grouped, so the two overlap on one row).
    const datasets = [
      {
        label: tr("Monthly USD"),
        data: groups.map((g) => g.monthly),
        backgroundColor: groups.map((g) => (g.budget_status === "over" ? errorColor : "#6366f1")),
        grouped: false,
        order: 1,
      },
    ];
    if (hasBudget) {
      datasets.push({
        label: tr("Budget USD"),
        data: groups.map((g) => g.budget ?? 0),
        backgroundColor: groups.map(() => "rgba(128, 128, 128, 0.35)"),
        grouped: false,
        order: 2,
      });
    }
    orgCharts.push(
      new Chart(canvas, {
        type: "bar",
        data: {
          labels: groups.map((g) => truncateChartLabel(groupName(g.key))),
          datasets,
        },
        options: {
          indexAxis: "y",
          responsive: true,
          maintainAspectRatio: false,
          plugins: { legend: { display: hasBudget, labels: { color: textColor() } } },
          scales: {
            x: { ticks: { color: textColor() }, grid: { color: gridColor() } },
            y: { ticks: { color: textColor(), autoSkip: false, font: { size: BAR_TICK_FONT_SIZE } }, grid: { display: false } },
          },
        },
      })
    );
  }
}

function appendHistoryTypeSection(container: HTMLElement, byType: HistoryTypeDelta[]): void {
  container.appendChild(el("div", "cct-section-title", tr("Cost by Type ({0})", byType.length)));
  if (byType.length === 0) {
    container.appendChild(el("div", "cct-muted", tr("None.")));
    return;
  }
  const list = el("div", "cct-list");
  for (const t of byType) {
    const card = el("div", "cct-card");
    const header = el("div", "cct-card-header");
    header.appendChild(el("span", "cct-card-resource", t.type));
    header.appendChild(el("span", deltaClass(t.delta), signedUsd(t.delta)));
    card.appendChild(header);
    card.appendChild(el("div", "cct-card-body", `${usd(t.before)} → ${usd(t.after)}`));
    list.appendChild(card);
  }
  container.appendChild(list);
}

function appendHistoryDeltaSection(container: HTMLElement, title: string, entries: HistoryResourceDelta[]): void {
  container.appendChild(el("div", "cct-section-title", `${title} (${entries.length})`));
  if (entries.length === 0) {
    container.appendChild(el("div", "cct-muted", tr("None.")));
    return;
  }
  const list = el("div", "cct-list");
  for (const entry of entries) {
    const card = el("div", "cct-card");
    const header = el("div", "cct-card-header");
    header.appendChild(el("span", "cct-card-resource", entry.path));
    header.appendChild(el("span", deltaClass(entry.delta), signedUsd(entry.delta)));
    card.appendChild(header);
    const parts = [entry.type, `${usd(entry.before)} → ${usd(entry.after)}`];
    if (entry.cause) parts.push(tr("cause: {0}", tr(entry.cause)));
    card.appendChild(el("div", "cct-card-body", parts.join(" · ")));
    list.appendChild(card);
  }
  container.appendChild(list);
}

function buildAllocationByTagSection(byTag: TagGroupCompareResultData): HTMLElement {
  const wrap = el("div", "cct-tree-section");
  wrap.appendChild(el("div", "cct-section-title", tr("Allocation by Tag: {0}", byTag.tag_key)));

  const groups = byTag.groups ?? [];
  wrap.appendChild(el("div", "cct-section-title", tr("Groups ({0})", groups.length)));
  if (groups.length === 0) {
    wrap.appendChild(el("div", "cct-muted", tr("None.")));
  } else {
    const list = el("div", "cct-list");
    for (const g of groups) {
      const card = el("div", "cct-card");
      const header = el("div", "cct-card-header");
      header.appendChild(el("span", "cct-card-resource", groupName(g.group)));
      header.appendChild(el("span", deltaClass(g.delta), signedUsd(g.delta)));
      card.appendChild(header);
      card.appendChild(el("div", "cct-card-body", `${usd(g.before)} → ${usd(g.after)}`));
      list.appendChild(card);
    }
    wrap.appendChild(list);
  }

  const moved = byTag.moved ?? [];
  wrap.appendChild(el("div", "cct-section-title", tr("Moved ({0})", moved.length)));
  if (moved.length === 0) {
    wrap.appendChild(el("div", "cct-muted", tr("None.")));
  } else {
    const list = el("div", "cct-list");
    for (const m of moved) {
      const card = el("div", "cct-card");
      const header = el("div", "cct-card-header");
      header.appendChild(el("span", "cct-card-resource", m.path));
      header.appendChild(el("span", undefined, `${groupName(m.from_group)} → ${groupName(m.to_group)}`));
      card.appendChild(header);
      card.appendChild(el("div", "cct-card-body", `${m.type} · ${usd(m.before_monthly)} → ${usd(m.after_monthly)}`));
      list.appendChild(card);
    }
    wrap.appendChild(list);
  }

  appendTagDeltaSection(wrap, tr("Added"), byTag.added ?? []);
  appendTagDeltaSection(wrap, tr("Removed"), byTag.removed ?? []);
  appendTagDeltaSection(wrap, tr("Changed"), byTag.changed ?? []);

  return wrap;
}

function appendTagDeltaSection(container: HTMLElement, title: string, entries: TagGroupResourceDelta[]): void {
  container.appendChild(el("div", "cct-section-title", `${title} (${entries.length})`));
  if (entries.length === 0) {
    container.appendChild(el("div", "cct-muted", tr("None.")));
    return;
  }
  const list = el("div", "cct-list");
  for (const entry of entries) {
    const card = el("div", "cct-card");
    const header = el("div", "cct-card-header");
    header.appendChild(el("span", "cct-card-resource", `${entry.path} (${groupName(entry.group)})`));
    header.appendChild(el("span", deltaClass(entry.delta), signedUsd(entry.delta)));
    card.appendChild(header);
    const parts = [entry.type];
    if (entry.before !== undefined && entry.after !== undefined) parts.push(`${usd(entry.before)} → ${usd(entry.after)}`);
    if (entry.cause) parts.push(tr("cause: {0}", tr(entry.cause)));
    card.appendChild(el("div", "cct-card-body", parts.join(" · ")));
    list.appendChild(card);
  }
  container.appendChild(list);
}

function buildComparisonChanges(result: ComparisonResult): HTMLElement {
  const wrap = el("div", "cct-tree-section");
  appendDiffSection(wrap, tr("Added"), result.added);
  appendDiffSection(wrap, tr("Modified"), result.modified);
  appendDiffSection(wrap, tr("Removed"), result.removed);
  return wrap;
}

function appendDiffSection(container: HTMLElement, title: string, entries: ComparisonDelta[]): void {
  container.appendChild(el("div", "cct-section-title", `${title} (${entries.length})`));
  if (entries.length === 0) {
    container.appendChild(el("div", "cct-muted", tr("None.")));
    return;
  }
  const list = el("div", "cct-list");
  for (const entry of entries) {
    const card = el("div", "cct-card");
    const header = el("div", "cct-card-header");
    header.appendChild(el("span", "cct-card-resource", entry.resource));
    header.appendChild(el("span", entry.delta_monthly_usd > 0 ? "cct-node-delta-up" : "cct-node-delta-down", signedUsd(entry.delta_monthly_usd)));
    card.appendChild(header);
    list.appendChild(card);
  }
  container.appendChild(list);
}

// ---- charts ----

// Chart.js's own tick layout clips long y-axis category labels from the
// *start* when the label column is too narrow to fit them (e.g. a zoomed-in
// or narrow-docked webview) instead of truncating — losing the most
// identifying (leading) part of the resource type, e.g.
// "cloudfront_distribution" rendering as "oudfront_distribution". Truncate
// from the end ourselves so the label always degrades gracefully.
export function truncateChartLabel(label: string, maxChars = 22): string {
  return label.length > maxChars ? `${label.slice(0, maxChars - 1)}…` : label;
}

// fitLabelToWidth truncates label from the end (keeping its identifying
// start) so it fits maxPx as measured by measure — the pixel-accurate form
// of truncateChartLabel. A character cap alone can't prevent clipping:
// Chart.js gives a y axis at most half the chart's width
// (layouts.js vBoxMaxWidth = availableWidth / 2), so in a ~270px-wide box
// even a 20-character type like "cloudwatch_log_group" overflowed and was
// clipped from the start ("oudwatch_log_group").
export function fitLabelToWidth(label: string, maxPx: number, measure: (s: string) => number): string {
  if (measure(label) <= maxPx) return label;
  let lo = 1;
  let hi = label.length - 1;
  let best = `${label.slice(0, 1)}…`;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    const candidate = `${label.slice(0, mid)}…`;
    if (measure(candidate) <= maxPx) {
      best = candidate;
      lo = mid + 1;
    } else {
      hi = mid - 1;
    }
  }
  return best;
}

let measureCtx: CanvasRenderingContext2D | null | undefined;
// measureTextPx measures text in the chart tick font, or returns undefined
// where no 2D canvas exists (jsdom in tests) so callers fall back to the
// character cap.
function measureTextPx(text: string, font: string): number | undefined {
  if (measureCtx === undefined) {
    measureCtx = document.createElement("canvas").getContext("2d");
  }
  if (!measureCtx) return undefined;
  measureCtx.font = font;
  return measureCtx.measureText(text).width;
}

export interface PieSlice {
  label: string;
  monthly: number;
  pct: number;
  /** Full untruncated label, for the legend's hover title. */
  title: string;
  /** Number of resources folded into an "Others" slice (0 for a real resource). */
  others: number;
}

// disambiguatedLabel inserts the resource type into a label that another
// entry shares ("api (module.ecs)" -> "api · ecs_service (module.ecs)"),
// so two different resources never read as the same legend row. Labels
// that are unique, or entries without a type (older CLI), stay as-is.
export function disambiguatedLabels(entries: CostDistributionEntry[]): string[] {
  const counts = new Map<string, number>();
  for (const e of entries) counts.set(e.resource, (counts.get(e.resource) ?? 0) + 1);
  return entries.map((e) => {
    if ((counts.get(e.resource) ?? 0) < 2 || !e.type) return e.resource;
    const paren = e.resource.indexOf(" (");
    return paren === -1 ? `${e.resource} · ${e.type}` : `${e.resource.slice(0, paren)} · ${e.type}${e.resource.slice(paren)}`;
  });
}

// pieSlices turns the full ranked cost_distribution into the doughnut's
// slices: every resource when there are at most maxSlices, otherwise the
// top maxSlices-1 plus one "Others" slice summing the rest — so the chart
// always accounts for 100% of the total instead of silently dropping
// everything past the 8th resource.
export function pieSlices(entries: CostDistributionEntry[], maxSlices = 8): PieSlice[] {
  const labels = disambiguatedLabels(entries);
  const slices: PieSlice[] = entries.map((e, i) => ({ label: labels[i], title: labels[i], monthly: e.monthly_usd, pct: e.pct_of_total, others: 0 }));
  if (slices.length <= maxSlices) return slices;
  const head = slices.slice(0, maxSlices - 1);
  const rest = slices.slice(maxSlices - 1);
  const monthly = rest.reduce((acc, s) => acc + s.monthly, 0);
  const pct = rest.reduce((acc, s) => acc + s.pct, 0);
  const label = trn(rest.length, "Others ({0} resource)", "Others ({0} resources)", rest.length);
  head.push({
    label,
    title: `${label}: ${rest.map((s) => s.title).join(", ")}`,
    monthly: Math.round(monthly * 100) / 100,
    pct: Math.round(pct * 100) / 100,
    others: rest.length,
  });
  return head;
}

const PIE_PALETTE = ["#6366f1", "#22c55e", "#f59e0b", "#ef4444", "#06b6d4", "#a855f7", "#84cc16", "#ec4899"];
const PIE_OTHERS_COLOR = "#8a8a8a";

function sliceColor(s: PieSlice, i: number): string {
  return s.others > 0 ? PIE_OTHERS_COLOR : PIE_PALETTE[i % PIE_PALETTE.length];
}
const BAR_TICK_FONT_SIZE = 11;
const BAR_ROW_PX = 24;
const CHART_BOX_MIN_PX = 220;

function buildCharts(): HTMLElement {
  const wrap = el("div", "cct-charts");

  // The doughnut's legend is HTML below the canvas rather than Chart.js's
  // in-canvas legend: inside a fixed-height canvas every extra/longer label
  // shrank the doughnut and pushed the last legend row out of the box.
  const pieWrap = el("div", "cct-chart-box cct-chart-box--auto");
  pieWrap.appendChild(el("div", "cct-chart-title", tr("Cost Distribution")));
  const pieArea = el("div", "cct-pie-area");
  const pieCanvas = el("canvas", "cct-chart-canvas");
  pieCanvas.id = "cct-pie";
  pieArea.appendChild(pieCanvas);
  pieWrap.appendChild(pieArea);
  const legend = el("div", "cct-legend");
  legend.id = "cct-pie-legend";
  pieWrap.appendChild(legend);
  wrap.appendChild(pieWrap);

  const barWrap = el("div", "cct-chart-box");
  barWrap.id = "cct-bar-box";
  barWrap.appendChild(el("div", "cct-chart-title", tr("Cost by Resource Type")));
  const barCanvas = el("canvas", "cct-chart-canvas");
  barCanvas.id = "cct-bar";
  barWrap.appendChild(barCanvas);
  wrap.appendChild(barWrap);

  // Charts must be created after the canvases are attached to the DOM, so
  // schedule it on the next tick.
  setTimeout(() => renderCharts(), 0);
  return wrap;
}

function renderCharts(): void {
  const distribution: CostDistributionEntry[] = (state.comparison ?? state.analysis)?.cost_distribution ?? [];
  const slices = pieSlices(distribution);

  const pieCanvas = document.getElementById("cct-pie") as HTMLCanvasElement | null;
  if (pieCanvas) {
    pieChart?.destroy();
    pieChart = new Chart(pieCanvas, {
      type: "doughnut",
      data: {
        labels: slices.map((s) => s.label),
        datasets: [{ data: slices.map((s) => s.monthly), backgroundColor: slices.map(sliceColor) }],
      },
      options: {
        responsive: true,
        maintainAspectRatio: false,
        plugins: { legend: { display: false } },
      },
    });
  }
  renderPieLegend(slices);

  const byType = new Map<string, number>();
  for (const node of flatten(activeResources())) {
    const monthly = "monthly_usd" in node ? node.monthly_usd : 0;
    byType.set(node.type, (byType.get(node.type) ?? 0) + monthly);
  }
  const typeEntries = [...byType.entries()].filter(([, v]) => v > 0).sort((a, b) => b[1] - a[1]);

  // One row per resource type, every one labeled: grow the box with the
  // number of types instead of letting Chart.js squeeze the bars and
  // auto-skip labels once there are many.
  const barBox = document.getElementById("cct-bar-box");
  if (barBox) {
    barBox.style.height = `${Math.max(CHART_BOX_MIN_PX, 70 + typeEntries.length * BAR_ROW_PX)}px`;
  }

  const barCanvas = document.getElementById("cct-bar") as HTMLCanvasElement | null;
  if (barCanvas) {
    barChart?.destroy();
    const tickFont = `${BAR_TICK_FONT_SIZE}px ${Chart.defaults.font.family}`;
    barChart = new Chart(barCanvas, {
      type: "bar",
      data: {
        labels: typeEntries.map(([type]) => type),
        datasets: [{ label: tr("Monthly USD"), data: typeEntries.map(([, v]) => v), backgroundColor: "#6366f1" }],
      },
      options: {
        indexAxis: "y",
        responsive: true,
        maintainAspectRatio: false,
        plugins: { legend: { display: false } },
        scales: {
          x: { ticks: { color: textColor() }, grid: { color: gridColor() } },
          y: {
            ticks: {
              color: textColor(),
              autoSkip: false,
              font: { size: BAR_TICK_FONT_SIZE },
              callback(this: { chart: { width: number }; getLabelForValue(value: number): string }, value: number | string) {
                const label = this.getLabelForValue(Number(value));
                // Chart.js caps the y axis at half the chart width; leave
                // room for the tick padding inside that.
                const maxPx = this.chart.width / 2 - 12;
                if (measureTextPx("x", tickFont) === undefined || maxPx <= 0) {
                  return truncateChartLabel(label);
                }
                return fitLabelToWidth(label, maxPx, (s) => measureTextPx(s, tickFont) ?? 0);
              },
            },
            grid: { display: false },
          },
        },
      },
    });
  }
}

// displayType maps the CLI's internal-only resource types to the AWS type a
// user recognizes. "ecs_task_definition_referenced" marks a task definition
// whose Fargate cost is already counted on the ECS service that runs it
// (pkg/parser's double-count guard); it is still a task definition.
export function displayType(type: string): string {
  return type === "ecs_task_definition_referenced" ? "ecs_task_definition" : type;
}

function renderPieLegend(slices: PieSlice[]): void {
  const legend = document.getElementById("cct-pie-legend");
  if (!legend) return;
  legend.replaceChildren();
  slices.forEach((s, i) => {
    const row = el("div", "cct-legend-row");
    row.title = tr("{0} — {1}/mo ({2}%)", s.title, usd(s.monthly), s.pct.toFixed(1));
    const swatch = el("span", "cct-legend-swatch");
    swatch.style.background = sliceColor(s, i);
    row.appendChild(swatch);
    row.appendChild(el("span", "cct-legend-label", s.label));
    row.appendChild(el("span", "cct-legend-value", `${s.pct.toFixed(1)}% · ${usd(s.monthly)}`));
    legend.appendChild(row);
  });
}

function textColor(): string {
  return getComputedStyle(document.body).getPropertyValue("--vscode-foreground") || "#ccc";
}
function gridColor(): string {
  return getComputedStyle(document.body).getPropertyValue("--vscode-panel-border") || "rgba(128,128,128,0.2)";
}

function flatten(nodes: AnyResourceNode[]): AnyResourceNode[] {
  const out: AnyResourceNode[] = [];
  for (const node of nodes) {
    out.push(node);
    out.push(...flatten(node.children ?? []));
  }
  return out;
}

// ---- tree ----

function buildTreeSection(): HTMLElement {
  const section = el("div", "cct-tree-section");
  section.appendChild(el("div", "cct-section-title", tr("Infrastructure Tree")));
  const tree = el("div", "cct-tree");
  for (const node of activeResources()) {
    tree.appendChild(buildTreeNode(node, "", !!state.comparison));
  }
  section.appendChild(tree);
  return section;
}

function buildTreeNode(node: AnyResourceNode, parentPath: string, readOnly = false): HTMLElement {
  const path = nodePath(node, parentPath);
  const children = node.children ?? [];
  const hasChildren = children.length > 0;
  const collapsed = state.collapsed.has(path);

  const row = el("div", "cct-node");
  if (state.selectedPath === path) row.classList.add("cct-node-selected");

  const violations = violationsFor(node);
  if (violations.length > 0) {
    row.style.borderLeftColor = violationColor(violations[0].action);
    row.classList.add("cct-node-flagged");
  }

  const toggle = el("span", "cct-node-toggle", hasChildren ? (collapsed ? "▸" : "▾") : "·");
  if (hasChildren) {
    toggle.onclick = (e) => {
      e.stopPropagation();
      if (state.collapsed.has(path)) state.collapsed.delete(path);
      else state.collapsed.add(path);
      render();
    };
  }
  row.appendChild(toggle);

  // title: the full text, since a narrow panel truncates both with "…".
  const nameEl = el("span", "cct-node-name", nodeLabel(node));
  nameEl.title = nodeLabel(node);
  row.appendChild(nameEl);
  const typeEl = el("span", "cct-node-type", displayType(node.type));
  typeEl.title = displayType(node.type);
  row.appendChild(typeEl);

  const monthly = "monthly_usd" in node ? node.monthly_usd : 0;
  const notAvailable = "not_available" in node && node.not_available;
  const costLabel = notAvailable ? tr("[Not available]") : monthly > 0 ? tr("{0}/mo", usd(monthly)) : tr("(free)");
  const costEl = el("span", `cct-node-cost${notAvailable ? " cct-node-cost-unavailable" : ""}`, costLabel);
  row.appendChild(costEl);

  const range = monthlyRange(node);
  if (range) {
    const marker = el("span", "cct-node-range-marker", "±");
    // No "click for detail" wording here: this same marker renders in
    // diff mode's read-only tree too (readOnly, no onclick below), where
    // there's no detail panel to click into — the tooltip is the only
    // place diff mode ever shows the real range.
    marker.title = tr("Real measured range: {0}–{1}/mo", usd(range.low), usd(range.high));
    row.appendChild(marker);
  }

  if ("assumed_volume" in node && node.assumed_volume) {
    const marker = el("span", "cct-node-assumed-marker", "≈");
    const reason = node.assumed_volume_reason ? cliText(node.assumed_volume_reason) : tr("an assumed usage volume");
    // An assumed size isn't "usage": no usage wording for those.
    const notMeasurable = "assumed_not_measurable" in node && node.assumed_not_measurable;
    marker.title = notMeasurable
      ? tr("Priced from {0}.", reason)
      : `${tr("Priced from {0}, not your real usage.", reason)} ${assumedVolumeTrailer(node)}`.trim();
    row.appendChild(marker);
  }

  if (isWhatIfNode(node) && node.delta_monthly_usd) {
    row.appendChild(el("span", node.delta_monthly_usd > 0 ? "cct-node-delta-up" : "cct-node-delta-down", signedUsd(node.delta_monthly_usd)));
  }

  if (violations.length > 0) {
    row.appendChild(el("span", "cct-node-badge", `⚠ ${violations.length}`));
  }
  const recs = recommendationsFor(node);
  if (recs.length > 0) {
    row.appendChild(el("span", "cct-node-badge cct-node-badge-savings", `💰 ${recs.length}`));
  }

  if (!readOnly) {
    row.onclick = () => {
      state.selectedPath = path;
      state.instanceTypePickerValues = {};
      render();
    };
  }

  const wrap = el("div", "cct-node-wrap");
  wrap.appendChild(row);

  if (hasChildren && !collapsed) {
    const childWrap = el("div", "cct-node-children");
    for (const child of children) {
      childWrap.appendChild(buildTreeNode(child, path, readOnly));
    }
    wrap.appendChild(childWrap);
  }

  return wrap;
}

// ---- right panel: overview (nothing selected) ----

function buildOverviewPanel(): HTMLElement {
  const wrap = el("div", "cct-panel");

  wrap.appendChild(el("div", "cct-section-title", tr("FinOps Recommendations")));
  const recs = activeFinOps();
  if (recs.length === 0) {
    wrap.appendChild(el("div", "cct-muted", tr("No recommendations.")));
  } else {
    const list = el("div", "cct-list");
    for (const rec of recs) {
      list.appendChild(buildRecommendationCard(rec));
    }
    wrap.appendChild(list);
  }

  wrap.appendChild(el("div", "cct-section-title", tr("Policy Violations")));
  const violations = activeViolations();
  if (violations.length === 0) {
    wrap.appendChild(el("div", "cct-muted", tr("No policy violations.")));
  } else {
    const list = el("div", "cct-list");
    for (const v of violations) {
      list.appendChild(buildViolationCard(v));
    }
    wrap.appendChild(list);
  }

  // Unlike FinOps/Policy above, this section only appears when there's
  // something to show — "priced from an assumed volume" is a situational
  // caveat, not a section that's meaningful to show empty (mirrors the Go
  // console renderer's own banner, which is likewise printed only when
  // aggregateAssumedVolume(breakdown) is true).
  const assumed = assumedVolumeResources();
  if (assumed.length > 0) {
    wrap.appendChild(el("div", "cct-section-title", tr("Assumed Usage Volume")));
    const list = el("div", "cct-list");
    for (const n of assumed) {
      list.appendChild(buildAssumedVolumeCard(n));
    }
    wrap.appendChild(list);
  }

  return wrap;
}

function buildRecommendationCard(rec: FinOpsRecommendation): HTMLElement {
  const card = el("div", "cct-card");
  card.style.borderLeftColor = severityColor(rec.severity);
  const header = el("div", "cct-card-header");
  header.appendChild(el("span", "cct-badge-severity", tr(rec.severity.toUpperCase())));
  if (rec.resource) header.appendChild(el("span", "cct-card-resource", cliText(rec.resource)));
  card.appendChild(header);
  card.appendChild(el("div", "cct-card-body", cliText(rec.recommendation)));
  if (rec.estimated_savings_usd > 0) {
    card.appendChild(el("div", "cct-card-savings", tr("Save {0}/mo{1}", usd(rec.estimated_savings_usd), resourceCountText(rec.resource_count))));
  }
  return card;
}

function buildViolationCard(v: PolicyViolation): HTMLElement {
  const card = el("div", "cct-card");
  card.style.borderLeftColor = violationColor(v.action);
  const header = el("div", "cct-card-header");
  header.appendChild(el("span", "cct-badge-severity", tr(v.action.toUpperCase())));
  header.appendChild(el("span", "cct-card-resource", cliText(v.resource)));
  card.appendChild(header);
  card.appendChild(el("div", "cct-card-body", `${v.policy}: ${cliText(v.detail)}`));
  return card;
}

function buildAssumedVolumeCard(node: AnyResourceNode): HTMLElement {
  const card = el("div", "cct-card");
  card.style.borderLeftColor = "var(--cct-severity-info)";
  const header = el("div", "cct-card-header");
  header.appendChild(el("span", "cct-card-resource", nodeLabel(node)));
  card.appendChild(header);
  const reason = "assumed_volume_reason" in node ? node.assumed_volume_reason : undefined;
  card.appendChild(el("div", "cct-card-body", `${reason ? tr("Assumed {0}.", cliText(reason)) : tr("Assumed usage volume.")} ${assumedVolumeTrailer(node)}`.trim()));
  return card;
}

// ---- right panel: resource detail + what-if ----

function buildDetailPanel(path: string): HTMLElement {
  const wrap = el("div", "cct-panel");
  const back = el("button", "cct-btn cct-back", tr("← Back to overview"));
  back.onclick = () => {
    state.selectedPath = undefined;
    state.instanceTypePickerValues = {};
    render();
  };
  wrap.appendChild(back);

  const node = findNode(activeResources(), path);
  if (!node) {
    wrap.appendChild(el("div", "cct-muted", tr("Resource not found (it may have changed).")));
    return wrap;
  }

  wrap.appendChild(el("div", "cct-section-title", nodeLabel(node)));
  const monthly = "monthly_usd" in node ? node.monthly_usd : 0;
  const notAvailable = "not_available" in node && node.not_available;
  const detailCostClass = `cct-detail-cost${notAvailable ? " cct-node-cost-unavailable" : ""}`;
  wrap.appendChild(el("div", detailCostClass, notAvailable ? tr("[Not available]") : tr("{0}/month", usd(monthly))));

  const range = monthlyRange(node);
  if (range) {
    wrap.appendChild(el("div", "cct-detail-range", tr("Real measured range: {0} – {1}/mo", usd(range.low), usd(range.high))));
  }

  if ("assumed_volume" in node && node.assumed_volume) {
    const reason = node.assumed_volume_reason ? cliText(node.assumed_volume_reason) : tr("an assumed usage volume");
    wrap.appendChild(el("div", "cct-detail-assumed", `≈ ${tr("Assumed {0}.", reason)} ${assumedVolumeTrailer(node)}`.trim()));
  }

  const fields = el("div", "cct-fields");
  const detailFields: [string, string | number | undefined][] = [
    [tr("Type"), displayType(node.type)],
    [tr("Instance type"), node.instance_type],
    [tr("OS"), node.os],
    [tr("Size (GB)"), node.size_gb],
    [tr("Volume type"), node.volume_type],
    [tr("IOPS"), node.iops],
    [tr("Module"), node.module_path],
    [tr("Stack"), node.stack_path],
  ];
  for (const [label, value] of detailFields) {
    if (value === undefined || value === "" || value === 0) continue;
    const row = el("div", "cct-field-row");
    row.appendChild(el("span", "cct-field-label", label));
    row.appendChild(el("span", "cct-field-value", String(value)));
    fields.appendChild(row);
  }
  wrap.appendChild(fields);

  const recs = recommendationsFor(node);
  if (recs.length > 0) {
    wrap.appendChild(el("div", "cct-section-title", tr("Recommendations")));
    const list = el("div", "cct-list");
    for (const rec of recs) list.appendChild(buildRecommendationCard(rec));
    wrap.appendChild(list);
  }

  const violations = violationsFor(node);
  if (violations.length > 0) {
    wrap.appendChild(el("div", "cct-section-title", tr("Policy Violations")));
    const list = el("div", "cct-list");
    for (const v of violations) list.appendChild(buildViolationCard(v));
    wrap.appendChild(list);
  }

  wrap.appendChild(buildWhatIfForm(node));
  return wrap;
}

function buildWhatIfForm(node: AnyResourceNode): HTMLElement {
  const wrap = el("div", "cct-whatif");
  wrap.appendChild(el("div", "cct-section-title", tr("What-If Simulator")));

  const typeFields = state.whatIfFieldsByType[node.type];
  // The CLI rejects --ecs-vcpu/--ecs-memory on an EC2-launch-type service
  // (its cost is the EC2 instances'), so don't offer them there.
  const fields = typeFields && "ecs_ec2_launch_type" in node && node.ecs_ec2_launch_type ? typeFields.filter((f) => f.key !== "ecs-vcpu" && f.key !== "ecs-memory") : typeFields;
  if (!fields) {
    vscode.postMessage({ type: "getWhatIfFields", resourceType: node.type });
    wrap.appendChild(el("div", "cct-muted", tr("Loading available fields…")));
    return wrap;
  }

  const form = el("form", "cct-whatif-form");
  const inputs: Record<string, HTMLInputElement | HTMLSelectElement> = {};

  for (const field of fields) {
    const row = el("div", "cct-field-row");
    row.appendChild(el("label", "cct-field-label", tr(field.label)));

    if (field.kind === "select") {
      const select = el("select", "cct-input");
      const blank = el("option", undefined, tr("(unchanged)"));
      blank.value = "";
      select.appendChild(blank);
      for (const opt of field.options ?? []) {
        const option = el("option", undefined, opt);
        option.value = opt;
        select.appendChild(option);
      }
      inputs[field.key] = select;
      row.appendChild(select);
    } else if (field.kind === "boolean") {
      const select = el("select", "cct-input");
      for (const opt of ["", "true"]) {
        const option = el("option", undefined, opt || tr("(unchanged)"));
        option.value = opt;
        select.appendChild(option);
      }
      inputs[field.key] = select;
      row.appendChild(select);
    } else if (field.kind === "searchable-select") {
      // Backed by a hidden input (so collectFlags' generic
      // Object.entries(inputs).value read below works unchanged for this
      // field like every other kind) plus a button that opens a native
      // QuickPick via panel.ts (see openInstanceTypePicker/
      // instanceTypePicked) instead of a plain <select> — the real option
      // list is 1,300+ EC2 types/250+ RDS classes, too many to dump into an
      // HTML dropdown and impossible to fuzzy-filter without one.
      const hidden = el("input");
      hidden.type = "hidden";
      hidden.value = state.instanceTypePickerValues[field.key] ?? "";
      inputs[field.key] = hidden;

      const button = el("button", "cct-btn cct-input", `${hidden.value || tr("(unchanged)")}  🔍`);
      button.type = "button";
      button.onclick = () => {
        vscode.postMessage({ type: "openInstanceTypePicker", field: field.key, catalog: field.instanceCatalog ?? "ec2" });
      };
      row.appendChild(button);
      row.appendChild(hidden);
    } else {
      // kind === "number": every non-select/boolean/searchable-select what-if field is a
      // numeric CLI flag (pkg/tree/whatif.go's parseNumericOperand — an
      // optional leading +/- delta sign, digits, and an optional decimal
      // point for fields like throughput). A plain type="text" input let
      // people type letters by mistake and only find out from the CLI's
      // error after submitting; this restricts keystrokes live instead.
      const input = el("input", "cct-input");
      input.type = "text";
      input.inputMode = "decimal";
      input.placeholder = field.supportsDelta ? tr("e.g. 100 or +20 or -10") : "";
      input.addEventListener("input", () => {
        const cleaned = input.value.replace(/[^0-9+\-.]/g, "");
        if (cleaned !== input.value) input.value = cleaned;
      });
      inputs[field.key] = input;
      row.appendChild(input);
    }

    form.appendChild(row);
  }

  const submit = el("button", "cct-btn cct-btn-primary", tr("Apply What-If"));
  submit.type = "submit";
  form.appendChild(submit);

  form.onsubmit = (e) => {
    e.preventDefault();
    const flags = collectFlags(inputs);
    if (flags.length === 0) return;
    vscode.postMessage({ type: "whatIf", flags, target: resolveTarget(node) });
  };

  wrap.appendChild(form);
  return wrap;
}

function collectFlags(inputs: Record<string, HTMLInputElement | HTMLSelectElement>): WhatIfFlag[] {
  return Object.entries(inputs)
    .map(([key, input]) => ({ key, value: input.value.trim() }))
    .filter((f) => f.value !== "");
}

// The CLI's What-If target. Prefer the resource's own Terraform address
// (always globally unique) over its bare name: two resources can share a
// name (a security group and an EC2 instance both named "web"), which the
// CLI rejects as ambiguous. address is only unset for non-Terraform input
// (CloudFormation, Pulumi, this tool's own YAML/JSON schema), where the name
// is the only identifier. Never nodeLabel(): its " ×N" count suffix is
// display-only, and the CLI answered "target "api ×4" not found" for any
// counted resource from such a file (found by the ECS task-size e2e).
function resolveTarget(node: AnyResourceNode): string {
  return node.address?.trim() || node.name?.trim() || node.type;
}

function buildScenarioBar(): HTMLElement {
  const wrap = el("div", "cct-whatif");
  wrap.appendChild(el("div", "cct-section-title", tr("Scenario ({0} staged)", state.scenario.length)));

  const list = el("div", "cct-list");
  state.scenario.forEach((entry, index) => {
    const card = el("div", "cct-card");
    const header = el("div", "cct-card-header");
    header.appendChild(el("span", "cct-card-resource", entry.target));
    const remove = el("button", "cct-btn", "✕");
    remove.title = tr("Remove from scenario");
    remove.onclick = () => vscode.postMessage({ type: "removeFromScenario", index });
    header.appendChild(remove);
    card.appendChild(header);
    const summary = entry.flags.map((f) => `${f.key}=${f.value}`).join(", ");
    card.appendChild(el("div", "cct-card-body", summary));
    list.appendChild(card);
  });
  wrap.appendChild(list);

  const actions = el("div", "cct-actions");
  const run = el("button", "cct-btn cct-btn-primary", tr("Run Scenario ({0})", state.scenario.length));
  run.onclick = () => vscode.postMessage({ type: "runScenario" });
  actions.appendChild(run);

  const clear = el("button", "cct-btn", tr("Clear"));
  clear.onclick = () => vscode.postMessage({ type: "clearScenario" });
  actions.appendChild(clear);

  wrap.appendChild(actions);
  return wrap;
}

// buildOptimizePanel renders optimizeEligibleRecs() as a checkbox
// checklist — pre-checked/unchecked state was decided once, when the
// toolbar button opened the panel (see buildToolbar), so this only reflects
// state.optimizeChecked, never re-decides it. "Apply Selected" builds one
// ScenarioEntry per resource of each checked recommendation and hands it to panel.ts's
// applyOptimize handler, which bulk-replaces the staged scenario and runs
// it through the exact same pipeline "Run Scenario" already uses.
function buildOptimizePanel(): HTMLElement {
  const wrap = el("div", "cct-whatif");
  wrap.appendChild(el("div", "cct-section-title", tr("Optimize")));

  const eligible = optimizeEligibleRecs();
  const list = el("div", "cct-list");
  let totalSavings = 0;
  // A line applied to only some of its resources saves less than it says.
  let partial = false;

  eligible.forEach((rec, index) => {
    const checked = state.optimizeChecked.has(index);
    const { targets, repeated } = optimizeTargets(rec);
    if (checked && repeated > 0) partial = true;
    if (checked && rec.estimated_savings_usd > 0) totalSavings += rec.estimated_savings_usd;

    const card = el("div", "cct-card");
    card.style.borderLeftColor = severityColor(rec.severity);

    const header = el("div", "cct-card-header");
    const label = el("label", "cct-optimize-row");
    const checkbox = el("input");
    checkbox.type = "checkbox";
    checkbox.checked = checked;
    checkbox.disabled = targets.length === 0;
    // Also mirror onto the HTML attribute, not just the live IDL property:
    // PNG export (html-to-image) serializes a clone of the DOM's attributes,
    // which doesn't reflect a checkbox's live `.checked` property once it
    // diverges from its default-checked attribute — without this, an
    // actually-checked box exports as visually empty.
    if (checked) checkbox.setAttribute("checked", "checked");
    else checkbox.removeAttribute("checked");
    checkbox.onchange = () => {
      if (checkbox.checked) state.optimizeChecked.add(index);
      else state.optimizeChecked.delete(index);
      render();
    };
    label.appendChild(checkbox);
    label.appendChild(document.createTextNode(rec.resource ? cliText(rec.resource) : rec.remove ? tr("Remove resource") : tr("Change resource")));
    header.appendChild(label);
    if (rec.needs_review) {
      const badge = el("span", "cct-badge-severity", tr("⚠ REVIEW FIRST"));
      badge.title = tr("This change needs your confirmation (architecture, high availability, or an inference-based estimate) — not pre-checked.");
      header.appendChild(badge);
    }
    card.appendChild(header);
    card.appendChild(el("div", "cct-card-body", cliText(rec.recommendation)));
    if (rec.estimated_savings_usd > 0) {
      card.appendChild(el("div", "cct-card-savings", tr("Save {0}/mo{1}", usd(rec.estimated_savings_usd), resourceCountText(rec.resource_count))));
    }
    if (repeated > 0) {
      const why =
        targets.length === 0
          ? tr("Can't be applied here: {0} share the same name, so the change can't tell them apart.", repeated)
          : tr("Applies to {0} of the {1} resources: {2} share the same name, so the change can't tell them apart.", targets.length, targets.length + repeated, repeated);
      card.appendChild(el("div", "cct-card-body cct-muted", why));
    }
    list.appendChild(card);
  });
  wrap.appendChild(list);

  const actions = el("div", "cct-actions");
  const checkedCount = state.optimizeChecked.size;
  const apply = el("button", "cct-btn cct-btn-primary", tr("Apply Selected ({0})", checkedCount));
  apply.title = totalSavings > 0 && !partial ? tr("Estimated combined savings: {0}/mo", usd(totalSavings)) : tr("Simulate the checked changes together.");
  apply.disabled = checkedCount === 0;
  apply.onclick = () => {
    const entries: ScenarioEntry[] = eligible
      .filter((_, i) => state.optimizeChecked.has(i))
      .flatMap((rec) =>
        optimizeTargets(rec).targets.map((target) =>
          rec.remove
            ? { target, flags: [], remove: true }
            : { target, flags: Object.entries(rec.flags ?? {}).map(([key, value]) => ({ key, value })) },
        ),
      );
    if (entries.length === 0) return;
    vscode.postMessage({ type: "applyOptimize", entries });
  };
  actions.appendChild(apply);

  const cancel = el("button", "cct-btn", tr("Cancel"));
  cancel.onclick = () => {
    state.showOptimize = false;
    render();
  };
  actions.appendChild(cancel);

  wrap.appendChild(actions);
  return wrap;
}

render();

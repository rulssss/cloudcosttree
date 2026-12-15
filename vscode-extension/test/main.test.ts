// Drives the real compiled-from-source webview module (media/main.ts) the
// same way panel.ts does: postMessage-shaped window "message" events in,
// DOM assertions out. No CLI/network/terraform involved — comparison.json
// and analysis.json are real `cloudcosttree diff`/`analyze --export json`
// output, captured once as fixtures, so the shape stays honest to what the
// CLI actually emits.
//
// The module is imported exactly once (not per-test) because it registers
// a top-level `window.addEventListener("message", ...)` with no teardown —
// re-importing per test would stack listeners across tests sharing this
// file's jsdom environment. Each incoming "analysis"/"comparison" message
// already clears the other mode's state (see the switch in media/main.ts),
// so sequential tests stay isolated on the data that matters here.
import { readFileSync } from "fs";
import { join } from "path";
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import type { ComparisonResult, AnalysisResult, HistoryCompareResult } from "../src/types";

const comparisonFixture: ComparisonResult = JSON.parse(readFileSync(join(__dirname, "fixtures/comparison.json"), "utf8"));
// A real `cloudcosttree history compare a b --group-by-tag team --export
// json:-` run against two saved snapshots of the bundled demo infra (one
// resource resized+retagged, one added, one removed) — captured, not
// synthesized. by_tag.changed is a genuine JSON `null` here: at capture
// time, pkg/history/compare_by_tag.go's CompareByTag built Changed as a
// `var x []T` only ever assigned via append, so an empty result serialized
// as `null`, not `[]`. That Go-side bug is now fixed (make([]T, 0, ...)),
// so a CLI built after the fix always sends `[]` — but this fixture is kept
// exactly as captured, because an OLDER cloudcosttree binary already
// installed on some user's PATH (see cliRunner.ts's binaryPath/
// assertHasScore comments on version skew) can still send `null` for years
// to come. Every list-rendering helper in the "history comparison" describe
// block below must keep tolerating that without throwing.
const historyCompareFixture: HistoryCompareResult = JSON.parse(readFileSync(join(__dirname, "fixtures/history-compare.json"), "utf8"));
const analysisFixture: AnalysisResult = JSON.parse(readFileSync(join(__dirname, "fixtures/analysis.json"), "utf8"));
// A real `cloudcosttree-pro analyze --with-usage --export json:-` run
// against 3 throwaway AWS resources (an idle t3.micro, an unattached EBS
// volume, an unassociated Elastic IP) created specifically to verify this
// — not synthesized. Confirms the extension needs zero special rendering
// for --with-usage's recommendations: they're plain FinOpsRecommendation
// entries, same shape as everything else in this array.
const analysisWithUsageFixture: AnalysisResult = JSON.parse(readFileSync(join(__dirname, "fixtures/analysis-with-usage.json"), "utf8"));
// A real, Free-tier `cloudcosttree analyze --export json:-` run (no
// --with-usage, no AWS calls at all) against a 3-resource fixture (a plain
// t3.micro, an sqs queue, a lambda_function) — captured, not synthesized.
// Both the sqs and lambda_function resources come back assumed_volume=true,
// each with their own real assumed_volume_reason text.
const analysisAssumedVolumeFixture: AnalysisResult = JSON.parse(readFileSync(join(__dirname, "fixtures/analysis-assumed-volume.json"), "utf8"));
// Unlike every other fixture in this file, these two are NOT captured CLI
// output: this feature's confidence range only ever appears on a resource
// with several real days of CloudWatch history (pkg/cost/prices.go's
// UsageBasedMonthlyRange), and no AWS account reachable from this
// environment had one at hand when this was written. Hand-built instead,
// but every number is still real: monthly_usd is one SQS queue's exact
// UsageBasedMonthly formula ($0.0000004/request), and the range is that
// same catalog's real UsageBasedMonthlyRange formula (coefficient of
// variation off 14 synthetic daily NumberOfMessagesSent values, scaled via
// pkg/usage/cloudwatch.go's real dailyMonthlyEquivalentStdDev/
// monthlyInvocationsFromWindowSum math) — only the underlying 14 daily
// datapoints are invented, because they're the one input real CloudWatch
// history would have supplied. Replace with a real `--with-usage` capture
// once a devtest AWS account has a usage-priced resource with enough
// history to produce one.
const analysisWithUsageRangeFixture: AnalysisResult = JSON.parse(readFileSync(join(__dirname, "fixtures/analysis-with-usage-range.json"), "utf8"));
// Same provenance and same underlying SQS queue as analysisWithUsageRangeFixture
// above, reshaped into a diff (current_tree/modified) — this is what
// confirms runDiff's `-with-usage` fix (cmd/cloudcosttree/main.go, cli.go's
// parseDiffCLI) threads the confidence range into resourceDiffNode the same
// way it already reached resourceCostNode.
const comparisonWithUsageRangeFixture: ComparisonResult = JSON.parse(readFileSync(join(__dirname, "fixtures/comparison-with-usage-range.json"), "utf8"));
// The exact stderr from the Free-tier binary against the same input (no
// AWS calls made at all — license_gate.go's fetchUsageRecommendations
// returns before any of them on Free), run through extractNotices.
const freeUsageNotices = [
  "note: --with-usage requires CloudCostTree Roots — Lambda costs stay based on any --usage file or the documented assumed volume. Upgrade: cloudcosttree license buy",
  "note: --with-usage requires CloudCostTree Roots — an Auto Scaling Group using mixed_instances_policy stays unpriced. Upgrade: cloudcosttree license buy",
  "note: --with-usage requires CloudCostTree Roots — this run continues without real CloudWatch/Spot data. Upgrade: cloudcosttree license buy",
  "note: Cost guardrails and tag/FinOps policies (6 policies found) require CloudCostTree Roots — this run stays informational. Upgrade: cloudcosttree license buy",
];

function send(data: unknown): void {
  window.dispatchEvent(new MessageEvent("message", { data }));
}

function text(el: Element | null): string | null {
  return el ? el.textContent?.trim() ?? null : null;
}

function countNodes(nodes: { children?: unknown[] }[]): number {
  return nodes.reduce((acc, n) => acc + 1 + countNodes((n.children as typeof nodes) ?? []), 0);
}

let mainModule: typeof import("../media/main");
// The webview's acquireVsCodeApi() object, kept so tests can read what it
// posted back to the extension.
const vscodeApi = { postMessage: vi.fn(), getState: () => undefined, setState: () => {} };

beforeAll(async () => {
  (window as unknown as { acquireVsCodeApi: () => unknown }).acquireVsCodeApi = () => vscodeApi;
  // jsdom has no real <canvas> 2D context; Chart.js just no-ops (and logs a
  // caught error) when getContext returns null, which is fine here — these
  // tests assert DOM structure, not chart pixels.
  HTMLCanvasElement.prototype.getContext = (() => null) as typeof HTMLCanvasElement.prototype.getContext;

  mainModule = await import("../media/main");
});

beforeEach(() => {
  document.body.innerHTML = '<div id="root"></div>';
});

function root(): HTMLElement {
  return document.getElementById("root")!;
}

describe("comparison mode", () => {
  beforeEach(() => {
    send({ type: "comparison", data: comparisonFixture, baselinePath: "main.tf", currentPath: "v2/main.tf" });
    send({ type: "loading", loading: false });
  });

  it("renders Baseline / Current / Delta / Cost Score tiles", () => {
    const labels = [...root().querySelectorAll(".cct-tile-label")].map(text);
    expect(labels).toEqual(["Baseline", "Current", "Delta", "Cost Score"]);
    const values = [...root().querySelectorAll(".cct-tile-value")].map(text);
    expect(values[0]).toContain(comparisonFixture.baseline_monthly_usd.toFixed(2));
    expect(values[1]).toContain(comparisonFixture.current_monthly_usd.toFixed(2));
    expect(values[3]).toContain(comparisonFixture.score.grade);
    expect(values[3]).toContain(String(comparisonFixture.score.numeric));
  });

  it("renders Added/Modified/Removed section titles with counts matching the fixture", () => {
    const titles = [...root().querySelectorAll(".cct-section-title")].map(text);
    expect(titles).toContain(`Added (${comparisonFixture.added.length})`);
    expect(titles).toContain(`Modified (${comparisonFixture.modified.length})`);
    expect(titles).toContain(`Removed (${comparisonFixture.removed.length})`);
    expect(titles).toContain("Infrastructure Tree");
  });

  it("renders one diff card per added+modified+removed entry", () => {
    const expectedCount = comparisonFixture.added.length + comparisonFixture.modified.length + comparisonFixture.removed.length;
    expect(root().querySelectorAll(".cct-card").length).toBe(expectedCount);
  });

  it("does not render the right-hand detail/what-if panel", () => {
    expect(root().querySelector(".cct-right")).toBeNull();
  });

  it("renders the current-state tree, including nested children", () => {
    const nodes = root().querySelectorAll(".cct-node");
    expect(nodes.length).toBe(countNodes(comparisonFixture.current_tree));
  });

  it("tree is read-only — clicking a node is a no-op", () => {
    const before = root().innerHTML;
    const firstNode = root().querySelector(".cct-node") as HTMLElement;
    firstNode.click();
    expect(root().innerHTML).toBe(before);
  });
});

describe("plain analysis mode (comparison-mode regression check)", () => {
  beforeEach(() => {
    send({ type: "analysis", data: analysisFixture, filePath: "main.tf" });
    send({ type: "loading", loading: false });
  });

  it("tree rows carry the full name and type as a tooltip, and always keep the price", () => {
    const rows = [...root().querySelectorAll(".cct-tree .cct-node")];
    expect(rows.length).toBeGreaterThan(0);
    for (const row of rows) {
      const name = row.querySelector(".cct-node-name") as HTMLElement;
      const type = row.querySelector(".cct-node-type") as HTMLElement;
      expect(name.title).toBe(text(name));
      expect(type.title).toBe(text(type));
      expect(text(row.querySelector(".cct-node-cost"))).toMatch(/\/mo$|^\(free\)$|^\[Not available\]$/);
    }
  });

  it("renders Monthly / Daily / Resources / Provider / Cost Score tiles, not the comparison tiles", () => {
    const labels = [...root().querySelectorAll(".cct-tile-label")].map(text);
    expect(labels).toEqual(["Monthly", "Daily", "Resources", "Provider", "Cost Score"]);
    const values = [...root().querySelectorAll(".cct-tile-value")].map(text);
    expect(values[4]).toContain(analysisFixture.score.grade);
    expect(values[4]).toContain(String(analysisFixture.score.numeric));
  });

  it("renders the right-hand detail/what-if panel", () => {
    expect(root().querySelector(".cct-right")).not.toBeNull();
  });

  it("renders the full tree, including nested children", () => {
    const nodes = root().querySelectorAll(".cct-node");
    expect(nodes.length).toBe(countNodes(analysisFixture.resources));
  });

  it("clicking a tree node opens the detail panel (not read-only)", () => {
    const firstNode = root().querySelector(".cct-node") as HTMLElement;
    firstNode.click();
    expect(root().querySelector(".cct-panel .cct-back")).not.toBeNull();
  });
});

describe("history comparison mode", () => {
  beforeEach(() => {
    send({ type: "historyComparison", data: historyCompareFixture });
    send({ type: "loading", loading: false });
  });

  it("renders Before/After/Delta/Cost Score tiles labeled with the snapshot names", () => {
    const labels = [...root().querySelectorAll(".cct-tile-label")].map(text);
    expect(labels).toEqual([
      `Before (${historyCompareFixture.before.name})`,
      `After (${historyCompareFixture.after.name})`,
      "Delta",
      "Cost Score",
    ]);
    const values = [...root().querySelectorAll(".cct-tile-value")].map(text);
    expect(values[0]).toContain(historyCompareFixture.result.total_before.toFixed(2));
    expect(values[1]).toContain(historyCompareFixture.result.total_after.toFixed(2));
    expect(values[3]).toContain(historyCompareFixture.result.grade_before);
    expect(values[3]).toContain(historyCompareFixture.result.grade_after);
  });

  it("does not render the toolbar, tree, charts, or right-hand detail panel — this mode has no resource tree to show", () => {
    expect(root().querySelector(".cct-toolbar")).toBeNull();
    expect(root().querySelector(".cct-node")).toBeNull();
    expect(root().querySelector(".cct-right")).toBeNull();
  });

  it("renders Cost by Type / Added / Removed / Changed section titles with counts matching the fixture", () => {
    const titles = [...root().querySelectorAll(".cct-section-title")].map(text);
    expect(titles).toContain(`Cost by Type (${historyCompareFixture.result.by_type!.length})`);
    expect(titles).toContain(`Added (${historyCompareFixture.result.added!.length})`);
    expect(titles).toContain(`Removed (${historyCompareFixture.result.removed!.length})`);
    expect(titles).toContain(`Changed (${historyCompareFixture.result.changed!.length})`);
  });

  it("renders the Changed entry's cause", () => {
    const bodies = [...root().querySelectorAll(".cct-card-body")].map(text);
    expect(bodies.some((b) => b!.includes("cause: config"))).toBe(true);
  });

  // The fixture's by_tag.changed is a real JSON `null` (see the fixture's
  // own comment above), not `[]` — this is the regression check for that:
  // rendering must show "Changed (0)" plus "None.", not throw trying to
  // read .length or iterate null.
  it("renders the by_tag section, including a null Changed list as an empty (0) section instead of throwing", () => {
    const titles = [...root().querySelectorAll(".cct-section-title")].map(text);
    expect(titles).toContain(`Allocation by Tag: ${historyCompareFixture.by_tag!.tag_key}`);
    expect(titles).toContain(`Groups (${historyCompareFixture.by_tag!.groups!.length})`);
    expect(titles).toContain(`Moved (${historyCompareFixture.by_tag!.moved!.length})`);
    expect(titles).toContain("Changed (0)");
    expect(historyCompareFixture.by_tag!.changed).toBeNull(); // sanity-check the fixture itself still reflects the real CLI quirk
  });

  it("renders a Moved card showing the from-group/to-group transition", () => {
    const moved = historyCompareFixture.by_tag!.moved![0];
    const headers = [...root().querySelectorAll(".cct-card-header")].map(text);
    expect(headers.some((h) => h === `${moved.path}${moved.from_group} → ${moved.to_group}`)).toBe(true);
  });
});

describe("error handling", () => {
  it("renders the CLI's error message in a dismissible banner", () => {
    const message = "cloudcosttree diff main.tf broken.yaml\nError: could not compute current: parse config file: yaml: line 1: did not find expected ','";
    send({ type: "error", message });
    send({ type: "loading", loading: false });

    const banner = root().querySelector(".cct-error");
    expect(banner).not.toBeNull();
    expect(banner!.textContent).toContain("could not compute current");

    const dismiss = banner!.querySelector(".cct-error-dismiss") as HTMLElement;
    dismiss.click();
    expect(root().querySelector(".cct-error")).toBeNull();
  });
});

// "Cost by Resource Type" is a Chart.js horizontal bar chart (indexAxis:
// "y") whose y-axis category ticks are raw Terraform resource type strings.
// Chart.js's own tick layout clips labels that don't fit the column from the
// *start* rather than truncating (confirmed via a real screenshot:
// "cloudfront_distribution" rendered as "oudfront_distribution", missing its
// leading "cl"). truncateChartLabel is the pure helper the y-axis tick
// callback in renderCharts() uses to truncate from the end instead, so the
// leading, most-identifying part of the type stays visible. jsdom has no
// real <canvas> 2D context (see beforeAll above), so Chart.js itself never
// actually lays out ticks in this test environment — this exercises the
// helper directly rather than Chart.js's rendered output.
describe("chart label truncation (Cost by Resource Type y-axis)", () => {
  it("leaves short labels untouched", () => {
    expect(mainModule.truncateChartLabel("aws_instance")).toBe("aws_instance");
  });

  it("truncates a long label from the end with a trailing ellipsis, keeping the identifying prefix", () => {
    expect(mainModule.truncateChartLabel("cloudfront_distribution")).toBe("cloudfront_distributi…");
  });

  it("respects a custom character budget", () => {
    expect(mainModule.truncateChartLabel("cloudfront_distribution", 10)).toBe("cloudfron…");
  });

  // A fixed-width measure (7px per character) stands in for canvas
  // measureText, which jsdom doesn't implement.
  const measure = (s: string) => s.length * 7;

  it("fits a label to a pixel width, keeping its start, even under the character cap", () => {
    // 20 chars = 140px: under the 22-char cap, yet wider than a ~125px
    // y axis — exactly what got clipped to "oudwatch_log_group".
    expect(mainModule.fitLabelToWidth("cloudwatch_log_group", 125, measure)).toBe("cloudwatch_log_g…");
  });

  it("leaves a label that already fits untouched", () => {
    expect(mainModule.fitLabelToWidth("alb", 125, measure)).toBe("alb");
  });

  it("degrades to one character plus an ellipsis in an extremely narrow axis", () => {
    expect(mainModule.fitLabelToWidth("nat_gateway", 5, measure)).toBe("n…");
  });
});

describe("Cost Distribution doughnut (slices + HTML legend)", () => {
  const entry = (rank: number, resource: string, monthly: number, type?: string) => ({
    rank,
    resource,
    type,
    pct_of_total: monthly,
    monthly_usd: monthly,
  });

  it("shows every resource when there are 8 or fewer", () => {
    const entries = Array.from({ length: 8 }, (_, i) => entry(i + 1, `r${i}`, 10 - i));
    const slices = mainModule.pieSlices(entries);
    expect(slices).toHaveLength(8);
    expect(slices.some((s) => s.others > 0)).toBe(false);
  });

  it("folds everything past the 7th into one Others slice so the doughnut still adds up to 100%", () => {
    const entries = Array.from({ length: 40 }, (_, i) => entry(i + 1, `r${i}`, 2.5));
    const slices = mainModule.pieSlices(entries);
    expect(slices).toHaveLength(8);
    const others = slices[7];
    expect(others.label).toBe("Others (33 resources)");
    expect(others.others).toBe(33);
    expect(others.monthly).toBeCloseTo(33 * 2.5, 2);
    expect(slices.reduce((acc, s) => acc + s.pct, 0)).toBeCloseTo(100, 2);
  });

  it("tells apart two resources sharing one label by their type", () => {
    const labels = mainModule.disambiguatedLabels([
      entry(1, "api (module.ecs)", 15.48, "ecs_service"),
      entry(2, "api (module.ecs)", 15.48, "ecs_task_definition"),
      entry(3, "api (module.ecr)", 1, "ecr_repository"),
    ]);
    expect(labels).toEqual(["api · ecs_service (module.ecs)", "api · ecs_task_definition (module.ecs)", "api (module.ecr)"]);
  });

  it("shows the internal deduplicated task-definition type as the AWS type", () => {
    expect(mainModule.displayType("ecs_task_definition_referenced")).toBe("ecs_task_definition");
    expect(mainModule.displayType("ecs_service")).toBe("ecs_service");
  });

  it("keeps duplicate labels as-is when an older CLI sends no type", () => {
    const labels = mainModule.disambiguatedLabels([entry(1, "api (module.ecs)", 1), entry(2, "api (module.ecs)", 1)]);
    expect(labels).toEqual(["api (module.ecs)", "api (module.ecs)"]);
  });

  it("renders one legend row per slice with its full name, percentage and cost", async () => {
    send({ type: "analysis", data: analysisFixture, filePath: "main.tf" });
    send({ type: "loading", loading: false });
    // renderCharts runs on the next tick, after the canvases are attached.
    await new Promise((r) => setTimeout(r, 0));
    const rows = root().querySelectorAll("#cct-pie-legend .cct-legend-row");
    const expected = mainModule.pieSlices(analysisFixture.cost_distribution);
    expect(rows.length).toBe(expected.length);
    expect(text(rows[0].querySelector(".cct-legend-label"))).toBe(expected[0].label);
    expect(text(rows[0].querySelector(".cct-legend-value"))).toBe(`${expected[0].pct.toFixed(1)}% · $${expected[0].monthly.toFixed(2)}`);
    expect((rows[0] as HTMLElement).title).toContain(expected[0].title);
  });
});

describe("usage-aware analysis (--with-usage)", () => {
  it("shows the 'Roots' plan pill and the real recommendations, with no notice banner, on a clean Roots run", () => {
    send({ type: "analysis", data: analysisWithUsageFixture, filePath: "with-usage-test.yaml", usageNotices: [] });
    send({ type: "loading", loading: false });

    // The pill is a persistent Roots/Free plan indicator (see buildToolbar's
    // doc comment in media/main.ts) — it's always just "Roots"/"Free", not a
    // per-run "did --with-usage actually fetch data this time" badge; that
    // distinction now lives only in the pill's tooltip (title attribute).
    const pillEl = root().querySelector(".cct-usage-pill")!;
    expect(text(pillEl)).toBe("Roots");
    expect(pillEl.classList.contains("cct-usage-pill-free")).toBe(false);
    expect(root().querySelector(".cct-notice")).toBeNull();

    const cards = [...root().querySelectorAll(".cct-card-body")].map(text);
    expect(cards).toContain(
      "Confirmed unattached (ec2:DescribeVolumes, --with-usage) — no instance is using this volume. Delete it (after confirming it's not a deliberate standby/backup volume) to stop paying for it.",
    );
    expect(cards).toContain(
      "Confirmed unassociated (ec2:DescribeAddresses, --with-usage) — not attached to a running instance or network interface. AWS bills public IPv4 addresses whether in use or not, so this is paying for zero value; release it.",
    );
    expect(cards.some((c) => c!.includes("Current Spot price for t3.micro"))).toBe(true);
  });

  it("shows the Free upgrade nudge as a dismissible notice banner, and the 'Free' plan pill, when --with-usage was requested but never actually called AWS", () => {
    // Same tree/cost data, but as Free would report it: zero usage-aware
    // recommendations (finops.recommendations empty) and stderr's 4 real
    // notes (extractNotices, jsonUtil.ts) instead.
    const freeData: AnalysisResult = { ...analysisWithUsageFixture, tier: "free", finops: { potential_savings_usd: 0, recommendations: [] } };
    send({ type: "analysis", data: freeData, filePath: "with-usage-test.yaml", usageNotices: freeUsageNotices });
    send({ type: "loading", loading: false });

    // Same persistent plan-pill behavior as the Roots test above — Free
    // renders "Free" (with the -free variant class), never absent.
    const pillEl = root().querySelector(".cct-usage-pill")!;
    expect(text(pillEl)).toBe("Free");
    expect(pillEl.classList.contains("cct-usage-pill-free")).toBe(true);

    const banner = root().querySelector(".cct-notice");
    expect(banner).not.toBeNull();
    for (const notice of freeUsageNotices) {
      expect(banner!.textContent).toContain(notice);
    }

    const dismiss = banner!.querySelector(".cct-notice-dismiss") as HTMLElement;
    dismiss.click();
    expect(root().querySelector(".cct-notice")).toBeNull();
  });

  it("shows the loading overlay's usage-aware copy while a --with-usage run is in flight", () => {
    send({ type: "loading", loading: true, withUsage: true });
    expect(text(root().querySelector(".cct-loading-overlay"))).toContain("calling your AWS account");
  });
});

describe("usage-based confidence range (monthly_range_low_usd/high_usd)", () => {
  it("analyze mode: shows the ± marker in the tree, and the real range in the detail panel, for a resource with a measured range", () => {
    send({ type: "analysis", data: analysisWithUsageRangeFixture, filePath: "with-usage-range-test.yaml", usageNotices: [] });
    send({ type: "loading", loading: false });

    const node = analysisWithUsageRangeFixture.resources[0];
    const marker = root().querySelector(".cct-node-range-marker");
    expect(marker).not.toBeNull();
    expect(text(marker)).toBe("±");
    expect(marker!.getAttribute("title")).toBe(`Real measured range: $${node.monthly_range_low_usd!.toFixed(2)}–$${node.monthly_range_high_usd!.toFixed(2)}/mo`);

    (root().querySelector(".cct-node") as HTMLElement).click();
    const rangeRow = root().querySelector(".cct-detail-range");
    expect(rangeRow).not.toBeNull();
    expect(text(rangeRow)).toBe(`Real measured range: $${node.monthly_range_low_usd!.toFixed(2)} – $${node.monthly_range_high_usd!.toFixed(2)}/mo`);
  });

  it("analyze mode: shows neither the marker nor the detail row for a resource with no measured range", () => {
    // analysisFixture (the plain, non-usage fixture used throughout this
    // file) has no --with-usage data at all — none of its resources ever
    // carry monthly_range_low_usd/high_usd, the "nothing real was measured"
    // case (see ResourceCostNode's own doc comment in src/types.ts).
    send({ type: "analysis", data: analysisFixture, filePath: "main.tf" });
    send({ type: "loading", loading: false });

    expect(root().querySelector(".cct-node-range-marker")).toBeNull();

    (root().querySelector(".cct-node") as HTMLElement).click();
    expect(root().querySelector(".cct-detail-range")).toBeNull();
  });

  it("diff mode: shows the ± marker (with the range in its tooltip) on the read-only tree, with no detail panel to click into", () => {
    send({ type: "comparison", data: comparisonWithUsageRangeFixture, baselinePath: "baseline.yaml", currentPath: "current.yaml" });
    send({ type: "loading", loading: false });

    const node = comparisonWithUsageRangeFixture.current_tree[0];
    const marker = root().querySelector(".cct-node-range-marker");
    expect(marker).not.toBeNull();
    expect(marker!.getAttribute("title")).toBe(`Real measured range: $${node.monthly_range_low_usd!.toFixed(2)}–$${node.monthly_range_high_usd!.toFixed(2)}/mo`);

    // Same read-only contract as "comparison mode"'s own test above:
    // clicking never opens a detail panel in diff mode, range or not.
    const before = root().innerHTML;
    (root().querySelector(".cct-node") as HTMLElement).click();
    expect(root().innerHTML).toBe(before);
    expect(root().querySelector(".cct-detail-range")).toBeNull();
  });

  it("diff mode: the Modified section's own delta_monthly_usd card still renders correctly alongside the new range marker", () => {
    send({ type: "comparison", data: comparisonWithUsageRangeFixture, baselinePath: "baseline.yaml", currentPath: "current.yaml" });
    send({ type: "loading", loading: false });

    // Guards against the range marker regressing appendDiffSection's own
    // card (a completely separate render path from the tree row the marker
    // lives in) — the Modified list is where diff mode actually surfaces
    // delta_monthly_usd, unlike the tree row itself.
    const entry = comparisonWithUsageRangeFixture.modified[0];
    const headers = [...root().querySelectorAll(".cct-card-header")].map(text);
    expect(headers).toContain(`${entry.resource}+$${entry.delta_monthly_usd.toFixed(2)}`);
  });
});

// Fixtures for the item 1-5 additions. Hand-built like
// analysisWithUsageRangeFixture above, but every number is internally
// consistent: whole-stack effective = list total - savings; reconciliation
// delta = actual - estimate.
describe("confidence range on the total + commitment coverage + reconciliation", () => {
  const withRange: AnalysisResult = {
    ...analysisFixture,
    total_monthly_range_low_usd: analysisFixture.monthly_usd - 12,
    total_monthly_range_high_usd: analysisFixture.monthly_usd + 12,
  };
  const withCoverage: AnalysisResult = {
    ...analysisFixture,
    pricing_basis: "list_and_effective",
    commitment_coverage: {
      steady_state_list_monthly_usd: 300,
      steady_state_effective_monthly_usd: 220,
      commitment_savings_monthly_usd: 80,
      whole_stack_list_monthly_usd: analysisFixture.monthly_usd,
      whole_stack_effective_monthly_usd: analysisFixture.monthly_usd - 80,
      covered: [
        {
          resource: "m5.large [EC2]",
          units_covered: 2,
          units_declared: 3,
          list_monthly_usd: 300,
          effective_monthly_usd: 220,
          source: "Reserved Instance",
        },
      ],
      savings_plans: [{ type: "Compute", commitment_monthly_usd: 200, expires: "2027-03-01" }],
    },
  };
  const withReconcile: AnalysisResult = {
    ...analysisFixture,
    reconciliation: {
      window_days: 14,
      window_start: "2026-08-17",
      window_end: "2026-08-31",
      from_cache: false,
      resource_level_available: false,
      iac_estimate_monthly_usd: analysisFixture.monthly_usd,
      actual_monthly_usd: analysisFixture.monthly_usd - 30,
      delta_monthly_usd: -30,
      by_service: [
        { service: "Amazon Elastic Compute Cloud - Compute", in_iac: true, estimate_monthly_usd: 100, actual_monthly_usd: 90, delta_monthly_usd: -10 },
        { service: "Amazon Route 53", in_iac: false, estimate_monthly_usd: 0, actual_monthly_usd: 12, delta_monthly_usd: 12 },
      ],
      billed_not_in_iac: [{ service: "Amazon Route 53", in_iac: false, estimate_monthly_usd: 0, actual_monthly_usd: 12, delta_monthly_usd: 12 }],
    },
  };

  function tileValue(label: string): string | null {
    const tile = [...root().querySelectorAll(".cct-tile")].find((t) => text(t.querySelector(".cct-tile-label")) === label);
    return tile ? text(tile.querySelector(".cct-tile-value")) : null;
  }

  it("shows the measured range next to the Monthly tile value", () => {
    send({ type: "analysis", data: withRange, filePath: "main.tf" });
    send({ type: "loading", loading: false });
    const monthly = tileValue("Monthly")!;
    expect(monthly).toContain(`$${(withRange.monthly_usd - 12).toFixed(2)}`);
    expect(monthly).toContain(`$${(withRange.monthly_usd + 12).toFixed(2)}`);
  });

  it("no range field -> Monthly tile shows just the point value (regression)", () => {
    send({ type: "analysis", data: analysisFixture, filePath: "main.tf" });
    send({ type: "loading", loading: false });
    expect(tileValue("Monthly")).toBe(`$${analysisFixture.monthly_usd.toFixed(2)}`);
  });

  it("renders the Commitment Coverage section with list vs. effective and the whole-stack line", () => {
    send({ type: "analysis", data: withCoverage, filePath: "main.tf" });
    send({ type: "loading", loading: false });
    const titles = [...root().querySelectorAll(".cct-section-title")].map(text);
    expect(titles).toContain("Commitment Coverage");
    const body = root().textContent ?? "";
    expect(body).toContain("$300.00");
    expect(body).toContain("$80.00");
    expect(body).toContain("Whole-stack effective total");
    expect(body).toContain("m5.large [EC2]");
    expect(body).toContain("Compute Savings Plan");
    expect(tileValue("You pay")).toBe(`$${(analysisFixture.monthly_usd - 80).toFixed(2)}`);
  });

  it("renders the Reconciliation section with estimate/actual/delta and billed-not-in-IaC", () => {
    send({ type: "analysis", data: withReconcile, filePath: "main.tf" });
    send({ type: "loading", loading: false });
    const titles = [...root().querySelectorAll(".cct-section-title")].map(text);
    expect(titles).toContain("Reconciliation — estimate vs. actual");
    expect(titles.some((t) => t?.startsWith("Billed, not in your IaC"))).toBe(true);
    const body = root().textContent ?? "";
    expect(body).toContain("AWS actually billed");
    expect(body).toContain("-$30.00");
    expect(body).toContain("Amazon Route 53");
  });

  it("renders the drift breakdown — per-service classes and top resources", () => {
    const withDrift: AnalysisResult = {
      ...withReconcile,
      reconciliation: {
        ...withReconcile.reconciliation!,
        drift: {
          total_drift_monthly_usd: 29,
          drift_pct_of_estimate: 12.4,
          direction: "over",
          by_service: [
            {
              service: "Amazon Simple Storage Service",
              in_iac: true,
              estimate_monthly_usd: 12,
              actual_monthly_usd: 41,
              delta_monthly_usd: 29,
              abs_delta_monthly_usd: 29,
              class: "under-estimate",
              share_of_drift_pct: 100,
            },
            {
              service: "AWS Data Transfer",
              in_iac: false,
              estimate_monthly_usd: 0,
              actual_monthly_usd: 22.2,
              delta_monthly_usd: 22.2,
              abs_delta_monthly_usd: 22.2,
              class: "unmodeled-service",
            },
          ],
          on_track_service_count: 2,
          on_track_net_monthly_usd: 0.4,
          top_resources: [
            { resource: "web", resource_id: "i-0abc", service: "Amazon Elastic Compute Cloud - Compute", estimate_monthly_usd: 60, actual_monthly_usd: 78, delta_monthly_usd: 18 },
          ],
        },
      },
    };
    send({ type: "analysis", data: withDrift, filePath: "main.tf" });
    send({ type: "loading", loading: false });
    const titles = [...root().querySelectorAll(".cct-section-title")].map(text);
    expect(titles).toContain("Drift breakdown — where the delta comes from");
    expect(titles.some((t) => t?.startsWith("Top resources by drift"))).toBe(true);
    const body = root().textContent ?? "";
    expect(body).toContain("Total drift: +$29.00/month");
    expect(body).toContain("actual is 12% above the estimate");
    expect(body).toContain("under-estimate");
    expect(body).toContain("unmodeled-service");
    expect(body).toContain("2 more services within the noise threshold (net +$0.40)");
    expect(body).toContain("web / i-0abc");
  });

  it("no drift object -> no drift section (regression)", () => {
    send({ type: "analysis", data: withReconcile, filePath: "main.tf" });
    send({ type: "loading", loading: false });
    const titles = [...root().querySelectorAll(".cct-section-title")].map(text);
    expect(titles).not.toContain("Drift breakdown — where the delta comes from");
  });

  it("renders the by-cost-allocation-tag rollup and the long-window note", () => {
    const withTag: AnalysisResult = {
      ...withReconcile,
      reconciliation: {
        ...withReconcile.reconciliation!,
        window_days: 30,
        resource_level_skipped: true,
        tag_key: "Environment",
        by_tag: [
          { value: "prod", in_iac: true, estimate_monthly_usd: 250, actual_monthly_usd: 280, delta_monthly_usd: 30 },
          { value: "", in_iac: true, estimate_monthly_usd: 50, actual_monthly_usd: 52, delta_monthly_usd: 2 },
        ],
      },
    };
    send({ type: "analysis", data: withTag, filePath: "main.tf" });
    send({ type: "loading", loading: false });
    const titles = [...root().querySelectorAll(".cct-section-title")].map(text);
    expect(titles).toContain("By cost-allocation tag: Environment");
    const body = root().textContent ?? "";
    expect(body).toContain("(untagged)");
    expect(body).toContain("est $250.00 → actual $280.00");
    expect(body).toContain("longer than 14 days");
  });
});

describe("assumed usage volume (assumed_volume/assumed_volume_reason)", () => {
  it("Free tier: shows the ≈ marker on each assumed-volume node, the detail row, and the overview card with the upgrade nudge", () => {
    send({ type: "analysis", data: analysisAssumedVolumeFixture, filePath: "infra.yaml" });
    send({ type: "loading", loading: false });

    // Two of the fixture's three resources (sqs, lambda_function) are
    // assumed_volume=true; the ec2 one is not.
    const markers = root().querySelectorAll(".cct-node-assumed-marker");
    expect(markers.length).toBe(2);
    expect(text(markers[0])).toBe("≈");
    expect(markers[0].getAttribute("title")).toContain("Add --with-usage for a real number (CloudCostTree Roots).");

    const overviewCards = [...root().querySelectorAll(".cct-card-body")].map(text);
    expect(overviewCards.some((b) => b?.includes("1M requests/month"))).toBe(true);
    expect(overviewCards.some((b) => b?.includes("1M invocations/month"))).toBe(true);
    expect(overviewCards.every((b) => b?.includes("(CloudCostTree Roots)") || !b?.startsWith("Assumed"))).toBe(true);

    const assumedNode = [...root().querySelectorAll(".cct-node")].find((n) => text(n.querySelector(".cct-node-name")) === "jobs") as HTMLElement;
    assumedNode.click();
    const detailRow = root().querySelector(".cct-detail-assumed");
    expect(detailRow).not.toBeNull();
    expect(text(detailRow)).toContain("≈ Assumed 1M requests/month.");
    expect(text(detailRow)).toContain("(CloudCostTree Roots)");
  });

  it("Roots without --with-usage: nudges to pass the flag this run, not to upgrade", () => {
    const proNoFlag: AnalysisResult = { ...analysisAssumedVolumeFixture, tier: "pro", with_usage: false };
    send({ type: "analysis", data: proNoFlag, filePath: "infra.yaml" });
    send({ type: "loading", loading: false });

    const marker = root().querySelector(".cct-node-assumed-marker")!;
    expect(marker.getAttribute("title")).toContain("Add --with-usage to this run for a real number.");
    expect(marker.getAttribute("title")).not.toContain("CloudCostTree Roots");
  });

  it("Roots with --with-usage already on: explains no real usage data landed this run, without asking to add a flag that's already set", () => {
    const proWithFlag: AnalysisResult = { ...analysisAssumedVolumeFixture, tier: "pro", with_usage: true };
    send({ type: "analysis", data: proWithFlag, filePath: "infra.yaml" });
    send({ type: "loading", loading: false });

    const marker = root().querySelector(".cct-node-assumed-marker")!;
    expect(marker.getAttribute("title")).toContain("No real usage data was available for this resource this run");
    expect(marker.getAttribute("title")).not.toContain("Add --with-usage");
  });

  it("shows neither the marker, the detail row, nor the overview section for a resource/report with nothing assumed", () => {
    send({ type: "analysis", data: analysisFixture, filePath: "main.tf" });
    send({ type: "loading", loading: false });

    expect(root().querySelector(".cct-node-assumed-marker")).toBeNull();
    const titles = [...root().querySelectorAll(".cct-section-title")].map(text);
    expect(titles).not.toContain("Assumed Usage Volume");

    (root().querySelector(".cct-node") as HTMLElement).click();
    expect(root().querySelector(".cct-detail-assumed")).toBeNull();
  });
});

describe("ECS assumed task size and counted What-If targets", () => {
  const ecsAnalysis = (): AnalysisResult => ({
    ...analysisAssumedVolumeFixture,
    resources: [
      {
        name: "api",
        type: "ecs_service",
        count: 4,
        hourly_usd: 0.05,
        weekly_usd: 8.29,
        monthly_usd: 36.04,
        assumed_volume: true,
        assumed_volume_reason: "the smallest Fargate task size (0.25 vCPU / 0.5 GB per task)",
        assumed_not_measurable: true,
      },
    ],
  } as AnalysisResult);

  it("doesn't suggest --with-usage for a size --with-usage can't measure", () => {
    send({ type: "analysis", data: ecsAnalysis(), filePath: "ecs.yaml" });
    send({ type: "loading", loading: false });

    const marker = root().querySelector(".cct-node-assumed-marker")!;
    expect(marker.getAttribute("title")).toContain("smallest Fargate task size");
    expect(marker.getAttribute("title")).not.toContain("--with-usage");
    const cards = [...root().querySelectorAll(".cct-card-body")].map(text);
    expect(cards.some((b) => b?.includes("smallest Fargate task size"))).toBe(true);
    expect(cards.some((b) => b?.includes("--with-usage"))).toBe(false);
  });

  it("doesn't offer the Fargate task size on an EC2-launch-type service", () => {
    const data = ecsAnalysis();
    data.resources = [{ ...data.resources[0], name: "workers", count: 1, monthly_usd: 0, free: true, assumed_volume: false, ecs_ec2_launch_type: true }];
    send({ type: "analysis", data, filePath: "ecs.yaml" });
    send({ type: "loading", loading: false });
    const node = [...root().querySelectorAll(".cct-node")].find((n) => text(n.querySelector(".cct-node-name")) === "workers") as HTMLElement;
    node.click();
    send({
      type: "whatIfFields",
      resourceType: "ecs_service",
      fields: [
        { key: "ecs-vcpu", label: "Task vCPU", kind: "number", supportsDelta: true },
        { key: "ecs-memory", label: "Task memory (GB)", kind: "number", supportsDelta: true },
        { key: "hours-per-month", label: "Hours/month", kind: "number", supportsDelta: true },
      ],
    });
    const labels = [...root().querySelectorAll(".cct-whatif-form .cct-field-label")].map(text);
    expect(labels).toEqual(["Hours/month"]);
  });

  it("targets a counted resource by its name, not its \"api ×4\" label", () => {
    send({ type: "analysis", data: ecsAnalysis(), filePath: "ecs.yaml" });
    send({ type: "loading", loading: false });
    const node = [...root().querySelectorAll(".cct-node")].find((n) => text(n.querySelector(".cct-node-name")) === "api ×4") as HTMLElement;
    expect(node).toBeTruthy();
    node.click();
    send({ type: "whatIfFields", resourceType: "ecs_service", fields: [{ key: "ecs-vcpu", label: "Task vCPU", kind: "number", supportsDelta: true }] });

    const input = root().querySelector(".cct-whatif-form input") as HTMLInputElement;
    input.value = "1";
    vscodeApi.postMessage.mockClear();
    (root().querySelector(".cct-whatif-form") as HTMLFormElement).dispatchEvent(new Event("submit", { cancelable: true }));
    expect(vscodeApi.postMessage).toHaveBeenCalledWith(expect.objectContaining({ type: "whatIf", target: "api" }));
  });
});

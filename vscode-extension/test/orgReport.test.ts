// The organization report view (media/main.ts) and the extension's reading
// of `org report --export json:-` (jsonUtil.parseOrgReportOutput). All three
// fixtures are captured CLI output, not synthesized:
//   org-report.json        `org report examples/org-report/cloudcosttree-org.yaml`
//   org-report-failed.json the same org file plus a stack whose path doesn't
//                          exist, with --group-by-tag service
//   org-report-free.json   the same command on the Free plan (exit status 3)
import { readFileSync } from "fs";
import { join } from "path";
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { ORG_EXIT_ROOTS_REQUIRED, orgReportDownloadName, orgSaveFormat, outdatedBinaryMessage, parseOrgReportOutput, rootsNoticeText } from "../src/jsonUtil";
import type { AnalysisResult, OrgReport, OrgReportGroup, OrgReportStack } from "../src/types";

const raw = (name: string) => readFileSync(join(__dirname, "fixtures", name), "utf8");
const report: OrgReport = JSON.parse(raw("org-report.json"));
const failed: OrgReport = JSON.parse(raw("org-report-failed.json"));
const analysis: AnalysisResult = JSON.parse(raw("analysis.json"));

let mainModule: typeof import("../media/main");
const postMessage = vi.fn();

function send(data: unknown): void {
  window.dispatchEvent(new MessageEvent("message", { data }));
}

function texts(selector: string): string[] {
  return [...document.querySelectorAll(selector)].map((e) => e.textContent?.trim() ?? "");
}

beforeAll(async () => {
  (window as unknown as { acquireVsCodeApi: () => unknown }).acquireVsCodeApi = () => ({
    postMessage,
    getState: () => undefined,
    setState: () => {},
  });
  // jsdom has no canvas 2D context; Chart.js no-ops (see main.test.ts).
  HTMLCanvasElement.prototype.getContext = (() => null) as typeof HTMLCanvasElement.prototype.getContext;
  mainModule = await import("../media/main");
});

beforeEach(() => {
  document.body.innerHTML = '<div id="root"></div>';
  postMessage.mockClear();
});

describe("orgReportDownloadName", () => {
  it("matches the HTML page's own download name", () => {
    expect(orgReportDownloadName("Acme platform (EU)!", "2026-12-10T01:00:00Z")).toBe("acme-platform-eu-org-report-2026-12-10.html");
    expect(orgReportDownloadName("", undefined)).toBe("cloudcosttree-org-report.html");
  });
});

describe("orgSaveFormat", () => {
  it("picks the format from the chosen file's extension", () => {
    expect(orgSaveFormat("/r/acme.html")).toBe("html");
    expect(orgSaveFormat("/r/ACME.HTM")).toBe("html");
    expect(orgSaveFormat("/r/acme.json")).toBe("json");
    expect(orgSaveFormat("/r/acme.csv")).toBe("csv");
    expect(orgSaveFormat("/r/acme.md")).toBe("md");
    expect(orgSaveFormat("/r/acme.pdf")).toBeUndefined();
    expect(orgSaveFormat("/r/acme")).toBeUndefined();
  });
});

describe("outdatedBinaryMessage", () => {
  it("explains a CLI too old to know the org command (it prints its usage, nothing on stderr)", () => {
    const usage = "Please wait...\n\n\x1b[1mCloudCostTree\x1b[0m - a hierarchical cost estimate for one infrastructure file.\n\n\x1b[1mUsage:\x1b[0m\n\tcloudcosttree <infrastructure_file> [options]\n";
    const msg = outdatedBinaryMessage("/bin/cct-old", ["org", "report", "/x/cloudcosttree-org.yaml", "--export", "json:-"], usage);
    expect(msg).toContain('doesn\'t have the "org report" command');
    expect(msg).toContain("cloudcosttree.binaryPath");
    expect(msg).toContain("/bin/cct-old");
  });

  it("stays out of the way otherwise", () => {
    expect(outdatedBinaryMessage("cct", ["org", "report", "f.yaml"], "")).toBeUndefined();
    expect(outdatedBinaryMessage("cct", ["/infra/main.tf", "--export", "json:-"], "Usage:\n")).toBeUndefined();
  });
});

describe("parseOrgReportOutput", () => {
  it("reads a report", () => {
    const out = parseOrgReportOutput(raw("org-report.json"));
    expect(out.kind).toBe("report");
    if (out.kind === "report") expect(out.report.totals.stacks).toBe(5);
  });

  it("turns the Free plan's answer into a Roots-required result with the CLI's own message", () => {
    const out = parseOrgReportOutput(raw("org-report-free.json"));
    expect(out.kind).toBe("rootsRequired");
    if (out.kind === "rootsRequired") {
      expect(out.message).toContain("part of CloudCostTree Roots");
      expect(out.message).toContain("history compare <before> <after> --group-by-tag team");
    }
  });
});

describe("organization report view", () => {
  it("shows the totals, every stack and the top savings", () => {
    send({ type: "loading", loading: false });
    send({ type: "orgReport", data: report });
    expect(texts(".cct-title")).toContain("Acme platform");
    const tiles = texts(".cct-tile-value");
    expect(tiles[0]).toBe(`$${report.totals.monthly.toFixed(2)}`);
    expect(tiles[1]).toBe(`$${report.totals.potential_savings.toFixed(2)}`);
    const cards = texts(".cct-card-resource");
    for (const s of report.stacks) {
      expect(cards).toContain(s.name);
    }
    expect(texts(".cct-section-title")).toContain(`Top savings (${report.top_savings.length})`);
    expect(document.querySelectorAll("canvas").length).toBe(3);
  });

  it("marks the over-budget team and stack, in words as well as color", () => {
    send({ type: "orgReport", data: report });
    const alerts = [...document.querySelectorAll(".cct-card-alert")].map((c) => c.textContent ?? "");
    expect(alerts.some((t) => t.startsWith("payments$") && t.includes("OVER budget $1500.00"))).toBe(true);
    expect(alerts.some((t) => t.startsWith("payments-staging") && t.includes("OVER budget $200.00"))).toBe(true);
  });

  it("shows a failed stack's error and never a $0 for it", () => {
    send({ type: "orgReport", data: failed });
    const card = [...document.querySelectorAll(".cct-card")].find((c) => c.querySelector(".cct-card-resource")?.textContent === "billing-prod");
    expect(card?.textContent).toContain("not estimated");
    expect(card?.textContent).toContain("Not estimated: path not found: stacks/billing-prod");
    expect(card?.textContent).not.toContain("$0.00");
    expect(document.querySelector(".cct-notice")?.textContent).toContain("1 stack(s) could not be estimated");
    expect(texts(".cct-tile-value")[0].startsWith("≥ ")).toBe(true);
    expect(texts(".cct-section-title")).toContain('By tag "service" across all stacks');
  });

  it("shows a long Terraform error as its one-line summary, the full log folded away", () => {
    const stacks = failed.stacks.map((s) =>
      s.name === "billing-prod"
        ? { ...s, error: "terraform init failed: exit status 1\nDownloading...\nError: Failed to download module", error_summary: "terraform init failed: Failed to download module" }
        : s
    );
    send({ type: "orgReport", data: { ...failed, stacks } });
    const card = [...document.querySelectorAll(".cct-card")].find((c) => c.querySelector(".cct-card-resource")?.textContent === "billing-prod");
    expect(card?.querySelector(".cct-card-body.cct-org-error")?.textContent).toBe("Not estimated: terraform init failed: Failed to download module");
    expect(card?.querySelector(".cct-org-error-full pre")?.textContent).toContain("Downloading...");
  });

  it("asks the extension to write and open the HTML report", () => {
    send({ type: "orgReport", data: report });
    const button = [...document.querySelectorAll("button")].find((b) => b.textContent === "Open HTML report");
    button?.click();
    expect(postMessage).toHaveBeenCalledWith({ type: "openOrgReportHtml" });
  });

  it("leaves org mode when a plain analysis arrives", () => {
    send({ type: "orgReport", data: report });
    send({ type: "analysis", data: analysis, filePath: "main.tf", usageNotices: [] });
    expect(texts(".cct-title")).not.toContain("Acme platform");
  });
});

describe("org report labels", () => {
  const group = (over: Partial<OrgReportGroup>): OrgReportGroup => ({
    key: "k",
    monthly: 10,
    potential_savings: 0,
    stacks: 2,
    stacks_failed: 0,
    lower_bound: false,
    ...over,
  });
  const stack = (over: Partial<OrgReportStack>): OrgReportStack => ({
    name: "s",
    team: "t",
    account: "a",
    env: "e",
    source: "live",
    status: "ok",
    savings_detail: true,
    monthly: 5,
    unpriced_count: 0,
    ...over,
  });

  it("orgGroupCost", () => {
    expect(mainModule.orgGroupCost(group({}))).toBe("$10.00");
    expect(mainModule.orgGroupCost(group({ lower_bound: true, stacks_failed: 1 }))).toBe("≥ $10.00");
    expect(mainModule.orgGroupCost(group({ stacks_failed: 2, monthly: 0, lower_bound: true }))).toBe("not estimated");
  });

  it("orgStackCost", () => {
    expect(mainModule.orgStackCost(stack({}))).toBe("$5.00");
    expect(mainModule.orgStackCost(stack({ unpriced_count: 2 }))).toBe("≥ $5.00 (2 unpriced)");
    expect(mainModule.orgStackCost(stack({ unpriced_count: undefined, savings_detail: false }))).toBe("$5.00 (unpriced unknown)");
    expect(mainModule.orgStackCost(stack({ status: "error", monthly: undefined }))).toBe("not estimated");
  });

  it("orgStackSource and orgBudgetText", () => {
    expect(mainModule.orgStackSource(stack({ source: "snapshot", age_days: 20, stale: true }))).toBe("snapshot, 20 days old (stale)");
    expect(mainModule.orgStackSource(stack({ source: "snapshot", age_days: 0 }))).toBe("snapshot, today");
    expect(mainModule.orgBudgetText(100, "incomplete", 40)).toBe("budget $100.00: incomplete, not every cost is known (40.0%)");
    expect(mainModule.orgBudgetText(undefined, undefined, undefined)).toBe("");
    expect(mainModule.orgStackSource(stack({ source: "live", credential_free: true, assumed_volume: true }))).toBe(
      "live · no AWS creds · assumed usage"
    );
    expect(mainModule.orgStackSource(stack({ source: "live" }))).toBe("live");
  });

  it("orgNoticeLines mirrors the CLI's warnings", () => {
    const base = parseOrgReportOutput(raw("org-report.json"));
    if (base.kind !== "report") throw new Error("fixture");
    // The example itself runs credential-free with one Lambda on an assumed volume.
    expect(mainModule.orgNoticeLines(base.report.totals)).toHaveLength(2);
    const clean = { ...base.report.totals, stacks_failed: 0, stacks_credential_free: 0, stacks_assumed_volume: 0 };
    expect(mainModule.orgNoticeLines(clean)).toEqual([]);
    const lines = mainModule.orgNoticeLines({ ...clean, stacks_failed: 1, stacks_credential_free: 2, stacks_assumed_volume: 1 });
    expect(lines).toHaveLength(3);
    expect(lines[0]).toContain("never counted as $0");
    expect(lines[1]).toContain("2 stack(s) were estimated without AWS credentials");
    expect(lines[2]).toContain('"usage:" file');
  });
});

describe("rootsNoticeText", () => {
  it("turns the CLI's Roots notice on stderr into one line", () => {
    const esc = String.fromCharCode(27);
    const stderr =
      `${esc}[33mRoots:${esc}[0m The organization report (many stacks in one report:\n` +
      "       cost by team, account and environment, team budgets,\n" +
      "       top savings) is part of CloudCostTree Roots. Grouping\n" +
      "       one stack's cost changes by tag stays free:\n" +
      "       cloudcosttree history compare <before> <after>\n" +
      "       --group-by-tag team. Roots:\n" +
      "       https://cloudcosttree.com/roots\n";
    expect(rootsNoticeText(stderr)).toBe(
      "The organization report (many stacks in one report: cost by team, account and environment, team budgets, top savings) is part of CloudCostTree Roots. Grouping one stack's cost changes by tag stays free: cloudcosttree history compare <before> <after> --group-by-tag team. Roots: https://cloudcosttree.com/roots"
    );
    expect(ORG_EXIT_ROOTS_REQUIRED).toBe(3);
  });

  it("is empty when stderr has no Roots notice", () => {
    expect(rootsNoticeText("error: could not write x.html: permission denied\n")).toBe("");
  });
});

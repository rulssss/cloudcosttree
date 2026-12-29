// Recommendations that stand for several resources (resource_count,
// more_targets) and the organization report's stand-in / SAM notes. The
// fixtures are captured CLI output:
//   analysis-merged.json            analyze examples/plan-json/plan.json
//   analysis-merged-same-name.json  three gp2 volumes with the same name
//   org-report-sam.json             a SAM template plus those volumes
import { readFileSync } from "fs";
import { join } from "path";
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import type { AnalysisResult, FinOpsRecommendation, OrgReport } from "../src/types";

const load = (name: string) => JSON.parse(readFileSync(join(__dirname, "fixtures", name), "utf8"));
const merged: AnalysisResult = load("analysis-merged.json");
const sameName: AnalysisResult = load("analysis-merged-same-name.json");
const org: OrgReport = load("org-report-sam.json");

let mainModule: typeof import("../media/main");
const postMessage = vi.fn();
const send = (data: unknown) => window.dispatchEvent(new MessageEvent("message", { data }));
const button = (text: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.includes(text));
const analyze = (data: AnalysisResult) => {
  send({ type: "loading", loading: false });
  send({ type: "analysis", data, filePath: "plan.json", usageNotices: [] });
};

beforeAll(async () => {
  (window as unknown as { acquireVsCodeApi: () => unknown }).acquireVsCodeApi = () => ({
    postMessage,
    getState: () => undefined,
    setState: () => {},
  });
  HTMLCanvasElement.prototype.getContext = (() => null) as typeof HTMLCanvasElement.prototype.getContext;
  mainModule = await import("../media/main");
});

beforeEach(() => {
  document.body.innerHTML = '<div id="root"></div>';
  postMessage.mockClear();
});

describe("optimizeTargets", () => {
  const rec = (target?: string, more_targets?: string[]): FinOpsRecommendation => ({
    recommendation: "r", estimated_savings_usd: 1, category: "cost", severity: "low", target, more_targets,
  });
  it("keeps the targets that name one resource", () => {
    expect(mainModule.optimizeTargets(rec("a"))).toEqual({ targets: ["a"], repeated: 0 }); // an older CLI
    expect(mainModule.optimizeTargets(rec("v[0]", ["v[1]"]))).toEqual({ targets: ["v[0]", "v[1]"], repeated: 0 });
    expect(mainModule.optimizeTargets(rec("a", ["b", "A "]))).toEqual({ targets: ["b"], repeated: 2 });
    // This one says which ones it can't aim, and tells the rest apart.
    expect(mainModule.optimizeTargets({ ...rec("a#2", ["a#1", "b"]), unresolved_targets: ["b"] })).toEqual({ targets: ["a#2", "a#1"], repeated: 1 });
    expect(mainModule.optimizeTargets({ ...rec("b"), unresolved_targets: ["b"] })).toEqual({ targets: [], repeated: 1 });
    expect(mainModule.optimizeTargets(rec())).toEqual({ targets: [], repeated: 0 });
  });
});

describe("a recommendation for several resources", () => {
  it("says how many it sums, and Optimize changes every one", () => {
    analyze(merged);
    expect(document.body.textContent).toContain("Save $91.98/mo (3 resources)");
    button("⚡ Optimize")!.click();
    const box = document.querySelector<HTMLInputElement>(".cct-optimize-row input")!;
    expect(box.checked).toBe(false); // Graviton needs a review
    box.click();
    button("Apply Selected (1)")!.click();
    const flags = [{ key: "instance-type", value: "m6g.xlarge" }];
    expect(postMessage).toHaveBeenCalledWith({
      type: "applyOptimize",
      entries: [0, 1, 2].map((i) => ({ target: `module.app.aws_instance.web[${i}]`, flags })),
    });
  });

  it("offers no change it can't aim, and says why", () => {
    analyze(sameName);
    button("⚡ Optimize")!.click();
    const box = document.querySelector<HTMLInputElement>(".cct-optimize-row input")!;
    expect([box.checked, box.disabled]).toEqual([false, true]);
    expect(document.body.textContent).toContain("Can't be applied here: 3 share the same name");
    expect(button("Apply Selected (0)")!.disabled).toBe(true);
  });

  it("applies to the resources it can aim and drops the savings figure", () => {
    const data = structuredClone(sameName);
    data.finops!.recommendations[0].more_targets = ["data", "other"];
    analyze(data);
    button("⚡ Optimize")!.click();
    expect(document.body.textContent).toContain("Applies to 1 of the 3 resources: 2 share the same name");
    expect(button("Apply Selected (1)")!.title).not.toContain("$");
    button("Apply Selected (1)")!.click();
    expect(postMessage).toHaveBeenCalledWith({ type: "applyOptimize", entries: [{ target: "other", flags: [{ key: "volume-type", value: "gp3" }] }] });
  });
});

describe("organization report notes", () => {
  it("marks the stack with SAM resources, names them and counts it above", () => {
    send({ type: "loading", loading: false });
    send({ type: "orgReport", data: org });
    const card = (name: string) => [...document.querySelectorAll(".cct-card")].find((c) => c.querySelector(".cct-card-resource")?.textContent === name)?.textContent;
    expect(card("orders")).toContain("live · SAM not priced");
    expect(card("orders")).toContain("Api (Application)");
    expect(card("disks")).not.toContain("SAM");
    expect(document.querySelector(".cct-notice")?.textContent).toContain("1 stack has SAM resources");
    expect(document.body.textContent).toContain("$6.00/mo (3 resources)");
  });

  it("does the same for stand-in data", () => {
    const note = "KMS key alias/app was answered with a stand-in value";
    send({ type: "orgReport", data: { ...org, totals: { ...org.totals, stacks_stand_in_data: 1 }, stacks: [{ ...org.stacks[0], stand_in_data: note }] } });
    expect(document.body.textContent).toContain("live · stand-in data · SAM not priced");
    expect(document.body.textContent).toContain(note);
    expect(document.querySelector(".cct-notice")?.textContent).toContain("1 stack used stand-in values");
  });
});

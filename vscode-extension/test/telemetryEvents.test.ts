// telemetryEvents.ts is the pure property-shaping/bucketing layer behind
// telemetry.ts — kept free of any "vscode" import (same as jsonUtil.ts /
// pathContainment.ts) so the privacy-relevant logic is testable under plain
// vitest. These tests double as a guard that no raw count or dollar figure
// leaks into an event payload.
import { describe, expect, it } from "vitest";
import {
  analyzeProps,
  classifyError,
  compareProps,
  countBucket,
  durationBucket,
  fileKind,
  flagKeys,
  iamProps,
  omitUndefined,
  orgReportProps,
  whatIfProps,
} from "../src/telemetryEvents";

describe("orgReportProps", () => {
  it("carries buckets and booleans only, never counts, names or dollars", () => {
    const props = orgReportProps({
      outcome: "success",
      durationMs: 12_000,
      stacks: 7,
      stacksFailed: 1,
      liveStacks: 4,
      hasBudgets: true,
      overBudget: false,
      action: "view",
    });
    expect(props).toEqual({
      outcome: "success",
      durationBucket: "10-30s",
      stackBucket: "6-20",
      liveBucket: "1-5",
      someFailed: true,
      hasBudgets: true,
      overBudget: false,
      action: "view",
    });
  });

  it("drops what an error run doesn't know", () => {
    expect(orgReportProps({ outcome: "error", errorKind: "requires_pro", durationMs: 500, action: "html" })).toEqual({
      outcome: "error",
      errorKind: "requires_pro",
      durationBucket: "<1s",
      action: "html",
    });
  });
});

describe("countBucket", () => {
  it("buckets exact counts into coarse ranges", () => {
    expect(countBucket(0)).toBe("0");
    expect(countBucket(1)).toBe("1-5");
    expect(countBucket(5)).toBe("1-5");
    expect(countBucket(6)).toBe("6-20");
    expect(countBucket(20)).toBe("6-20");
    expect(countBucket(21)).toBe("21-50");
    expect(countBucket(200)).toBe("51-200");
    expect(countBucket(201)).toBe("200+");
    expect(countBucket(9999)).toBe("200+");
  });

  it("treats negatives / NaN as zero", () => {
    expect(countBucket(-3)).toBe("0");
    expect(countBucket(NaN)).toBe("0");
  });
});

describe("durationBucket", () => {
  it("buckets millisecond timings", () => {
    expect(durationBucket(0)).toBe("<1s");
    expect(durationBucket(999)).toBe("<1s");
    expect(durationBucket(1000)).toBe("1-3s");
    expect(durationBucket(9999)).toBe("3-10s");
    expect(durationBucket(15000)).toBe("10-30s");
    expect(durationBucket(60000)).toBe("30s+");
  });

  it("returns 'unknown' for a bad value", () => {
    expect(durationBucket(NaN)).toBe("unknown");
    expect(durationBucket(-1)).toBe("unknown");
  });
});

describe("fileKind", () => {
  it("classifies by extension only", () => {
    expect(fileKind("/x/main.tf")).toBe("terraform");
    expect(fileKind("/x/main.tofu")).toBe("terraform");
    expect(fileKind("/x/state.tfstate")).toBe("tfstate");
    expect(fileKind("/x/template.YAML")).toBe("yaml");
    expect(fileKind("/x/cdk.out/stack.json")).toBe("json");
    expect(fileKind("/x/notes.txt")).toBe("other");
  });

  it("reports a directory target", () => {
    expect(fileKind("/x/live/prod", true)).toBe("directory");
  });
});

describe("classifyError", () => {
  it("recognizes JSON parse failures", () => {
    let caught: unknown;
    try {
      JSON.parse("{ not json");
    } catch (err) {
      caught = err;
    }
    expect(classifyError(caught)).toBe("parse_error");
  });

  it("recognizes named CLI error classes by constructor name", () => {
    class CliError extends Error {}
    class RequiresProError extends CliError {}
    expect(classifyError(new CliError("boom"))).toBe("cli_error");
    expect(classifyError(new RequiresProError("pro only"))).toBe("requires_pro");
  });

  it("falls back to 'unknown'", () => {
    expect(classifyError("a string")).toBe("unknown");
    expect(classifyError(new Error("plain"))).toBe("unknown");
  });
});

describe("flagKeys", () => {
  it("returns sorted unique keys with values dropped", () => {
    expect(
      flagKeys([
        { key: "instance-type" },
        { key: "count" },
        { key: "instance-type" },
      ])
    ).toEqual(["count", "instance-type"]);
  });
});

describe("omitUndefined", () => {
  it("drops undefined-valued keys, keeps falsy ones", () => {
    expect(omitUndefined({ a: undefined, b: false, c: 0, d: "" })).toEqual({ b: false, c: 0, d: "" });
  });
});

describe("event property builders", () => {
  it("analyzeProps carries only coarse buckets, never raw counts or dollars", () => {
    const props = analyzeProps({
      outcome: "success",
      durationMs: 4200,
      withUsage: true,
      reconcile: false,
      flowLogs: false,
      fileKind: "terraform",
      provider: "aws",
      tier: "pro",
      totalResources: 37,
      billableResources: 12,
      hasFinops: true,
      hasReconciliation: false,
      hasCommitmentCoverage: false,
      hasMeasuredDataTransfer: false,
      hasPolicyViolations: false,
    });
    expect(props).toMatchObject({
      outcome: "success",
      durationBucket: "3-10s",
      resourceBucket: "21-50",
      billableBucket: "6-20",
      provider: "aws",
      tier: "pro",
      withUsage: true,
    });
    // No exact numbers except explicit booleans / small enumerable knobs.
    expect(props.totalResources).toBeUndefined();
    expect(props.billableResources).toBeUndefined();
    expect(JSON.stringify(props)).not.toMatch(/usd|\$|monthly/i);
  });

  it("analyzeProps on error omits result-derived fields", () => {
    const props = analyzeProps({
      outcome: "error",
      errorKind: "cli_error",
      durationMs: 500,
      withUsage: false,
      reconcile: false,
      flowLogs: false,
      fileKind: "yaml",
    });
    expect(props).toEqual({
      outcome: "error",
      errorKind: "cli_error",
      durationBucket: "<1s",
      withUsage: false,
      reconcile: false,
      flowLogs: false,
      fileKind: "yaml",
    });
  });

  it("whatIfProps keeps flag keys but not values", () => {
    const props = whatIfProps({
      outcome: "success",
      durationMs: 1500,
      mode: "scenario",
      flagKeys: ["count", "instance-type"],
      flagCount: 3,
      entryCount: 2,
      tier: "free",
    });
    expect(props).toMatchObject({
      mode: "scenario",
      flagKeys: ["count", "instance-type"],
      flagCount: 3,
      entryCount: 2,
      durationBucket: "1-3s",
    });
  });

  it("compareProps buckets change counts", () => {
    const props = compareProps({
      outcome: "success",
      durationMs: 800,
      mode: "file",
      withUsage: false,
      added: 3,
      modified: 25,
      removed: 0,
    });
    expect(props).toMatchObject({
      mode: "file",
      addedBucket: "1-5",
      modifiedBucket: "21-50",
      removedBucket: "0",
    });
    expect(JSON.stringify(props)).not.toMatch(/usd|\$/i);
  });

  it("iamProps reports only whether ARN-scoping config is set", () => {
    const props = iamProps({
      outcome: "success",
      durationMs: 2000,
      accountIdSet: true,
      regionSet: false,
      hasPrivescReview: true,
      hasScopeNotes: true,
    });
    expect(props).toMatchObject({
      accountIdSet: true,
      regionSet: false,
      hasPrivescReview: true,
      hasScopeNotes: true,
    });
  });
});

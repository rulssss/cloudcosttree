// Pure helpers for the extension's usage telemetry — no "vscode" import, so
// the bucketing/classification/property-shaping logic can be unit-tested in
// isolation (same split as jsonUtil.ts / costLensMatching.ts). telemetry.ts
// owns the vscode + https glue and calls into this.
//
// Everything here must stay compatible with README.md's Privacy section:
// coarse buckets, never raw counts that could fingerprint a project; the
// AWS provider string and resource-type keys (e.g. "aws_instance",
// "instance-type") but never names, addresses, paths, tags or dollar
// figures.
import * as path from "path";

export type TelemetryValue = string | number | boolean | string[] | undefined;
export type TelemetryProps = Record<string, TelemetryValue>;

// countBucket collapses an exact resource/change count into a coarse range,
// so the event says "a small stack" vs "a big one" without ever carrying a
// number precise enough to correlate two events as the same project.
export function countBucket(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "0";
  if (n <= 5) return "1-5";
  if (n <= 20) return "6-20";
  if (n <= 50) return "21-50";
  if (n <= 200) return "51-200";
  return "200+";
}

// durationBucket does the same for a wall-clock CLI run time (ms): useful
// for spotting "analyze got slow" regressions, coarse enough to be
// meaningless as an identifier.
export function durationBucket(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return "unknown";
  if (ms < 1000) return "<1s";
  if (ms < 3000) return "1-3s";
  if (ms < 10000) return "3-10s";
  if (ms < 30000) return "10-30s";
  return "30s+";
}

// fileKind reports what sort of infrastructure input was analyzed, inferred
// only from the path's extension (or "directory" for a Terragrunt/Atmos
// root) — never from the file's contents or its name.
export function fileKind(targetPath: string, isDirectory = false): string {
  if (isDirectory) return "directory";
  const ext = path.extname(targetPath).toLowerCase();
  switch (ext) {
    case ".tf":
    case ".tofu":
      return "terraform";
    case ".tfstate":
      return "tfstate";
    case ".json":
      return "json";
    case ".yaml":
    case ".yml":
      return "yaml";
    default:
      return "other";
  }
}

// classifyError maps a caught error to a small fixed set of categories. The
// error message itself is never sent (it can contain file paths); only
// which bucket it fell into.
export function classifyError(err: unknown): "requires_pro" | "parse_error" | "cli_error" | "unknown" {
  if (err instanceof SyntaxError) return "parse_error";
  if (err instanceof Error) {
    const name = err.constructor?.name ?? err.name;
    if (name === "RequiresProError") return "requires_pro";
    if (name === "CliError") return "cli_error";
  }
  return "unknown";
}

// flagKeys returns the sorted, de-duplicated set of what-if flag keys
// (e.g. "instance-type", "count", "region") — the knobs a user turned,
// with their values dropped.
export function flagKeys(flags: { key: string }[]): string[] {
  return [...new Set(flags.map((f) => f.key))].sort();
}

// omitUndefined keeps the payload tidy: a prop that wasn't computed for
// this run (e.g. errorKind on a success) is left out rather than sent null.
export function omitUndefined(props: TelemetryProps): TelemetryProps {
  const out: TelemetryProps = {};
  for (const [k, v] of Object.entries(props)) {
    if (v !== undefined) out[k] = v;
  }
  return out;
}

export interface AnalyzeEventInput {
  outcome: "success" | "error";
  errorKind?: string;
  durationMs: number;
  withUsage: boolean;
  reconcile: boolean;
  flowLogs: boolean;
  fileKind: string;
  // Present only on success — read off the parsed result.
  provider?: string;
  tier?: "free" | "pro";
  totalResources?: number;
  billableResources?: number;
  hasFinops?: boolean;
  hasReconciliation?: boolean;
  hasCommitmentCoverage?: boolean;
  hasMeasuredDataTransfer?: boolean;
  hasPolicyViolations?: boolean;
}

export function analyzeProps(input: AnalyzeEventInput): TelemetryProps {
  return omitUndefined({
    outcome: input.outcome,
    errorKind: input.errorKind,
    durationBucket: durationBucket(input.durationMs),
    withUsage: input.withUsage,
    reconcile: input.reconcile,
    flowLogs: input.flowLogs,
    fileKind: input.fileKind,
    provider: input.provider,
    tier: input.tier,
    resourceBucket: input.totalResources === undefined ? undefined : countBucket(input.totalResources),
    billableBucket: input.billableResources === undefined ? undefined : countBucket(input.billableResources),
    hasFinops: input.hasFinops,
    hasReconciliation: input.hasReconciliation,
    hasCommitmentCoverage: input.hasCommitmentCoverage,
    hasMeasuredDataTransfer: input.hasMeasuredDataTransfer,
    hasPolicyViolations: input.hasPolicyViolations,
  });
}

export interface WhatIfEventInput {
  outcome: "success" | "error";
  errorKind?: string;
  durationMs: number;
  mode: "single" | "scenario";
  flagKeys: string[];
  flagCount: number;
  entryCount?: number;
  tier?: "free" | "pro";
  someNotAvailable?: boolean;
}

export function whatIfProps(input: WhatIfEventInput): TelemetryProps {
  return omitUndefined({
    outcome: input.outcome,
    errorKind: input.errorKind,
    durationBucket: durationBucket(input.durationMs),
    mode: input.mode,
    flagKeys: input.flagKeys,
    flagCount: input.flagCount,
    entryCount: input.entryCount,
    tier: input.tier,
    someNotAvailable: input.someNotAvailable,
  });
}

export interface CompareEventInput {
  outcome: "success" | "error";
  errorKind?: string;
  durationMs: number;
  mode: "file" | "snapshots";
  withUsage?: boolean;
  groupByTag?: boolean;
  added?: number;
  modified?: number;
  removed?: number;
}

export function compareProps(input: CompareEventInput): TelemetryProps {
  return omitUndefined({
    outcome: input.outcome,
    errorKind: input.errorKind,
    durationBucket: durationBucket(input.durationMs),
    mode: input.mode,
    withUsage: input.withUsage,
    groupByTag: input.groupByTag,
    addedBucket: input.added === undefined ? undefined : countBucket(input.added),
    modifiedBucket: input.modified === undefined ? undefined : countBucket(input.modified),
    removedBucket: input.removed === undefined ? undefined : countBucket(input.removed),
  });
}

export interface IamEventInput {
  outcome: "success" | "error";
  errorKind?: string;
  durationMs: number;
  // Whether the ARN-scoping config (account id / region) is set — the Roots
  // upsell signal, no actual id/region value sent.
  accountIdSet: boolean;
  regionSet: boolean;
  hasPrivescReview?: boolean;
  // Whether some Resource couldn't be scoped to a full per-instance ARN
  // (type-only fallback or left "*"). No resource names or ARNs sent.
  hasScopeNotes?: boolean;
}

export function iamProps(input: IamEventInput): TelemetryProps {
  return omitUndefined({
    outcome: input.outcome,
    errorKind: input.errorKind,
    durationBucket: durationBucket(input.durationMs),
    accountIdSet: input.accountIdSet,
    regionSet: input.regionSet,
    hasPrivescReview: input.hasPrivescReview,
    hasScopeNotes: input.hasScopeNotes,
  });
}

export interface OrgReportEventInput {
  outcome: "success" | "error";
  errorKind?: string;
  durationMs: number;
  stacks?: number;
  stacksFailed?: number;
  liveStacks?: number;
  hasBudgets?: boolean;
  overBudget?: boolean;
  hasTrend?: boolean;
  hasDrift?: boolean;
  // "file": a saved org-report.json opened in the panel (no CLI run).
  action?: "view" | "html" | "save" | "file";
}

// Counts are bucketed like every other event; never names, paths, teams,
// accounts or dollar figures.
export function orgReportProps(input: OrgReportEventInput): TelemetryProps {
  return omitUndefined({
    outcome: input.outcome,
    errorKind: input.errorKind,
    durationBucket: durationBucket(input.durationMs),
    stackBucket: input.stacks === undefined ? undefined : countBucket(input.stacks),
    liveBucket: input.liveStacks === undefined ? undefined : countBucket(input.liveStacks),
    someFailed: input.stacksFailed === undefined ? undefined : input.stacksFailed > 0,
    hasBudgets: input.hasBudgets,
    overBudget: input.overBudget,
    hasTrend: input.hasTrend,
    hasDrift: input.hasDrift,
    action: input.action,
  });
}

// Thin wrapper around the `cloudcosttree` CLI binary. This is the ONLY
// place the extension talks to the outside world for pricing/analysis data
// — everything else (panel.ts, media/main.ts) works off the JSON this
// returns. No pricing/parsing logic is duplicated in TypeScript.
import { execFile } from "child_process";
import * as fsp from "fs/promises";
import * as os from "os";
import * as path from "path";
import * as vscode from "vscode";
import { resolveBinaryPath } from "./binaryInstaller";
import { cliLanguage, tr } from "./l10n";
import { buildScenarioPayload, decideWritebackOutcome, extractNotices, looksLikeJSON, ORG_EXIT_ROOTS_REQUIRED, OrgSaveFormat, outdatedBinaryMessage, parseOrgReportOutput, rootsNoticeText } from "./jsonUtil";
import {
  AnalysisResult,
  ComparisonResult,
  CostScore,
  HistoryCompareResult,
  OrgReport,
  HistorySnapshot,
  InstanceTypesResult,
  ScenarioEntry,
  WhatIfFlag,
  WhatIfResult,
} from "./types";

export class CliError extends Error {
  // exitCode/stderr are set when the CLI itself exited non-zero (run()),
  // so a caller can tell "needs Roots" (exit 3) from a real failure.
  constructor(message: string, readonly exitCode?: number, readonly stderr = "") {
    super(message);
  }
}

// JSON.parse only proves the CLI wrote *some* JSON — it says nothing about
// whether that JSON matches the shapes in types.ts (a hand-mirrored
// contract, not something the compiler can check against the actual
// subprocess output). An older or mismatched binary (e.g. a stale local
// dev build, or a cloudcosttree.binaryPath override pointing at one — see
// binaryInstaller.ts) can omit fields this extension now assumes are
// always there, like `score` (Cost Score is on every report shape as of
// the CLI's "Add Cost Score" change). Left unchecked, that surfaces as an
// uncaught TypeError deep in main.ts's rendering (reading `.grade` off
// `undefined`), which throws mid-render and leaves the webview body blank
// with no visible error — see appendScoreTile. Catch that mismatch here
// instead, at the actual system boundary, and turn it into a clear,
// actionable CliError that panel.ts already knows how to show as an error
// banner.
function assertHasScore<T extends { score?: CostScore }>(parsed: T, args: string[]): T {
  if (!parsed || typeof parsed.score?.grade !== "string" || typeof parsed.score?.numeric !== "number") {
    throw new CliError(
      `cloudcosttree ${args.join(" ")}\n` +
        tr(
          'Unexpected response: missing the "score" field. This usually means the cloudcosttree CLI binary is outdated (built before Cost Score shipped) or otherwise mismatched with this extension version. Check the cloudcosttree.binaryPath setting, or update/rebuild that binary.',
        ),
    );
  }
  return parsed;
}

// Thrown by execWriteback instead of plain CliError when the reason
// nothing was written is specifically "this plan doesn't include this
// feature" (see decideWritebackOutcome's requiresPro) rather than a real
// failure — panel.ts uses the distinction to show a plain upgrade notice
// instead of an alarming "Generate File failed" error.
export class RequiresProError extends CliError {}

// extensionContext is set once by init() (called from extension.ts's
// activate()) — resolveBinaryPath needs it for the extension's own storage
// directory when it has to download the CLI on this machine's first run.
let extensionContext: vscode.ExtensionContext | undefined;

export function init(context: vscode.ExtensionContext): void {
  extensionContext = context;
}

function config() {
  return vscode.workspace.getConfiguration("cloudcosttree");
}

// Whether the user has ever clicked "Enable" on the --with-usage consent
// modal (extension.ts, shown the first time cloudcosttree.withUsage flips
// to true) — kept separate from the setting itself so a settings.json edit
// or a Settings Sync roundtrip can flip the raw boolean without silently
// starting to make real AWS calls before the user has actually seen that
// modal on this machine.
const USAGE_CONSENT_KEY = "cloudcosttree.withUsageConsented";

export function hasUsageConsent(): boolean {
  return extensionContext?.globalState.get<boolean>(USAGE_CONSENT_KEY, false) ?? false;
}

export async function setUsageConsent(consented: boolean): Promise<void> {
  await extensionContext?.globalState.update(USAGE_CONSENT_KEY, consented);
}

/** True only once both the setting is on AND the one-time consent modal has been accepted. */
export function isUsageAwareEnabled(): boolean {
  return config().get<boolean>("withUsage", false) && hasUsageConsent();
}

// --reconcile has its own consent gate, separate from --with-usage: unlike
// every other AWS call the CLI makes, Cost Explorer bills the account $0.01
// per request, so turning this on must be a deliberate, informed choice.
const RECONCILE_CONSENT_KEY = "cloudcosttree.reconcileConsented";

export function hasReconcileConsent(): boolean {
  return extensionContext?.globalState.get<boolean>(RECONCILE_CONSENT_KEY, false) ?? false;
}

export async function setReconcileConsent(consented: boolean): Promise<void> {
  await extensionContext?.globalState.update(RECONCILE_CONSENT_KEY, consented);
}

/** True only once both cloudcosttree.reconcile is on AND its cost-aware consent modal was accepted. */
export function isReconcileEnabled(): boolean {
  return config().get<boolean>("reconcile", false) && hasReconcileConsent();
}

// --flow-logs has its own consent gate too: reading existing VPC Flow Logs
// via CloudWatch Logs Insights is billed by AWS (~$0.005/GB scanned), and the
// modal is also where the user is told this tool never *enables* Flow Logs.
const FLOW_LOGS_CONSENT_KEY = "cloudcosttree.flowLogsConsented";

export function hasFlowLogsConsent(): boolean {
  return extensionContext?.globalState.get<boolean>(FLOW_LOGS_CONSENT_KEY, false) ?? false;
}

export async function setFlowLogsConsent(consented: boolean): Promise<void> {
  await extensionContext?.globalState.update(FLOW_LOGS_CONSENT_KEY, consented);
}

/** True only once both cloudcosttree.flowLogs is on AND its cost-aware consent modal was accepted. */
export function isFlowLogsEnabled(): boolean {
  return config().get<boolean>("flowLogs", false) && hasFlowLogsConsent();
}

async function binaryPath(): Promise<string> {
  const configured = config().get<string>("binaryPath")?.trim() || "cloudcosttree";
  if (!extensionContext) {
    // Shouldn't happen outside a test harness that never called init() —
    // fall back to the configured/default value verbatim rather than
    // throwing, same as before this auto-download existed.
    return configured;
  }
  return resolveBinaryPath(extensionContext, configured);
}

// The CLI speaks VS Code's language, like the extension. Environment
// variables rather than --lang: a CLI from before v0.2.51 ignores them, but
// would reject the flag. The second one asks for the translations of the
// JSON's texts, which are always in English (see l10n.ts's cliText).
function cliEnv(): NodeJS.ProcessEnv {
  return { ...process.env, CLOUDCOSTTREE_LANG: cliLanguage(vscode.env.language), CLOUDCOSTTREE_JSON_TRANSLATIONS: "1" };
}

// commonArgs are the settings-driven flags shared by every invocation.
// Single-dash form here is deliberate: the CLI's normalizeLongFlags accepts
// either "-prices"/"--prices" for these particular flags, but only the
// single-dash form is guaranteed not to require that normalization step.
function commonArgs(): string[] {
  const args: string[] = [];
  const prices = config().get<string>("pricesPath")?.trim();
  const policies = config().get<string>("policiesPath")?.trim();
  if (prices) args.push("-prices", prices);
  if (policies) args.push("-policies", policies);
  if (config().get<boolean>("includeGovernance", false)) args.push("-include-governance");
  return args;
}

// Returns stderr alongside stdout on success too (not just on a failing
// exit) — --with-usage's non-fatal notes/warnings (Free's upgrade nudge,
// pkg/usage/client.go's missing-credentials/region/permission messages)
// print to stderr on an otherwise-successful, exit-0 run, and callers that
// care about them (analyzeFile, compareFiles) need to see them rather than
// have them silently discarded the way a plain stdout-only return would.
async function run(args: string[], cwd: string): Promise<{ stdout: string; stderr: string }> {
  const bin = await binaryPath();
  return new Promise((resolve, reject) => {
    execFile(bin, args, { cwd, env: cliEnv(), maxBuffer: 32 * 1024 * 1024 }, (err, stdout, stderr) => {
      if (err) {
        // A blocking policy violation (Roots's --policies, action: error)
        // makes the CLI exit non-zero *after* already writing a complete,
        // valid report to stdout — the right behavior for `ci check`
        // gating a build, but not for this panel, which has no "exit
        // code" concept of its own. If stdout is a real JSON document,
        // trust that over the exit code rather than discarding a perfectly
        // good report as "Command failed" (the caller's own JSON.parse
        // still renders any policy_violations it contains). A genuine
        // parse/crash error never gets this far: the CLI writes those to
        // stderr with no valid JSON on stdout at all.
        if (looksLikeJSON(stdout)) {
          resolve({ stdout, stderr: stderr ?? "" });
          return;
        }
        const message = stderr?.trim() || outdatedBinaryMessage(bin, args, stdout) || err.message;
        const code = typeof err.code === "number" ? err.code : undefined;
        reject(new CliError(`cloudcosttree ${args.join(" ")}\n${message}`, code, stderr ?? ""));
        return;
      }
      resolve({ stdout, stderr: stderr ?? "" });
    });
  });
}

// "-with-usage" is only meaningful for a plain analysis or a diff — the CLI
// itself ignores it for a what-if run (main.go hardcodes withUsage=false
// there: real CloudWatch data belongs to the resource as it exists today,
// not to a hypothetically-resized simulated version of it) — so this is
// deliberately not folded into commonArgs(), and runWhatIf/runScenario below
// never call it.
function usageArgs(withUsage: boolean): string[] {
  return withUsage ? ["-with-usage"] : [];
}

// --reconcile is gated the same way -with-usage is, plus its own $-cost
// consent — see isReconcileEnabled. When on, it also carries the optional
// window / cost-allocation-tag overrides from settings.
function reconcileArgs(reconcile: boolean): string[] {
  if (!reconcile) return [];
  const args = ["--reconcile"];
  const days = config().get<number>("reconcileDays", 0);
  if (typeof days === "number" && days >= 1) args.push("--reconcile-days", String(Math.floor(days)));
  const tag = (config().get<string>("costAllocationTag", "") || "").trim();
  if (tag) args.push("--cost-allocation-tag", tag);
  return args;
}

// --flow-logs is gated like -with-usage plus its own $-cost consent (see
// isFlowLogsEnabled). It takes no value; the CLI treats it as implying
// --with-usage.
function flowLogsArgs(flowLogs: boolean): string[] {
  return flowLogs ? ["--flow-logs"] : [];
}

// Flags that take no value at all — their mere presence means true (see
// cli.go's whatIfBooleanFlags). The what-if form only ever includes one of
// these when the user actually selected "true" ("(unchanged)" is filtered
// out before a flag ever reaches here), so there's never a real value to
// pass — sending one anyway (e.g. "--no-multi-az true") isn't ignored, it
// breaks the CLI's flag parser entirely (it falls through to printing the
// full --help usage, the same failure mode as an unrecognized flag).
const booleanFlags = new Set(["multi-az", "no-multi-az"]);

function whatIfArgs(flags: WhatIfFlag[], target?: string): string[] {
  const args: string[] = [];
  for (const f of flags) {
    args.push(`--${f.key}`);
    if (!booleanFlags.has(f.key)) {
      args.push(f.value);
    }
  }
  if (target) {
    args.push("--target", target);
  }
  return args;
}

// usageNotices is every "note:"/"warning:" line the CLI printed to stderr
// for this run (extractNotices) — empty whenever withUsage was false, since
// there's nothing --with-usage-related to report in that case.
export interface UsageAwareResult<T> {
  result: T;
  usageNotices: string[];
}

/** Runs a plain analysis (no what-if changes) and returns the parsed tree JSON. */
export async function analyzeFile(filePath: string, withUsage = false, reconcile = false, flowLogs = false): Promise<UsageAwareResult<AnalysisResult>> {
  const args = ["analyze", filePath, "--export", "json:-", ...commonArgs(), ...usageArgs(withUsage), ...reconcileArgs(reconcile), ...flowLogsArgs(flowLogs)];
  const { stdout, stderr } = await run(args, path.dirname(filePath));
  return { result: assertHasScore(JSON.parse(stdout) as AnalysisResult, args), usageNotices: extractNotices(stderr) };
}

/** Runs an analysis with one or more --whatif style flags applied. */
export async function runWhatIf(filePath: string, flags: WhatIfFlag[], target?: string): Promise<WhatIfResult> {
  const args = ["analyze", filePath, "--export", "json:-", ...commonArgs(), ...whatIfArgs(flags, target)];
  const { stdout } = await run(args, path.dirname(filePath));
  return assertHasScore(JSON.parse(stdout) as WhatIfResult, args);
}

/** Runs `diff <baseline> <current>` and returns the parsed comparison JSON. */
export async function compareFiles(baselinePath: string, currentPath: string, withUsage = false): Promise<UsageAwareResult<ComparisonResult>> {
  const args = ["diff", baselinePath, currentPath, "--export", "json:-", ...commonArgs(), ...usageArgs(withUsage)];
  const { stdout, stderr } = await run(args, path.dirname(currentPath));
  return { result: assertHasScore(JSON.parse(stdout) as ComparisonResult, args), usageNotices: extractNotices(stderr) };
}

/**
 * Runs `history list --export json:-` and returns every saved snapshot
 * (newest-first, per pkg/history/store.go). No file argument: snapshots
 * live in ~/.cloudcosttree/history, not per-workspace, so cwd is just
 * os.tmpdir() (see listInstanceTypes above for the same reasoning).
 * Deliberately skips commonArgs(): parseHistoryListCLI only recognizes
 * -export, not -prices/-policies/-include-governance — passing those makes
 * the CLI reject the command and print its usage instead of JSON, the same
 * trap listInstanceTypes' own comment documents for list-instance-types.
 */
export async function listSnapshots(): Promise<HistorySnapshot[]> {
  const args = ["history", "list", "--export", "json:-"];
  const { stdout } = await run(args, os.tmpdir());
  return JSON.parse(stdout) as HistorySnapshot[];
}

/**
 * Runs `history compare <nameA> <nameB> [--group-by-tag <key>]` and returns
 * the parsed {before, after, result, by_tag?} envelope (pkg/tree/
 * export_history.go's historyCompareJSON). Same no-commonArgs() reasoning
 * as listSnapshots: parseHistoryCompareCLI only recognizes -export/
 * -group-by-tag/the drift flags.
 */
export async function compareSnapshots(nameA: string, nameB: string, groupByTag?: string): Promise<HistoryCompareResult> {
  const args = ["history", "compare", nameA, nameB, "--export", "json:-", ...(groupByTag ? ["--group-by-tag", groupByTag] : [])];
  const { stdout } = await run(args, os.tmpdir());
  return JSON.parse(stdout) as HistoryCompareResult;
}

// orgArgs are the settings flags `org report` accepts: only the price
// catalog. commonArgs() also carries -policies/-include-governance, which
// `org report` rejects as unknown flags.
function orgArgs(): string[] {
  const prices = config().get<string>("pricesPath")?.trim();
  return prices ? ["-prices", prices] : [];
}

/**
 * Runs `org report <orgFile> --export json:-` (CloudCostTree Roots) from the
 * org file's own folder. On Free the CLI exits 3 with a
 * {"error":"roots_required"} document on stdout, which becomes a
 * RequiresProError here. Stacks that fail don't fail the command: they come
 * back as rows with status "error".
 */
export async function runOrgReport(orgFile: string): Promise<OrgReport> {
  const args = ["org", "report", orgFile, "--export", "json:-", ...orgArgs()];
  const { stdout } = await run(args, path.dirname(orgFile));
  const out = parseOrgReportOutput(stdout);
  if (out.kind === "rootsRequired") throw new RequiresProError(out.message);
  return out.report;
}

/**
 * Writes the org report to outPath in one format (`--export <format>:<path>`),
 * for "Save report…": html (one self-contained file), json, csv or md.
 */
export async function saveOrgReport(orgFile: string, outPath: string, format: OrgSaveFormat): Promise<void> {
  try {
    await run(["org", "report", orgFile, "--export", `${format}:${outPath}`, ...orgArgs()], path.dirname(orgFile));
  } catch (err) {
    // Writing to a file leaves stdout empty, so "needs Roots" only shows as
    // the exit status and the notice on stderr (the view reads it from JSON).
    if (err instanceof CliError && err.exitCode === ORG_EXIT_ROOTS_REQUIRED) {
      throw new RequiresProError(rootsNoticeText(err.stderr) || err.message);
    }
    throw err;
  }
}

/**
 * Writes the org report's static HTML + JSON into outDir (`--out`) and
 * returns the index.html path.
 */
export async function writeOrgReportSite(orgFile: string, outDir: string): Promise<string> {
  const args = ["org", "report", orgFile, "--export", "json:-", "--out", outDir, ...orgArgs()];
  const { stdout } = await run(args, path.dirname(orgFile));
  const out = parseOrgReportOutput(stdout);
  if (out.kind === "rootsRequired") throw new RequiresProError(out.message);
  return path.join(outDir, "index.html");
}

/**
 * Runs `history save <name> <filePath>` — the "Save Snapshot" button's only
 * CLI call. Unlike analyzeFile/compareFiles above, this doesn't ask for
 * --export json:-: `history save`'s own stdout is a plain human-readable
 * confirmation line, not structured JSON, and the button only needs to know
 * whether the call succeeded plus whatever notices stderr carried (Free's
 * --with-usage upsell, a CloudWatch call warning, ...) — both already
 * available off the raw { stdout, stderr } run() returns, via
 * extractNotices in the caller. -force is opt-in, passed only on a deliberate
 * overwrite retry after panel.ts's isSnapshotCollisionError caught the
 * first attempt's rejection.
 */
export async function saveSnapshot(
  filePath: string,
  name: string,
  opts: { withUsage?: boolean; force?: boolean } = {}
): Promise<{ stdout: string; stderr: string }> {
  const args = [
    "history",
    "save",
    name,
    filePath,
    ...commonArgs(),
    ...(opts.withUsage ? ["-with-usage"] : []),
    ...(opts.force ? ["-force"] : []),
  ];
  return run(args, path.dirname(filePath));
}

/**
 * Writes scenario out as a --scenario file the CLI can read, in the tool's
 * own JSON shape (cmd/cloudcosttree/scenario.go's scenarioFile) — valid
 * JSON is valid YAML, and loadScenarioFile just yaml.Unmarshals the raw
 * bytes, so no YAML library is needed here. Caller is responsible for
 * deleting the returned path once done with it.
 */
async function writeScenarioFile(scenario: ScenarioEntry[]): Promise<string> {
  const tmpFile = path.join(os.tmpdir(), `cloudcosttree-scenario-${process.pid}-${Date.now()}.json`);
  await fsp.writeFile(tmpFile, JSON.stringify(buildScenarioPayload(scenario)));
  return tmpFile;
}

/** Runs an analysis applying scenario (several {target, flags} changes at once — see --scenario) and returns the combined report. */
export async function runScenario(filePath: string, scenario: ScenarioEntry[]): Promise<WhatIfResult> {
  const tmpFile = await writeScenarioFile(scenario);
  try {
    const args = ["analyze", filePath, "--scenario", tmpFile, "--export", "json:-", ...commonArgs()];
    const { stdout } = await run(args, path.dirname(filePath));
    return assertHasScore(JSON.parse(stdout) as WhatIfResult, args);
  } finally {
    await fsp.unlink(tmpFile).catch(() => {});
  }
}

/**
 * Re-invokes the CLI with --write-changes to materialize a what-if
 * simulation as a new file/directory at outDir (the original filePath is
 * never touched — see pkg/writeback). CloudCostTree Roots only: on Free the
 * CLI still exits 0 (the report itself is unaffected) but writes nothing
 * and prints an upgrade note to stderr instead — run()'s generic error
 * handling only inspects stderr on a non-zero exit, so this reads stderr
 * unconditionally and throws on that specific note, rather than letting a
 * silent "nothing happened" reach the user as an apparent success.
 */
export async function generateWriteback(filePath: string, flags: WhatIfFlag[], outDir: string, target?: string): Promise<string> {
  const args = ["analyze", filePath, "--write-changes", outDir, ...commonArgs(), ...whatIfArgs(flags, target)];
  return execWriteback(args, path.dirname(filePath), outDir);
}

/** generateWriteback's multi-resource counterpart (see runScenario). */
export async function generateWritebackScenario(filePath: string, scenario: ScenarioEntry[], outDir: string): Promise<string> {
  const tmpFile = await writeScenarioFile(scenario);
  try {
    const args = ["analyze", filePath, "--write-changes", outDir, "--scenario", tmpFile, ...commonArgs()];
    return await execWriteback(args, path.dirname(filePath), outDir);
  } finally {
    await fsp.unlink(tmpFile).catch(() => {});
  }
}

async function execWriteback(args: string[], cwd: string, outDir: string): Promise<string> {
  const bin = await binaryPath();
  return new Promise((resolve, reject) => {
    execFile(bin, args, { cwd, env: cliEnv(), maxBuffer: 32 * 1024 * 1024 }, (err, _stdout, stderr) => {
      const outcome = decideWritebackOutcome(!!err, err?.message ?? "", stderr ?? "");
      if (!outcome.ok) {
        const message = outcome.message || `cloudcosttree ${args.join(" ")}`;
        reject(outcome.requiresPro ? new RequiresProError(message) : new CliError(message));
        return;
      }
      resolve(outcome.message || tr("wrote simulated changes to {0}", outDir));
    });
  });
}

/**
 * Runs `list-instance-types` and returns the resolved catalog's real, fully-
 * discovered EC2 instance types and RDS instance classes — what the What-If
 * panel's searchable instance-type/instance-class pickers (panel.ts's
 * openInstanceTypePicker) show, instead of the small hardcoded subset the
 * webview used to ship inline. No file argument: the catalog is
 * global/settings-driven (cloudcosttree.pricesPath), not per-infrastructure-
 * file, so cwd is just os.tmpdir() — it's never used to resolve a relative
 * path here the way path.dirname(filePath) is for every other command.
 *
 * Deliberately doesn't reuse commonArgs(): that also appends -policies/
 * -include-governance, flags parseListInstanceTypesCLI doesn't recognize
 * (it only accepts -prices/-region) — passing them would make the CLI
 * reject the whole command and print its generic usage instead of JSON.
 */
export async function listInstanceTypes(): Promise<InstanceTypesResult> {
  const args = ["list-instance-types"];
  const prices = config().get<string>("pricesPath")?.trim();
  if (prices) args.push("-prices", prices);
  const { stdout } = await run(args, os.tmpdir());
  return JSON.parse(stdout) as InstanceTypesResult;
}

/**
 * Runs `iam <filePath> --output json -o outPath` — the least-privilege IAM
 * policy this deployment needs, no AWS account required. Deliberately
 * doesn't call commonArgs(): the iam command doesn't recognize
 * -prices/-policies/-include-governance, the same reason listInstanceTypes
 * above skips it. filePath may be a directory, a single .tf file, a
 * CloudFormation template, or a Pulumi stack export — pkg/iam's own format
 * sniffing (cmd/cloudcosttree/iam_cmd.go's scanIAMTarget) picks the right
 * scanner, same as this extension never needs to know which IaC format
 * it's looking at for pricing either.
 *
 * cloudcosttree.iamAccountId/iamRegion fill the account-id/region segment
 * of every scoped Resource ARN this produces — Roots-only on the CLI side
 * (gate.go), accepted-and-ignored on Free the same as withUsage/reconcile
 * above, so it's always safe to pass through unconditionally.
 */
export async function generateIAMPolicy(filePath: string, outPath: string): Promise<GenerateIAMPolicyResult> {
  const args = ["iam", filePath, "--output", "json", "-o", outPath];
  const accountId = config().get<string>("iamAccountId")?.trim();
  if (accountId) args.push("--account-id", accountId);
  const region = config().get<string>("iamRegion")?.trim();
  if (region) args.push("--region", region);
  await run(args, path.dirname(filePath));

  // The policy JSON stays a clean, attachable document; the CLI drops any
  // supporting detail in sibling files (same rule as cmd/cloudcosttree/
  // iam_cmd.go's writePrivescSidecar / writeScopeNotesSidecar):
  //   policy.json -> policy.privesc.txt      when the Action set enables a
  //                                          known privilege-escalation technique
  //   policy.json -> policy.scope-notes.txt  when some Resource couldn't be
  //                                          scoped to a full instance ARN
  //                                          (type-only, or left "*")
  // stderr isn't persisted, so surface both to the extension user — not just
  // the policy.
  const stem = outPath.replace(/\.[^./\\]*$/, "");
  const reviewPath = stem + ".privesc.txt";
  const scopeNotesPath = stem + ".scope-notes.txt";
  const [hasReview, hasScopeNotes] = await Promise.all([
    fsp
      .access(reviewPath)
      .then(() => true)
      .catch(() => false),
    fsp
      .access(scopeNotesPath)
      .then(() => true)
      .catch(() => false),
  ]);
  return {
    policyPath: outPath,
    reviewPath: hasReview ? reviewPath : undefined,
    scopeNotesPath: hasScopeNotes ? scopeNotesPath : undefined,
  };
}

export interface GenerateIAMPolicyResult {
  policyPath: string;
  /** Set only when the policy enables a documented privilege-escalation technique. */
  reviewPath?: string;
  /**
   * Set only when some Resource couldn't be scoped to a full per-instance ARN
   * (identifier assigned by AWS on create, a computed value, or an unconfirmed
   * ARN format). The file explains each case and that generating from a
   * deployed terraform.tfstate / Pulumi export resolves the knowable ones.
   */
  scopeNotesPath?: string;
}

/** Re-invokes the CLI to write a report in md/html to outPath — reuses pkg/export, no duplicate rendering in TS. */
export async function exportReport(
  filePath: string,
  format: "md" | "html",
  outPath: string,
  flags: WhatIfFlag[] = [],
  target?: string,
  baselinePath?: string
): Promise<void> {
  const args = baselinePath
    ? ["diff", baselinePath, filePath, "--export", `${format}:${outPath}`, ...commonArgs()]
    : ["analyze", filePath, "--export", `${format}:${outPath}`, ...commonArgs(), ...whatIfArgs(flags, target)];
  await run(args, path.dirname(filePath));
}

/** exportReport's multi-resource counterpart (see runScenario/generateWritebackScenario) — the report the panel exports when a scenario (including one built by "⚡ Optimize") is what's currently showing, not the plain single-target what-if path above. */
export async function exportReportScenario(filePath: string, format: "md" | "html", outPath: string, scenario: ScenarioEntry[]): Promise<void> {
  const tmpFile = await writeScenarioFile(scenario);
  try {
    const args = ["analyze", filePath, "--scenario", tmpFile, "--export", `${format}:${outPath}`, ...commonArgs()];
    await run(args, path.dirname(filePath));
  } finally {
    await fsp.unlink(tmpFile).catch(() => {});
  }
}

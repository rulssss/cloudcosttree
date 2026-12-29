// Pulled out of cliRunner.ts/panel.ts so they're unit-testable directly —
// both import "vscode", which only resolves inside the extension host, not
// a plain vitest run.
import * as path from "path";
import { errorLabel, noticeLabel, snapshotExists, unreadableConfig, usageHeading } from "./cliMessages";
import { tr } from "./l10n";
import { OrgReport, OrgReportRootsRequired, ScenarioEntry, WhatIfFlag } from "./types";

export function looksLikeJSON(stdout: string): boolean {
  const trimmed = stdout.trim();
  if (!trimmed.startsWith("{") && !trimmed.startsWith("[")) return false;
  try {
    JSON.parse(trimmed);
    return true;
  } catch {
    return false;
  }
}

/**
 * Decides generateWriteback's outcome from the CLI's exit state — pulled
 * out as a pure function so the tricky part (a blocking policy violation
 * exits non-zero *after* --write-changes already did its own job, so a
 * summary line's presence — not the exit code — is what actually decides
 * success) is unit-testable without mocking child_process.execFile.
 *
 * requiresPro is its own outcome, distinct from a genuine failure. Current
 * CLIs write the files on every plan, so they never print it; CLIs up to
 * v0.2.31 printed "--write-changes requires CloudCostTree Pro" on Free and
 * exited 0 — nothing broke, the report above is still fine, this specific
 * action just wasn't available on that plan. Matched on that exact note
 * (with either plan name) rather than the broader "requires CloudCostTree"
 * substring other, unrelated notes (cost guardrails/tag policies) also
 * contain, so an unrelated nudge in the same stderr never gets mistaken for
 * this one.
 *
 * The CLI's printNotice (cmd/cloudcosttree/cli.go) word-wraps a long
 * notice across multiple lines with a hanging indent, and colors its
 * "note:"/"warning:" label with an ANSI escape sequence — so the message
 * can't just be "the one line containing the marker string": ANSI codes
 * are stripped first, and every continuation line (recognized by its
 * leading whitespace, the hanging indent) is folded back into one
 * sentence, or a long note would get truncated at its first line break.
 */
export function decideWritebackOutcome(
  hadError: boolean,
  errMessage: string,
  stderr: string,
): { ok: boolean; requiresPro?: boolean; message: string } {
  // eslint-disable-next-line no-control-regex
  const output = stderr.replace(/\x1b\[[0-9;]*m/g, "").trim();
  const lines = output.split("\n");
  // "--write-changes: 2 change(s) written, ..." is the summary; the same words
  // after a warning label say that nothing could be written.
  const summaryLine = lines.find((line) => line.startsWith("--write-changes:"));

  const proNoteIndex = lines.findIndex((line) => /--write-changes requires CloudCostTree (Pro|Roots)\b/.test(line));
  if (proNoteIndex !== -1) {
    const noteLines = [lines[proNoteIndex]];
    for (let i = proNoteIndex + 1; i < lines.length && /^\s/.test(lines[i]); i++) {
      noteLines.push(lines[i]);
    }
    const message = noteLines
      .map((line) => line.trim())
      .join(" ")
      .replace(noticeLabel, "")
      .trim();
    return { ok: false, requiresPro: true, message };
  }
  if (summaryLine) {
    return { ok: true, message: summaryLine.trim() };
  }
  const failure = extractNotices(output)
    .map((notice) => notice.replace(noticeLabel, ""))
    .find((notice) => notice.startsWith("--write-changes:"));
  if (failure) {
    return { ok: false, message: failure };
  }
  if (hadError) {
    return { ok: false, message: output || errMessage };
  }
  return { ok: true, message: "" };
}

/**
 * Turns a CliError's message (cliRunner.ts: "cloudcosttree <args>\n<stderr>")
 * into what the error banner should actually show: ANSI color codes
 * stripped, and everything before the CLI's own "Error:" line dropped (the
 * echoed command line with its absolute paths and flags, "Please wait...",
 * "✓ Prices refreshed ..."), with the "Error: " label itself removed since
 * the banner is already an error. Line breaks are kept so a structured
 * multi-line error (e.g. the list of data blocks that need AWS credentials)
 * stays readable. A message with no "Error:" line is returned ANSI-stripped
 * but otherwise unchanged, so nothing is ever hidden.
 */
export function cliErrorForDisplay(message: string): string {
  // eslint-disable-next-line no-control-regex
  const clean = message.replace(/\x1b\[[0-9;]*m/g, "");
  const lines = clean.split("\n");
  const start = lines.findIndex((line) => errorLabel.test(line));
  if (start === -1) return clean.trim();
  lines[start] = lines[start].replace(errorLabel, "").replace(unreadableConfig, "");
  return lines.slice(start).join("\n").trim();
}

/**
 * Pulls every "note:"/"warning:" line the CLI printed to stderr on an
 * otherwise-successful (exit 0) run — e.g. --with-usage's Free upsell nudge,
 * or pkg/usage/client.go's "no AWS credentials found"/region/permission
 * warnings — out into plain sentences the panel can show without the caller
 * needing to know cliRunner.run() even captured stderr on success. Existing
 * callers of run() (analyzeFile, runWhatIf, ...) discard stderr entirely
 * when the CLI exits 0, so today these notices are printed to a terminal
 * the extension's child process doesn't even have one of and are lost.
 *
 * Same ANSI-strip + hanging-indent-fold approach as decideWritebackOutcome
 * above (see its doc comment for why: printNotice word-wraps a long notice
 * across multiple lines with a hanging indent, and colors the "note:"/
 * "warning:" label with an ANSI escape sequence), generalized to fold every
 * such block found in stderr, not just one specific marker.
 */
export function extractNotices(stderr: string): string[] {
  // eslint-disable-next-line no-control-regex
  const output = stderr.replace(/\x1b\[[0-9;]*m/g, "").trim();
  if (!output) return [];
  const lines = output.split("\n");
  const notices: string[] = [];

  for (let i = 0; i < lines.length; i++) {
    if (!noticeLabel.test(lines[i].trim())) continue;
    const noticeLines = [lines[i]];
    let j = i + 1;
    for (; j < lines.length && /^\s/.test(lines[j]); j++) {
      noticeLines.push(lines[j]);
    }
    notices.push(
      noticeLines
        .map((line) => line.trim())
        .join(" ")
        .trim(),
    );
    i = j - 1;
  }
  return notices;
}

/**
 * "<name>_cct" — the base output directory name --write-changes' "Generate
 * File" button creates as a sibling of inputPath (a file, or for
 * Terragrunt/plain Terraform, a directory). No timestamp/number by
 * default: only pickAvailableDirName below adds one, and only when
 * "<name>_cct" is already taken by a previous run.
 */
export function cctBaseName(inputPath: string): string {
  return `${path.basename(inputPath, path.extname(inputPath))}_cct`;
}

/**
 * "<name>-<YYYY-MM-DD>-cct" — the default name panel.ts's "Save Snapshot"
 * button pre-fills into the name input box (the user can edit or accept
 * it before the save runs). Unlike cctBaseName above, this can legitimately
 * collide (running it twice the same day for the same file, or the user
 * accepting the same default a second time), which panel.ts's collision
 * handling — not this function — is responsible for resolving, either via
 * -force (overwrite) or nextAvailableSnapshotName below (save as copy).
 * history.Save itself further sanitizes whatever it's given (collapsing
 * unsafe characters), so this doesn't need to be defensive about
 * inputPath's own characters.
 */
export function historySnapshotName(inputPath: string): string {
  const base = path.basename(inputPath, path.extname(inputPath));
  const date = new Date().toISOString().slice(0, 10);
  return `${base}-${date}-cct`;
}

/**
 * Recognizes pkg/history/store.go's Save() rejecting a name collision
 * ("a snapshot named %q already exists; use -force to overwrite") inside a
 * CliError's message, so panel.ts can offer an overwrite retry instead of
 * showing it as a plain failure. Whitespace is collapsed first because the
 * CLI's printError (cmd/cloudcosttree/cli.go) can word-wrap a long error
 * across multiple lines with a hanging indent, same reasoning as
 * decideWritebackOutcome/extractNotices above — a literal multi-line
 * substring match would miss a wrapped instance of this exact phrase.
 */
export function isSnapshotCollisionError(message: string): boolean {
  return snapshotExists.test(message.replace(/\s+/g, " "));
}

/**
 * Returns baseName unchanged if exists(baseName) is false, otherwise the
 * first "<baseName>_2", "<baseName>_3", ... that doesn't exist yet — so
 * running "Generate File" once produces a clean "<name>_cct" with no
 * suffix at all, and only a repeat run (the previous output still sitting
 * there) gets a number, instead of every single run growing a timestamp
 * nobody asked to see. exists is injected so this is testable without
 * touching the real filesystem.
 */
export function pickAvailableDirName(baseName: string, exists: (candidate: string) => boolean): string {
  if (!exists(baseName)) {
    return baseName;
  }
  for (let i = 2; i < 1000; i++) {
    const candidate = `${baseName}_${i}`;
    if (!exists(candidate)) {
      return candidate;
    }
  }
  // Never actually reachable in practice (999 prior runs sitting there
  // unremoved) — still guaranteed not to collide if it ever is.
  return `${baseName}_${Date.now()}`;
}

/**
 * "<base> (1)", "<base> (2)", ... — the first suffix for which
 * exists(candidate) is false. Backs panel.ts's "Save as copy" button on a
 * Save Snapshot name collision: base itself is already known taken (that's
 * why the collision fired), so unlike pickAvailableDirName this always
 * adds a suffix, starting at "(1)" rather than "_2" — the OS Save-As
 * convention users already expect, not Generate File's own "_cct_2" style.
 * exists is injected the same way, so this is testable without a real CLI
 * call.
 */
export function nextAvailableSnapshotName(base: string, exists: (candidate: string) => boolean): string {
  for (let i = 1; i < 1000; i++) {
    const candidate = `${base} (${i})`;
    if (!exists(candidate)) {
      return candidate;
    }
  }
  return `${base} (${Date.now()})`;
}

/**
 * Re-adding a target already staged (previewed again with a different
 * value, then "Add to Scenario" clicked a second time) replaces its entry
 * in place rather than appending a duplicate — one entry per resource,
 * matching what a hand-written --scenario file would look like, and
 * avoiding a confusing "web" listed twice in the scenario bar. Returns a
 * new array (panel.ts's this.scenario is reassigned to the result) rather
 * than mutating scenario in place, so this stays a plain, testable pure
 * function.
 */
export function upsertScenarioEntry(scenario: ScenarioEntry[], target: string, flags: WhatIfFlag[]): ScenarioEntry[] {
  const existing = scenario.findIndex((entry) => entry.target === target);
  if (existing < 0) {
    return [...scenario, { target, flags }];
  }
  const next = scenario.slice();
  next[existing] = { target, flags };
  return next;
}

/**
 * Merges one "⚡ Optimize" round's entries into an already-staged scenario —
 * by target AND by flag key, not a wholesale per-target replace like
 * upsertScenarioEntry above (that one is for the single-resource what-if
 * form, where re-staging the same target really does mean "replace its one
 * flag set"). Optimize is different: a later round's entry for a target
 * already staged is often a DIFFERENT attribute fix (e.g. Multi-AZ gets
 * turned off in round 1, then that same resource's Graviton candidacy
 * shows up in round 2 once it's current-gen) — replacing the whole entry
 * would silently drop round 1's flag, and the dropped fix's recommendation
 * would just come back on a later round, making Optimize look like it
 * never converges. Carries over any earlier-round flag key the new entry
 * doesn't touch; keys present in both take the new round's value. A
 * `remove` entry (confirmed-orphan deletion) always wins outright on
 * either side — merging flags into/with a deletion makes no sense.
 */
export function mergeOptimizeRound(scenario: ScenarioEntry[], entries: ScenarioEntry[]): ScenarioEntry[] {
  const next = scenario.slice();
  for (const entry of entries) {
    const existing = next.findIndex((e) => e.target === entry.target);
    if (existing < 0) {
      next.push(entry);
      continue;
    }
    // Remove always wins outright, regardless of which side (the already-
    // staged entry or this round's entry) carries it and regardless of
    // processing order — a plain `next[existing] = entry` here would let
    // whichever side is a flags-only entry silently overwrite a `remove`
    // marker whenever it's the one processed second.
    if (entry.remove || next[existing].remove) {
      next[existing] = { target: entry.target, flags: [], remove: true };
      continue;
    }
    const carriedOver = next[existing].flags.filter((f) => !entry.flags.some((nf) => nf.key === f.key));
    next[existing] = { ...entry, flags: [...carriedOver, ...entry.flags] };
  }
  return next;
}

/**
 * Builds a --scenario file's contents (cmd/cloudcosttree/scenario.go's
 * scenarioFile shape) from the webview's staged ScenarioEntry list — pulled
 * out as a pure function (cliRunner.ts's writeScenarioFile just
 * JSON.stringifies this and writes it to a temp file) so the
 * WhatIfFlag[] -> {key: value} reshaping is directly testable.
 *
 * A remove:true entry (built only by the "Optimize" flow, from a confirmed-
 * orphan fix) omits flags entirely rather than emitting an empty object —
 * scenario.go's loadScenarioFile rejects an entry carrying both, the same
 * mutual exclusion a hand-written scenario.yaml's remove:/flags: keys have.
 */
export function buildScenarioPayload(
  scenario: ScenarioEntry[],
): { version: string; changes: ({ target: string; flags: Record<string, string> } | { target: string; remove: true })[] } {
  return {
    version: "1.0",
    changes: scenario.map((entry) =>
      entry.remove
        ? { target: entry.target, remove: true as const }
        : { target: entry.target, flags: Object.fromEntries(entry.flags.map((f) => [f.key, f.value])) },
    ),
  };
}

/**
 * The org report's file name for "Save HTML report…", the same name the
 * HTML page's own Download link uses (pro/orgreport DownloadName):
 * "<org-name>-org-report-<YYYY-MM-DD>.html".
 */
export function orgReportDownloadName(name: string, generatedAt: string | undefined): string {
  const slug = name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "") || "cloudcosttree";
  const date = generatedAt && !generatedAt.startsWith("0001-") ? generatedAt.slice(0, 10) : "";
  return `${slug}-org-report${date ? `-${date}` : ""}.html`;
}

export type OrgSaveFormat = "html" | "json" | "csv" | "md";

/**
 * The format "Save report…" writes, from the file name the user chose in
 * the Save dialog (its extension); undefined for anything else.
 */
export function orgSaveFormat(filePath: string): OrgSaveFormat | undefined {
  const ext = filePath.toLowerCase().split(".").pop();
  switch (ext) {
    case "html":
    case "htm":
      return "html";
    case "json":
      return "json";
    case "csv":
      return "csv";
    case "md":
    case "markdown":
      return "md";
    default:
      return undefined;
  }
}

/**
 * Reads `org report --export json:-` output: either the report, or, on the
 * Free plan (exit status 3), the CLI's {"error":"roots_required"} document
 * with its own explanation.
 */
export function parseOrgReportOutput(stdout: string): { kind: "report"; report: OrgReport } | { kind: "rootsRequired"; message: string } {
  const parsed = JSON.parse(stdout) as OrgReport | OrgReportRootsRequired;
  if ("error" in parsed && parsed.error === "roots_required") {
    return { kind: "rootsRequired", message: parsed.translations?.[parsed.message] ?? parsed.message };
  }
  return { kind: "report", report: parsed as OrgReport };
}

/** The newest org report schema this extension knows how to show. */
export const ORG_REPORT_SCHEMA_MAX = 2;

/**
 * Reads a saved org-report.json (what `org report` writes next to
 * index.html, e.g. the weekly workflow's artifact). Throws a message for the
 * user when the text is not an org report, or is from a newer CloudCostTree.
 */
export function parseOrgReportFile(text: string): OrgReport {
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw new Error(tr("This file is not JSON. Choose the org-report.json that `cloudcosttree org report` wrote next to index.html."));
  }
  const r = parsed as Partial<OrgReport> | null;
  if (!r || typeof r !== "object" || typeof r.schema_version !== "number" || !r.totals || !Array.isArray(r.stacks) || !Array.isArray(r.by_team)) {
    throw new Error(tr("This file is not an organization report. Choose the org-report.json that `cloudcosttree org report` wrote next to index.html."));
  }
  if (r.schema_version > ORG_REPORT_SCHEMA_MAX) {
    throw new Error(tr("This report was written by a newer CloudCostTree (schema {0}); update the extension to open it.", r.schema_version));
  }
  return r as OrgReport;
}

// outdatedBinaryMessage explains the one failure that otherwise reads as a
// bare "Command failed": a CloudCostTree older than the command this
// extension runs (e.g. `org report`) doesn't know it, takes it for a file
// name and prints its general usage text on stdout, with nothing on stderr.
export function outdatedBinaryMessage(bin: string, args: string[], stdout: string): string | undefined {
  const plain = stdout.replace(new RegExp(String.fromCharCode(27) + "\\[[0-9;]*m", "g"), "");
  if (!usageHeading.test(plain) || args.length < 2 || args[0].includes("/") || args[0].startsWith("-")) return undefined;
  return tr(
    'This CloudCostTree binary doesn\'t have the "{0}" command: it is older than this extension. Update CloudCostTree, or point the cloudcosttree.binaryPath setting at a newer build (now: {1}).',
    `${args[0]} ${args[1]}`,
    bin,
  );
}

/** `org report`'s exit status when the command needs CloudCostTree Roots. */
export const ORG_EXIT_ROOTS_REQUIRED = 3;

/**
 * The CLI's Roots notice from its stderr ("Roots: The organization report
 * ... is part of CloudCostTree Roots ..."), as one line without colors or
 * the label, for the "Get Roots" prompt. "" when stderr has no such notice.
 */
export function rootsNoticeText(stderr: string): string {
  const plain = stderr.replace(new RegExp(String.fromCharCode(27) + "\\[[0-9;]*m", "g"), "");
  const at = plain.search(/Roots:\s/);
  if (at < 0) return "";
  return plain
    .slice(at)
    .replace(/^Roots:\s*/, "")
    .replace(/\s+/g, " ")
    .trim();
}

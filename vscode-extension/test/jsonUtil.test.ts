// looksLikeJSON is what lets run() (cliRunner.ts) tell a blocking policy
// violation's exit code (report already fully written to stdout) apart
// from a genuine crash/parse error (no valid JSON on stdout at all) — see
// its call site's comment. Covered in isolation since exercising run()
// itself would mean mocking child_process.execFile, which no existing test
// in this project does yet.
import { describe, expect, it } from "vitest";
import {
  buildScenarioPayload,
  cctBaseName,
  cliErrorForDisplay,
  decideWritebackOutcome,
  extractNotices,
  historySnapshotName,
  isSnapshotCollisionError,
  looksLikeJSON,
  mergeOptimizeRound,
  nextAvailableSnapshotName,
  pickAvailableDirName,
  upsertScenarioEntry,
} from "../src/jsonUtil";

describe("looksLikeJSON", () => {
  it("accepts a real JSON object", () => {
    expect(looksLikeJSON('{"monthly_usd": 30.37}')).toBe(true);
  });

  it("accepts a real JSON array", () => {
    expect(looksLikeJSON("[1, 2, 3]")).toBe(true);
  });

  it("tolerates leading/trailing whitespace", () => {
    expect(looksLikeJSON('\n  {"a": 1}  \n')).toBe(true);
  });

  it("rejects plain text output (e.g. a confirmation line, not a report)", () => {
    expect(looksLikeJSON("✓ Exported (json) to report.json\n")).toBe(false);
  });

  it("rejects empty stdout", () => {
    expect(looksLikeJSON("")).toBe(false);
  });

  it("rejects malformed JSON-looking text", () => {
    expect(looksLikeJSON("{not valid json")).toBe(false);
  });
});

describe("decideWritebackOutcome", () => {
  it("succeeds on a clean run (no error, a summary line present)", () => {
    const outcome = decideWritebackOutcome(false, "", "--write-changes: 1 change(s) written, 0 skipped -> /tmp/out\n");
    expect(outcome).toEqual({ ok: true, message: "--write-changes: 1 change(s) written, 0 skipped -> /tmp/out" });
  });

  it("still succeeds when a blocking policy violation makes the process exit non-zero", () => {
    // Exactly the real bug: --write-changes did its job, but a separate
    // blocking policy check makes analyze exit 1 afterward — the summary
    // line's presence must win over the error, not the other way around.
    const stderr = "Policies: /Users/x/.cloudcosttree/policies.yaml (4 policies)\n--write-changes: 1 change(s) written, 0 skipped -> /tmp/out\n";
    const outcome = decideWritebackOutcome(true, "Command failed", stderr);
    expect(outcome.ok).toBe(true);
    expect(outcome.message).toBe("--write-changes: 1 change(s) written, 0 skipped -> /tmp/out");
  });

  it("recognises the legacy upgrade note from CLIs up to v0.2.31 (\"Pro\") even if it's the only stderr content", () => {
    const outcome = decideWritebackOutcome(false, "", "note: --write-changes requires CloudCostTree Pro — no files were written.");
    expect(outcome.ok).toBe(false);
    expect(outcome.requiresPro).toBe(true);
    expect(outcome.message).toContain("requires CloudCostTree Pro");
  });

  it("picks out just the write-changes upgrade note, ignoring unrelated Roots notes in the same stderr", () => {
    // The real-world case that broke: Free-tier stderr carries several
    // unrelated "requires CloudCostTree Roots" notes (FinOps list cap, cost
    // guardrails) alongside the one that actually matters here. A plain
    // "requires CloudCostTree Roots" substring match would have flagged this
    // as a failure even without the --write-changes note being the cause.
    const stderr = [
      "warning: Free plan shows the top 3 FinOps recommendations (7 more hidden) — upgrade for the full list: cloudcosttree license buy",
      "note: Cost guardrails and tag/FinOps policies (4 policies found) require CloudCostTree Roots — this run stays informational. Upgrade: cloudcosttree license buy",
      "note: --write-changes requires CloudCostTree Roots — no files were written, the report above is unaffected. Upgrade: cloudcosttree license buy",
    ].join("\n");
    const outcome = decideWritebackOutcome(false, "", stderr);
    expect(outcome.ok).toBe(false);
    expect(outcome.requiresPro).toBe(true);
    expect(outcome.message).toBe("--write-changes requires CloudCostTree Roots — no files were written, the report above is unaffected. Upgrade: cloudcosttree license buy");
  });

  it("reassembles the real CLI's word-wrapped, ANSI-colored note into one clean sentence", () => {
    // Exactly what cmd/cloudcosttree/cli.go's printNotice actually emits for
    // a long note: an ANSI-colored "note:" label on the first line, then
    // continuation lines carrying only a hanging-indent (no repeated
    // label), wrapped at CloudCostTree's own report width. A naive
    // single-line match previously truncated this at "no files".
    const stderr =
      "\x1b[33mnote:\x1b[0m --write-changes requires CloudCostTree Roots — no files\n" +
      "      were written, the report above is unaffected. Upgrade:\n" +
      "      cloudcosttree license buy\n";
    const outcome = decideWritebackOutcome(false, "", stderr);
    expect(outcome.ok).toBe(false);
    expect(outcome.requiresPro).toBe(true);
    expect(outcome.message).toBe(
      "--write-changes requires CloudCostTree Roots — no files were written, the report above is unaffected. Upgrade: cloudcosttree license buy",
    );
  });

  it("does not treat an unrelated 'requires CloudCostTree Roots' note (no --write-changes one) as this outcome", () => {
    const outcome = decideWritebackOutcome(
      false,
      "",
      "note: Cost guardrails and tag/FinOps policies (4 policies found) require CloudCostTree Roots — this run stays informational.",
    );
    expect(outcome.requiresPro).toBeUndefined();
  });

  it("fails on a genuine error with no summary line at all", () => {
    const outcome = decideWritebackOutcome(true, "Command failed", "Error: could not read the configuration: no such file\n");
    expect(outcome.ok).toBe(false);
    expect(outcome.message).toContain("no such file");
  });

  it("falls back to the raw error message when stderr is empty", () => {
    const outcome = decideWritebackOutcome(true, "spawn ENOENT", "");
    expect(outcome.ok).toBe(false);
    expect(outcome.message).toBe("spawn ENOENT");
  });
});

describe("extractNotices", () => {
  it("returns nothing for stderr with no note/warning lines", () => {
    expect(extractNotices("")).toEqual([]);
    expect(extractNotices("Policies: /Users/x/.cloudcosttree/policies.yaml (4 policies)\n")).toEqual([]);
  });

  it("extracts a single one-line note, exactly as --with-usage's Free upgrade nudge reads", () => {
    const stderr = "note: --with-usage requires CloudCostTree Roots — this run continues without real CloudWatch/Spot data. Upgrade: cloudcosttree license buy\n";
    expect(extractNotices(stderr)).toEqual([
      "note: --with-usage requires CloudCostTree Roots — this run continues without real CloudWatch/Spot data. Upgrade: cloudcosttree license buy",
    ]);
  });

  it("extracts a single one-line warning, exactly as pkg/usage/client.go's missing-credentials message reads", () => {
    const stderr = 'warning: --with-usage: no AWS credentials found: set AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY, a profile (AWS_PROFILE), or an IAM role\n';
    expect(extractNotices(stderr)).toEqual([stderr.trim()]);
  });

  it("strips ANSI color codes and folds hanging-indent continuation lines into one sentence", () => {
    // Same word-wrap shape as decideWritebackOutcome's real-CLI test above
    // (cli.go's printNotice): an ANSI-colored label on the first line, then
    // continuation lines carrying only the hanging indent.
    const stderr =
      "\x1b[33mwarning:\x1b[0m --with-usage needs a resolvable AWS region for this\n" +
      "         infrastructure; none found, skipping.\n";
    expect(extractNotices(stderr)).toEqual(["warning: --with-usage needs a resolvable AWS region for this infrastructure; none found, skipping."]);
  });

  it("extracts every notice block in stderr, not just the first", () => {
    const stderr = [
      "note: --with-usage requires CloudCostTree Roots — this run continues without real CloudWatch/Spot data. Upgrade: cloudcosttree license buy",
      "warning: --with-usage EC2 fleet check failed for us-east-1, continuing without it: access denied",
    ].join("\n");
    expect(extractNotices(stderr)).toEqual([
      "note: --with-usage requires CloudCostTree Roots — this run continues without real CloudWatch/Spot data. Upgrade: cloudcosttree license buy",
      "warning: --with-usage EC2 fleet check failed for us-east-1, continuing without it: access denied",
    ]);
  });

  it("ignores unrelated stderr lines that aren't a note/warning", () => {
    const stderr = "Policies: /Users/x/.cloudcosttree/policies.yaml (4 policies)\nwarning: --with-usage: no AWS credentials found\n";
    expect(extractNotices(stderr)).toEqual(["warning: --with-usage: no AWS credentials found"]);
  });
});

describe("cctBaseName", () => {
  it("strips a file extension and appends _cct", () => {
    expect(cctBaseName("/tmp/main.tf")).toBe("main_cct");
  });

  it("works the same way for a directory input (Terragrunt/plain Terraform)", () => {
    expect(cctBaseName("/tmp/08-terragrunt-inputs")).toBe("08-terragrunt-inputs_cct");
  });
});

describe("historySnapshotName", () => {
  // The date segment is always "today," computed the same way the function
  // under test does — hardcoding a fixed date here would make this test
  // fail every day it's actually run, not just the day it was written.
  const today = new Date().toISOString().slice(0, 10);

  it("builds <base>-<today>-cct for a plain filename", () => {
    expect(historySnapshotName("/tmp/webapp.yaml")).toBe(`webapp-${today}-cct`);
  });

  it("uses only the basename for a nested path", () => {
    expect(historySnapshotName("/home/user/infra/prod/main.tf")).toBe(`main-${today}-cct`);
  });

  it("strips only the last extension (e.g. webapp.tf.json -> webapp.tf)", () => {
    expect(historySnapshotName("/tmp/webapp.tf.json")).toBe(`webapp.tf-${today}-cct`);
  });
});

describe("isSnapshotCollisionError", () => {
  it("matches the plain, single-line collision error", () => {
    expect(isSnapshotCollisionError('a snapshot named "prod-2026-08-25-cct" already exists; use -force to overwrite')).toBe(true);
  });

  it("matches a version word-wrapped across lines with a hanging indent", () => {
    // Mirrors printError's real wrapping shape (cmd/cloudcosttree/cli.go):
    // a continuation line indented with leading whitespace.
    const wrapped = 'Error: a snapshot named "prod-2026-08-25-cct" already exists;\n       use -force to overwrite';
    expect(isSnapshotCollisionError(wrapped)).toBe(true);
  });

  it("does not match an unrelated CLI error", () => {
    expect(isSnapshotCollisionError("could not load the price catalog: no such file or directory")).toBe(false);
  });

  it("does not match a different, non-force-recoverable collision (name aliasing)", () => {
    // pkg/history/store.go's OTHER collision message — a distinct failure
    // mode -force can't resolve, must not be mistaken for the recoverable one.
    expect(
      isSnapshotCollisionError(
        'snapshot name "prod report" sanitizes to the same file as the existing snapshot "prod-report" — rename one so they don\'t alias each other'
      )
    ).toBe(false);
  });
});

describe("pickAvailableDirName", () => {
  it("returns the base name unchanged when nothing is there yet", () => {
    expect(pickAvailableDirName("main_cct", () => false)).toBe("main_cct");
  });

  it("appends _2 when the base name is already taken", () => {
    const taken = new Set(["main_cct"]);
    expect(pickAvailableDirName("main_cct", (c) => taken.has(c))).toBe("main_cct_2");
  });

  it("keeps incrementing past _2 when those are taken too", () => {
    const taken = new Set(["main_cct", "main_cct_2", "main_cct_3"]);
    expect(pickAvailableDirName("main_cct", (c) => taken.has(c))).toBe("main_cct_4");
  });
});

describe("nextAvailableSnapshotName", () => {
  it("appends (1) on the first collision, even though the base itself is what collided", () => {
    const taken = new Set(["webapp-2026-08-25-cct"]);
    expect(nextAvailableSnapshotName("webapp-2026-08-25-cct", (c) => taken.has(c))).toBe("webapp-2026-08-25-cct (1)");
  });

  it("keeps incrementing past (1) when those are taken too", () => {
    const taken = new Set(["webapp-2026-08-25-cct", "webapp-2026-08-25-cct (1)", "webapp-2026-08-25-cct (2)"]);
    expect(nextAvailableSnapshotName("webapp-2026-08-25-cct", (c) => taken.has(c))).toBe("webapp-2026-08-25-cct (3)");
  });
});

describe("buildScenarioPayload", () => {
  it("reshapes WhatIfFlag[] into a flags object, matching scenario.go's scenarioFile", () => {
    const payload = buildScenarioPayload([
      { target: "aws_instance.web", flags: [{ key: "instance-type", value: "m5.large" }] },
      {
        target: "aws_ebs_volume.data",
        flags: [
          { key: "volume-type", value: "gp3" },
          { key: "volume-size", value: "200" },
        ],
      },
    ]);
    expect(payload).toEqual({
      version: "1.0",
      changes: [
        { target: "aws_instance.web", flags: { "instance-type": "m5.large" } },
        { target: "aws_ebs_volume.data", flags: { "volume-type": "gp3", "volume-size": "200" } },
      ],
    });
  });

  it("produces valid JSON that a YAML parser would also accept unchanged", () => {
    // The whole point: loadScenarioFile (Go) just yaml.Unmarshals raw
    // bytes, and this relies on JSON being valid YAML — round-tripping
    // through JSON.stringify/JSON.parse here at least confirms the shape
    // survives that serialization step intact.
    const payload = buildScenarioPayload([{ target: "web", flags: [{ key: "os", value: "linux" }] }]);
    expect(JSON.parse(JSON.stringify(payload))).toEqual(payload);
  });

  it("handles an empty scenario", () => {
    expect(buildScenarioPayload([])).toEqual({ version: "1.0", changes: [] });
  });

  it("emits remove:true instead of flags for a remove entry (Optimize's orphan-deletion fixes)", () => {
    const payload = buildScenarioPayload([
      { target: "aws_ebs_volume.orphan", flags: [], remove: true },
      { target: "aws_instance.web", flags: [{ key: "instance-type", value: "t3.large" }] },
    ]);
    expect(payload).toEqual({
      version: "1.0",
      changes: [
        { target: "aws_ebs_volume.orphan", remove: true },
        { target: "aws_instance.web", flags: { "instance-type": "t3.large" } },
      ],
    });
    // No stray "flags" key alongside remove:true — scenario.go's
    // loadScenarioFile rejects an entry carrying both.
    expect(payload.changes[0]).not.toHaveProperty("flags");
  });
});

describe("upsertScenarioEntry", () => {
  it("appends a new target that isn't staged yet", () => {
    const scenario = [{ target: "web", flags: [{ key: "instance-type", value: "m5.large" }] }];
    const result = upsertScenarioEntry(scenario, "data", [{ key: "volume-type", value: "gp3" }]);
    expect(result).toEqual([
      { target: "web", flags: [{ key: "instance-type", value: "m5.large" }] },
      { target: "data", flags: [{ key: "volume-type", value: "gp3" }] },
    ]);
  });

  it("replaces the existing entry in place when the target is already staged, instead of duplicating it", () => {
    const scenario = [
      { target: "web", flags: [{ key: "instance-type", value: "m5.large" }] },
      { target: "data", flags: [{ key: "volume-type", value: "gp3" }] },
    ];
    const result = upsertScenarioEntry(scenario, "web", [{ key: "instance-type", value: "t3.small" }]);
    expect(result).toHaveLength(2);
    expect(result[0]).toEqual({ target: "web", flags: [{ key: "instance-type", value: "t3.small" }] });
    expect(result[1]).toEqual({ target: "data", flags: [{ key: "volume-type", value: "gp3" }] });
  });

  it("does not mutate the original array (panel.ts reassigns this.scenario to the result)", () => {
    const scenario = [{ target: "web", flags: [{ key: "instance-type", value: "m5.large" }] }];
    const result = upsertScenarioEntry(scenario, "web", [{ key: "instance-type", value: "t3.small" }]);
    expect(scenario[0].flags[0].value).toBe("m5.large");
    expect(result).not.toBe(scenario);
  });
});

describe("mergeOptimizeRound", () => {
  it("appends a new target that isn't staged yet", () => {
    const scenario = [{ target: "web", flags: [{ key: "instance-type", value: "t3.large" }] }];
    const result = mergeOptimizeRound(scenario, [{ target: "orders-db", flags: [{ key: "no-multi-az", value: "true" }] }]);
    expect(result).toEqual([
      { target: "web", flags: [{ key: "instance-type", value: "t3.large" }] },
      { target: "orders-db", flags: [{ key: "no-multi-az", value: "true" }] },
    ]);
  });

  it("carries over an earlier round's flag on the same target instead of dropping it (the reported Optimize-never-converges bug)", () => {
    // Exactly the demo's orders-db path: round 1 flags Multi-AZ off, round
    // 2 flags a Graviton instance class once it's re-analyzed as
    // current-gen. A round-1 fix must still be in the merged scenario
    // after round 2 runs, or its recommendation comes right back — which
    // is what made repeated "⚡ Optimize" clicks look like they never
    // finished.
    const afterRound1 = [{ target: "orders-db", flags: [{ key: "no-multi-az", value: "true" }] }];
    const afterRound2 = mergeOptimizeRound(afterRound1, [{ target: "orders-db", flags: [{ key: "instance-class", value: "db.t4g.micro" }] }]);
    expect(afterRound2).toEqual([
      {
        target: "orders-db",
        flags: [
          { key: "no-multi-az", value: "true" },
          { key: "instance-class", value: "db.t4g.micro" },
        ],
      },
    ]);
  });

  it("lets a new round's value win when it repeats an earlier round's flag key", () => {
    // Same shape as a t2->t3 fix later superseded by a t3->t4g Graviton
    // fix: both set "instance-type" on the same target, the later round
    // should replace the value in place, not append a duplicate key.
    const afterRound1 = [{ target: "web-server", flags: [{ key: "instance-type", value: "t3.large" }] }];
    const afterRound2 = mergeOptimizeRound(afterRound1, [{ target: "web-server", flags: [{ key: "instance-type", value: "t4g.large" }] }]);
    expect(afterRound2).toEqual([{ target: "web-server", flags: [{ key: "instance-type", value: "t4g.large" }] }]);
  });

  it("does not mutate the original scenario array", () => {
    const scenario = [{ target: "web", flags: [{ key: "instance-type", value: "t3.large" }] }];
    const result = mergeOptimizeRound(scenario, [{ target: "data", flags: [{ key: "volume-type", value: "gp3" }] }]);
    expect(scenario).toHaveLength(1);
    expect(result).not.toBe(scenario);
  });

  it("a remove entry always wins outright when it's the new round's entry", () => {
    const withFlags = [{ target: "orphan-eip", flags: [{ key: "hours-per-month", value: "173" }] }];
    const removed = mergeOptimizeRound(withFlags, [{ target: "orphan-eip", flags: [], remove: true }]);
    expect(removed).toEqual([{ target: "orphan-eip", flags: [], remove: true }]);
  });

  it("a remove entry already staged stays a remove even when a later round's entry for the same target is flags-only", () => {
    // Regression: an earlier version of the order check only looked at
    // *which side* was processed second, so a flags-only entry landing on
    // top of an already-removed target silently overwrote the remove
    // marker — exactly backwards from "remove always wins".
    const alreadyRemoved = [{ target: "orphan-eip", flags: [], remove: true }];
    const stillRemoved = mergeOptimizeRound(alreadyRemoved, [{ target: "orphan-eip", flags: [{ key: "hours-per-month", value: "173" }] }]);
    expect(stillRemoved).toEqual([{ target: "orphan-eip", flags: [], remove: true }]);
  });
});

describe("cliErrorForDisplay", () => {
  // What CliError carries for a .tf whose data blocks need AWS: the echoed
  // command line, then the CLI's real stderr (non-TTY: no wrapping).
  const cliErr =
    "cloudcosttree analyze /Users/x/infra/main.tf --export json:- --no-auto-refresh\n" +
    "✓ Prices refreshed automatically (it had been more than 15 days since the last update).\n\n" +
    "Please wait...\n\n" +
    "Error: could not read the configuration: this Terraform file can't be planned without valid AWS credentials.\n\n" +
    "CloudCostTree doesn't need an AWS account to estimate costs, but 1 data block in this file asks AWS for real values while Terraform plans, and no AWS credentials were found on this machine:\n\n" +
    "  data.aws_availability_zones.available  main.tf:4\n" +
    "    looks up the Availability Zones of your region\n" +
    '    hardcode instead: ["us-east-1a", "us-east-1b"] (your region\'s zone names)\n';

  it("drops the echoed command, progress lines and the Error: label, keeping line breaks", () => {
    const shown = cliErrorForDisplay(cliErr);
    expect(shown.startsWith("this Terraform file can't be planned without valid AWS credentials.")).toBe(true);
    expect(shown).not.toContain("--export json:-");
    expect(shown).not.toContain("Please wait");
    expect(shown).not.toContain("Prices refreshed");
    expect(shown).toContain("\n  data.aws_availability_zones.available  main.tf:4\n    looks up");
  });

  it("strips ANSI color codes (older CLI builds colored the label even when piped)", () => {
    const shown = cliErrorForDisplay("cloudcosttree analyze x\n\x1b[31mError:\x1b[0m something broke");
    expect(shown).toBe("something broke");
  });

  it("leaves a message with no Error: line intact (only ANSI-stripped)", () => {
    expect(cliErrorForDisplay("spawn cloudcosttree ENOENT")).toBe("spawn cloudcosttree ENOENT");
  });

  it("keeps the snapshot-collision phrase detectable", () => {
    const shown = cliErrorForDisplay('cloudcosttree history save x\nError: snapshot "a" already exists; use -force to overwrite');
    expect(isSnapshotCollisionError(shown)).toBe(true);
  });
});

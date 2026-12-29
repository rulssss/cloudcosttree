// What the extension looks for in the CLI's messages, compared with the
// CLI's own translations: rewording one there fails here.
import { readdirSync, readFileSync } from "fs";
import { join } from "path";
import { describe, expect, it } from "vitest";
import { errorLabel, isPreviewNotice, noticeLabel, unreadableConfig, usageHeading } from "../src/cliMessages";
import { cliErrorForDisplay, decideWritebackOutcome, extractNotices, isSnapshotCollisionError, parseOrgReportOutput } from "../src/jsonUtil";

const LOCALES = join(__dirname, "../../cli/pkg/i18n/locales");
const catalog: Record<string, Record<string, string>> = Object.assign(
  {},
  ...readdirSync(LOCALES).filter((f) => f.endsWith(".json")).map((f) => JSON.parse(readFileSync(join(LOCALES, f), "utf8"))),
);

function say(language: string, english: string): string {
  if (!(english in catalog)) throw new Error(`the CLI no longer says ${JSON.stringify(english)}`);
  return language === "en" ? english : catalog[english][language];
}

describe.each(["en", "es", "pt", "de", "ja"])("the CLI's messages in %s", (language) => {
  const t = (english: string): string => say(language, english);
  const note = t("note");
  const warning = t("warning");

  it("labels", () => {
    expect(`${t("Error: ")}x`.replace(errorLabel, "")).toBe("x");
    expect(`${note}: x`.replace(noticeLabel, "")).toBe("x");
    expect(`${warning}: x`.replace(noticeLabel, "")).toBe("x");
    expect(usageHeading.test(`CloudCostTree\n\n${t("Usage:")}\n  cloudcosttree`)).toBe(true);
    expect(t("could not read the configuration: %v").replace("%v", "x").replace(unreadableConfig, "")).toBe("x");
  });

  it("an error is shown without its labels", () => {
    const stderr = `\x1b[31m${t("Error: ")}\x1b[0m${t("could not read the configuration: %v").replace("%v", "main.tf:3")}`;
    expect(cliErrorForDisplay(`cloudcosttree main.tf\n${stderr}`)).toBe("main.tf:3");
  });

  it("notices are found, and a credential-free preview is told apart", () => {
    const preview = Object.keys(catalog).find((k) => k.startsWith("could not authenticate to AWS (%s)"))!;
    const notices = extractNotices(`\x1b[33m${note}:\x1b[0m ${t(preview)}\n\x1b[33m${warning}:\x1b[0m other\n`);
    expect(notices).toHaveLength(2);
    expect(notices.map(isPreviewNotice)).toEqual([true, false]);
  });

  it("a snapshot that already exists", () => {
    const message = t("a snapshot named %q already exists; use -force to overwrite").replace("%q", '"main"');
    expect(isSnapshotCollisionError(`${t("Error: ")}${message}`)).toBe(true);
    expect(isSnapshotCollisionError(`${t("Error: ")}x`)).toBe(false);
  });

  it("--write-changes: the summary is a success, a warning is not", () => {
    const summary = t("--write-changes: %d change(s) written, %d skipped -> %s");
    expect(decideWritebackOutcome(false, "", `${summary}\n`)).toEqual({ ok: true, message: summary });
    const failure = t("--write-changes: %v").replace("%v", "disk full");
    expect(decideWritebackOutcome(false, "", `\x1b[33m${warning}:\x1b[0m ${failure}\n`)).toEqual({ ok: false, message: "--write-changes: disk full" });
  });
});

describe("the Free plan's organization report", () => {
  const doc = { error: "roots_required", message: "needs Roots" };
  it("shows the CLI's translation, or its English text from an older CLI", () => {
    expect(parseOrgReportOutput(JSON.stringify(doc))).toEqual({ kind: "rootsRequired", message: "needs Roots" });
    const translated = { ...doc, translations: { "needs Roots": "necesita Roots" } };
    expect(parseOrgReportOutput(JSON.stringify(translated))).toEqual({ kind: "rootsRequired", message: "necesita Roots" });
  });
});

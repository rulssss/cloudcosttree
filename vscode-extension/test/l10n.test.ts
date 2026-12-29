// Every text a person sees has a translation in the four languages, and
// nothing is left over from a text that changed.
import { existsSync, readdirSync, readFileSync } from "fs";
import { join } from "path";
import { afterEach, describe, expect, it } from "vitest";
import { addCliTexts, cliLanguage, cliText, setBundle, tr, trn } from "../src/l10n";
import { readSource, ROOT } from "./l10nSource";

type Texts = Record<string, string>;
const LANGUAGES = ["es", "pt-br", "de", "ja"];
const read = (file: string): Texts => JSON.parse(readFileSync(join(ROOT, file), "utf8"));

// What has to be the same in every language: {0}, flags, settings, amounts,
// links, IAM actions and line breaks.
const FIXED = /\{\d+\}|--[a-z][a-z-]*|\$\d+(?:\.\d+)?|https?:\/\/[\w./{}#-]+|cloudcosttree\.\w+|\b[a-z0-9/]+:[A-Z][A-Za-z]+|\n/g;
const fixed = (text: string): string[] => (text.match(FIXED) ?? []).sort();
const edges = (text: string): string => `${/^\s*/.exec(text)![0]}|${/\s*$/.exec(text)![0]}`;

function expectSameParts(texts: Texts, english: (key: string) => string): void {
  for (const [key, text] of Object.entries(texts)) {
    expect(text.trim(), key).not.toBe("");
    expect(fixed(text), key).toEqual(fixed(english(key)));
    expect(edges(text), key).toBe(edges(english(key)));
  }
}

describe("texts in the source", () => {
  const { texts, problems } = readSource();

  it("are literals, get all their arguments and go through tr", () => {
    expect(problems).toEqual([]);
    expect(texts.size).toBeGreaterThan(400);
  });

  it.each(LANGUAGES)("are all translated to %s, with none left over", (language) => {
    const bundle = read(`l10n/bundle.l10n.${language}.json`);
    expect([...texts.keys()].filter((t) => !(t in bundle))).toEqual([]);
    expect(Object.keys(bundle).filter((t) => !texts.has(t))).toEqual([]);
    expectSameParts(bundle, (key) => key);
  });
});

describe("commands and settings", () => {
  const manifest = JSON.parse(readFileSync(join(ROOT, "package.json"), "utf8"));
  const english = read("package.nls.json");

  it("all come from package.nls.json, which has nothing else", () => {
    const shown: string[] = [
      ...manifest.contributes.commands.map((c: { title: string }) => c.title),
      ...Object.values<{ description: string }>(manifest.contributes.configuration.properties).map((s) => s.description),
    ];
    expect(shown.filter((t) => !/^%[\w.]+%$/.test(t))).toEqual([]);
    expect(shown.map((t) => t.slice(1, -1)).sort()).toEqual(Object.keys(english).sort());
    expect(manifest.l10n).toBe("./l10n");
  });

  it.each(LANGUAGES)("are all translated to %s", (language) => {
    const texts = read(`package.nls.${language}.json`);
    expect(Object.keys(texts).sort()).toEqual(Object.keys(english).sort());
    expectSameParts(texts, (key) => english[key]);
    for (const [key, text] of Object.entries(texts)) {
      if (key.startsWith("command.")) expect(text.startsWith("CloudCostTree: "), key).toBe(true);
    }
  });

  it("there are no files for a language VS Code would not look for", () => {
    expect(readdirSync(join(ROOT, "l10n")).sort()).toEqual(LANGUAGES.map((l) => `bundle.l10n.${l}.json`).sort());
    expect(existsSync(join(ROOT, "package.nls.pt.json"))).toBe(false);
  });

  // A notice that sends a person to a command or a button names it as it is.
  it.each(LANGUAGES)("are named the same in the texts that point at them, in %s", (language) => {
    const nls = read(`package.nls.${language}.json`);
    const bundle = read(`l10n/bundle.l10n.${language}.json`);
    const find = (start: string): string => bundle[Object.keys(bundle).find((k) => k.startsWith(start))!];
    const name = (command: string): string => nls[`command.${command}`].replace("CloudCostTree: ", "");
    expect(find("CloudCostTree: select a baseline file first")).toContain(name("selectAsBaseline"));
    expect(find("No month-over-month trend here")).toContain(name("openOrgReportFile"));
    expect(find("CloudCostTree: save at least two snapshots first")).toContain(bundle["Save Snapshot"]);
    expect(find('CloudCostTree: "Open HTML report"')).toContain(bundle["Open HTML report"]);
  });
});

describe("tr", () => {
  afterEach(() => setBundle(undefined));

  it("falls back to English, and fills the arguments in either way", () => {
    expect(tr("Team {0}", "a{1}")).toBe("Team a{1}");
    setBundle({ "Team {0}": "Equipo {0}" });
    expect(tr("Team {0}", "$&")).toBe("Equipo $&");
    expect(tr("toString")).toBe("toString");
  });

  it("has a real singular and plural", () => {
    expect(trn(1, "{0} stack", "{0} stacks", 1)).toBe("1 stack");
    expect(trn(0, "{0} stack", "{0} stacks", 0)).toBe("0 stacks");
  });

  it("shows a CLI text as it is when the CLI sent no translation", () => {
    addCliTexts(undefined);
    expect(cliText("Idle instance")).toBe("Idle instance");
    addCliTexts({ "Idle instance": "Instancia inactiva" });
    expect(cliText("Idle instance")).toBe("Instancia inactiva");
  });

  it("gives the CLI the language the extension itself has", () => {
    expect(["es", "pt-br", "de", "ja", "en"].map(cliLanguage)).toEqual(["es", "pt", "de", "ja", "en"]);
    expect(["fr", "pt", "es-mx", "zh-cn"].map(cliLanguage)).toEqual(["en", "en", "en", "en"]);
  });
});

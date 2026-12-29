// The panel in each language, with every captured CLI document: no text the
// extension has a translation for may stay in English on screen. The CLI's
// own texts do stay in English here: these documents have no "translations",
// like those of a CLI from before v0.2.51.
import { readdirSync, readFileSync } from "fs";
import { join } from "path";
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { setBundle } from "../src/l10n";
import { fieldsFor } from "../src/whatIf";

const FIXTURES = join(__dirname, "fixtures");
const documents = readdirSync(FIXTURES).filter((f) => f.endsWith(".json") && f !== "org-report-free.json");
const load = (name: string) => JSON.parse(readFileSync(join(FIXTURES, name), "utf8"));
const LANGUAGES = ["es", "pt-br", "de", "ja"];

function send(data: unknown): void {
  window.dispatchEvent(new MessageEvent("message", { data }));
}

function messageFor(name: string): Record<string, unknown> {
  const type = name.startsWith("org-report") ? "orgReport" : name.startsWith("history") ? "historyComparison" : name.startsWith("comparison") ? "comparison" : "analysis";
  return { type, data: load(name), baselinePath: "a.tf", currentPath: "b.tf" };
}

/** Every piece of text on screen, tooltips and placeholders included. */
function shown(): string[] {
  const out: string[] = [];
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (walker.nextNode()) out.push(walker.currentNode.textContent ?? "");
  for (const e of document.querySelectorAll("[title], [placeholder], [aria-label]")) {
    for (const a of ["title", "placeholder", "aria-label"]) out.push(e.getAttribute(a) ?? "");
  }
  return out.map((s) => s.trim()).filter(Boolean);
}

/** Texts on screen that are the English side of a translation. */
function leftInEnglish(bundle: Record<string, string>): string[] {
  const patterns = Object.entries(bundle)
    .filter(([en, text]) => en !== text && /[A-Za-z]{3}/.test(en.replace(/\{\d+\}/g, "")))
    .map(([en, text]) => ({ en: asPattern(en), text: asPattern(text) }));
  return shown().filter((s) => patterns.some((p) => p.en.test(s) && !p.text.test(s)));
}

function asPattern(text: string): RegExp {
  const parts = text.trim().split(/\{\d+\}/).map((p) => p.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  return new RegExp(`^${parts.join("[\\s\\S]*")}$`);
}

beforeAll(async () => {
  (window as unknown as { acquireVsCodeApi: () => unknown }).acquireVsCodeApi = () => ({ postMessage: vi.fn(), getState: () => undefined, setState: () => {} });
  // jsdom has no canvas 2D context; Chart.js no-ops (see main.test.ts).
  HTMLCanvasElement.prototype.getContext = (() => null) as typeof HTMLCanvasElement.prototype.getContext;
  await import("../media/main");
});

beforeEach(() => {
  document.body.innerHTML = '<div id="root"></div>';
});

afterAll(() => setBundle(undefined));

describe.each(LANGUAGES)("the panel in %s", (language) => {
  const bundle: Record<string, string> = JSON.parse(readFileSync(join(__dirname, `../l10n/bundle.l10n.${language}.json`), "utf8"));
  beforeEach(() => setBundle(bundle));

  it.each(documents)("%s", (name) => {
    send(messageFor(name));
    send({ type: "loading", loading: false });
    expect(shown().length).toBeGreaterThan(10);
    expect(leftInEnglish(bundle)).toEqual([]);
  });

  it("each resource's detail and What-If form", () => {
    const analysis = load("analysis.json");
    send({ type: "analysis", data: analysis });
    send({ type: "loading", loading: false });
    const count = document.querySelectorAll(".cct-node").length;
    expect(count).toBeGreaterThan(1);
    for (const type of new Set<string>(JSON.stringify(analysis).match(/"type":\s*"[^"]+"/g)!.map((t) => /"([^"]+)"$/.exec(t)![1]))) {
      send({ type: "whatIfFields", resourceType: type, fields: fieldsFor(type) });
    }
    for (let i = 0; i < count; i++) {
      (document.querySelectorAll(".cct-node")[i] as HTMLElement).click();
      expect(leftInEnglish(bundle)).toEqual([]);
    }
  });

  it("while it loads, and with an error", () => {
    send({ type: "loading", loading: true, withUsage: true });
    expect(leftInEnglish(bundle)).toEqual([]);
    send({ type: "loading", loading: false });
    send({ type: "error", message: "x" });
    expect(leftInEnglish(bundle)).toEqual([]);
  });

  it("shows the CLI's translations when it sends them", () => {
    const data = load("analysis-merged.json");
    const text: string = data.finops.recommendations[0].recommendation;
    send({ type: "analysis", data: { ...data, translations: { [text]: "«translated»" } } });
    send({ type: "loading", loading: false });
    expect(document.body.textContent).toContain("«translated»");
    expect(document.body.textContent).not.toContain(text);
  });
});

// Reads the texts to translate from the extension's own source, for
// l10n.test.ts.
import * as fs from "fs";
import * as path from "path";
import * as ts from "typescript";

export const ROOT = path.join(__dirname, "..");

function sources(): string[] {
  const src = fs.readdirSync(path.join(ROOT, "src")).filter((f) => f.endsWith(".ts"));
  return [...src.map((f) => path.join("src", f)), path.join("media", "main.ts")];
}

function literal(node: ts.Node | undefined): string | undefined {
  return node && ts.isStringLiteralLike(node) ? node.text : undefined;
}

export interface SourceTexts {
  /** Every text given to tr, trn or mark, and the What-If fields' labels. */
  texts: Map<string, string>;
  /** Calls whose text can't be read, and texts a person sees outside tr. */
  problems: string[];
}

// Constants shown through tr(variable): each is a mark("...") somewhere, or
// a What-If field's label.
const VARIABLE_TEXTS = new Set(["field.label", "MONTHS[i]", "s.source", "entry.cause", "name", "rec.severity.toUpperCase()", "v.action.toUpperCase()"]);

// Sentences that are not for a person: they are looked for, or are code.
const NOT_SHOWN = [/^cct-/, /^cloudcosttree\b/, /^--/, /^data:/, /^rgba?\(/, /px /, /^\*\*\//, /^aws /];

export function readSource(): SourceTexts {
  const texts = new Map<string, string>();
  const problems: string[] = [];
  for (const file of sources()) {
    const sf = ts.createSourceFile(file, fs.readFileSync(path.join(ROOT, file), "utf8"), ts.ScriptTarget.Latest, true);
    const at = (node: ts.Node) => `${file}:${sf.getLineAndCharacterOfPosition(node.getStart()).line + 1}`;
    const visit = (node: ts.Node): void => {
      if (ts.isCallExpression(node) && !file.endsWith("l10n.ts")) {
        const name = node.expression.getText();
        const shown = name === "trn" ? [node.arguments[1], node.arguments[2]] : name === "tr" || name === "mark" ? [node.arguments[0]] : [];
        for (const arg of shown) {
          const text = literal(arg);
          if (text !== undefined) texts.set(text, at(arg));
          else if (!VARIABLE_TEXTS.has(arg.getText())) problems.push(`${at(arg)}: ${name}(${arg.getText()}) is not a literal`);
        }
        const args = Math.max(0, node.arguments.length - (name === "trn" ? 3 : 1));
        for (const arg of shown) {
          for (const [, i] of (literal(arg) ?? "").matchAll(/\{(\d+)\}/g)) {
            if (name !== "mark" && Number(i) >= args) problems.push(`${at(arg)}: nothing is given for {${i}}`);
          }
        }
      }
      if (file.endsWith("whatIf.ts") && ts.isPropertyAssignment(node) && node.name.getText() === "label") {
        texts.set(literal(node.initializer) ?? "", at(node));
      }
      if (ts.isStringLiteralLike(node) || ts.isTemplateExpression(node)) checkShown(node, at, problems, file);
      ts.forEachChild(node, visit);
    };
    visit(sf);
  }
  return { texts, problems };
}

// A sentence (two words or more) outside tr would stay in English.
function checkShown(node: ts.Node, at: (n: ts.Node) => string, problems: string[], file: string): void {
  if (/(?:cliMessages|telemetry|telemetryEvents|types|l10n|whatIf)\.ts$/.test(file)) return;
  const text = ts.isTemplateExpression(node) ? [node.head.text, ...node.templateSpans.map((s) => s.literal.text)].join("·") : (node as ts.StringLiteralLike).text;
  if (!/[A-Za-z]{2,}[,:;.]? [A-Za-z(]{2,}/.test(text) || NOT_SHOWN.some((r) => r.test(text)) || text.includes("<!DOCTYPE")) return;
  for (let p: ts.Node | undefined = node.parent; p; p = p.parent) {
    if (ts.isCallExpression(p) && ["tr", "trn", "mark"].includes(p.expression.getText())) return;
    if (ts.isBlock(p)) break;
  }
  problems.push(`${at(node)}: ${JSON.stringify(text)} is shown without tr`);
}

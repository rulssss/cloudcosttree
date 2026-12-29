// The extension's texts in VS Code's language (English, Spanish, Brazilian
// Portuguese, German or Japanese). The English text is the key, as in
// vscode.l10n, whose bundles (l10n/bundle.l10n.<language>.json) these are.
// This is not vscode.l10n.t itself because the panel's script and the modules
// tested without VS Code need the same texts and can't import "vscode".
//
// test/l10n.test.ts reads the calls from the source: the text has to be a
// literal, and it fails when a language misses one or has one too many.

export type Bundle = Record<string, string>;
type Arg = string | number;

let bundle: Bundle = {};
let cliTexts: Bundle = {};

/** Sets the translations: vscode.l10n.bundle, undefined in English. */
export function setBundle(b: Bundle | undefined): void {
  bundle = b ?? {};
}

/** The text in the current language, with {0}, {1}... replaced by args. */
export function tr(message: string, ...args: Arg[]): string {
  const text = Object.prototype.hasOwnProperty.call(bundle, message) ? bundle[message] : message;
  return text.replace(/\{(\d+)\}/g, (whole, i: string) => (Number(i) < args.length ? String(args[Number(i)]) : whole));
}

/** tr of one when n is 1, of many otherwise. Both take the same args. */
export function trn(n: number, one: string, many: string, ...args: Arg[]): string {
  return n === 1 ? tr(one, ...args) : tr(many, ...args);
}

/** Points out a text that is shown later through tr(variable). */
export function mark(message: string): string {
  return message;
}

/** Remembers the translations a CLI document brought with it. */
export function addCliTexts(texts: Bundle | undefined): void {
  cliTexts = { ...cliTexts, ...texts };
}

/**
 * A text from the CLI's JSON (always English there), as the CLI says it in
 * the current language. A CLI older than v0.2.51 sends no translations: its
 * texts stay in English.
 */
export function cliText(text: string): string {
  return Object.prototype.hasOwnProperty.call(cliTexts, text) ? cliTexts[text] : text;
}

/**
 * The CLI's code for a VS Code display language. Only the ones there is a
 * bundle for (VS Code looks for its exact code), so the CLI and the extension
 * never speak different languages.
 */
export function cliLanguage(vscodeLanguage: string): string {
  const codes: Record<string, string> = { es: "es", "pt-br": "pt", de: "de", ja: "ja" };
  return codes[vscodeLanguage.toLowerCase()] ?? "en";
}

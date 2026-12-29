// The words the extension looks for in what the CLI prints on stderr, in
// each language it speaks (the extension runs it in VS Code's). English stays
// first: it is all an older CLI knows. test/cliMessages.test.ts compares them
// with the CLI's own translations, so a change there can't break this.

const ERROR_LABELS = ["Error", "Erro", "Fehler", "エラー"];
const NOTICE_LABELS = ["note", "warning", "nota", "aviso", "Hinweis", "Warnung", "注", "警告"];
const USAGE_LABELS = ["Usage:", "Uso:", "Verwendung:", "使い方:"];
const UNREADABLE_CONFIG = [
  "could not read the configuration",
  "no se pudo leer la configuración",
  "não foi possível ler a configuração",
  "die Konfiguration konnte nicht gelesen werden",
  "設定を読み取れませんでした",
];
const PREVIEW_NOTICE = [
  "credential-free preview",
  "vista previa sin credenciales",
  "prévia sem credenciais",
  "Vorschau ohne Zugangsdaten",
  "認証情報なしのプレビュー",
];

export const errorLabel = new RegExp(`^(?:${ERROR_LABELS.join("|")}):\\s*`);
export const noticeLabel = new RegExp(`^(?:${NOTICE_LABELS.join("|")}):\\s*`, "i");
export const unreadableConfig = new RegExp(`^(?:${UNREADABLE_CONFIG.join("|")}):\\s*`);
export const usageHeading = new RegExp(`^\\s*(?:${USAGE_LABELS.join("|")})`, "m");

// "a snapshot named %q already exists; use -force to overwrite", with its
// spaces collapsed.
export const snapshotExists =
  /already exists;\s*use\s*-force\s*to overwrite|ya existe un snapshot llamado .*-force|já existe um snapshot chamado .*-force|ein Snapshot namens .* existiert bereits; .*-force|という名前のスナップショットはすでに存在します.*-force/i;

/** A plan estimated without AWS credentials: expected, not a problem. */
export function isPreviewNotice(notice: string): boolean {
  return PREVIEW_NOTICE.some((text) => notice.includes(text));
}

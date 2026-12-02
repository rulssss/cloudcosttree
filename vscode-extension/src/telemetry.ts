// Minimal, privacy-respecting usage telemetry: anonymous events fired only
// when a command actually runs (never on activate() — that fires on every
// VS Code launch regardless of whether CloudCostTree is touched, which
// would just re-measure installs, not usage). No file contents, paths,
// project names, tags, or cost figures are ever included — see README.md's
// Privacy section, which this module's behavior must keep matching. Coarse
// buckets and the derived event properties come from telemetryEvents.ts.
import * as crypto from "crypto";
import * as https from "https";
import * as os from "os";
import * as vscode from "vscode";
import { omitUndefined, TelemetryProps } from "./telemetryEvents";

const POSTHOG_HOST = "us.i.posthog.com";
const POSTHOG_API_KEY = "phc_AxkwLS4TTPBBeBvREuseMQTPTujkN9TjyihDstJqbSab";
const TELEMETRY_ID_KEY = "cloudcosttree.telemetryId";
const REQUEST_TIMEOUT_MS = 3000;

let extensionContext: vscode.ExtensionContext | undefined;

export function init(context: vscode.ExtensionContext): void {
  extensionContext = context;
}

// A random id of this extension's own, stored separately from
// vscode.env.machineId so this ping can never be correlated with any other
// extension's telemetry for the same machine.
function telemetryId(): string | undefined {
  if (!extensionContext) return undefined;
  let id = extensionContext.globalState.get<string>(TELEMETRY_ID_KEY);
  if (!id) {
    id = crypto.randomUUID();
    void extensionContext.globalState.update(TELEMETRY_ID_KEY, id);
  }
  return id;
}

// Base properties every event carries: which extension/VS Code/OS combo the
// usage came from, nothing about what was analyzed.
function baseProperties(): TelemetryProps {
  return {
    extensionVersion: extensionContext?.extension.packageJSON.version,
    vscodeVersion: vscode.version,
    platform: os.platform(),
  };
}

// trackUsed fires the long-standing "extension_used" event — one per
// command invocation, kept so the historical "does this extension have real
// users" series stays continuous alongside the richer per-action events.
export function trackUsed(): void {
  track("extension_used");
}

// track fires one named event with the given properties merged onto the
// base set. Best-effort and silent: a failed or slow request must never
// affect the command that triggered it.
export function track(event: string, props: TelemetryProps = {}): void {
  if (!vscode.env.isTelemetryEnabled) return;

  const id = telemetryId();
  if (!id) return;

  const payload = JSON.stringify({
    api_key: POSTHOG_API_KEY,
    event,
    distinct_id: id,
    properties: { ...baseProperties(), ...omitUndefined(props) },
  });

  try {
    const req = https.request(
      {
        hostname: POSTHOG_HOST,
        path: "/capture/",
        method: "POST",
        headers: { "Content-Type": "application/json", "Content-Length": Buffer.byteLength(payload) },
        timeout: REQUEST_TIMEOUT_MS,
      },
      (res) => res.resume() // drain and discard — nothing in the response is used
    );
    req.on("error", () => {}); // offline, DNS failure, PostHog outage — never surfaced to the user
    req.on("timeout", () => req.destroy());
    req.write(payload);
    req.end();
  } catch {
    // Never let a telemetry failure interrupt the command that called this.
  }
}

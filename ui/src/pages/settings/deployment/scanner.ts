import type { Risk } from "@/lib/settings";
import { formatBytes } from "@/lib/format";
import { plural } from "@/lib/values";
import type { SectionPlan } from "../section/meet";
import { sayTime } from "../section/say";

// The virus scanner that files are sent to (#3524).

export interface ScannerSettings {
  enabled?: boolean;
  address?: string;
  timeout_seconds?: number;
  max_bytes?: number;
  status?: "not_set" | "off" | "answering" | "unreachable";
  /** Why it does not answer, in a sentence. */
  status_message?: string;
}

export interface ScannerForm {
  enabled: boolean;
  address: string;
  timeout_seconds: number | null;
  max_bytes: number | null;
}

/** A form or an automation that has files scanned. */
export interface ScannerUse {
  kind: string;
  id: string;
  name: string;
}

const PORT = 3310;
const HOST_PORT = /^(\[[0-9a-f:]+\]|[^\s:/]+):(\d{1,5})$/i;

/** What people paste, as a name and a port. */
export function tidyAddress(text: string): string {
  const v = text.trim().replace(/^tcp:\/\//, "");
  return /^[^\s:/]+$/.test(v) ? `${v}:${PORT}` : v;
}

export function addressProblem(text: string): string {
  const port = Number(HOST_PORT.exec(tidyAddress(text))?.[2]);
  return port > 0 && port < 65_536 ? "" : "Enter a name and a port, such as clamd:3310.";
}

export const PLAN: SectionPlan<ScannerSettings, ScannerForm, ScannerUse[]> = {
  id: "file-scanner",
  path: "/settings/file-scan",
  fields: [
    { id: "enabled", label: "Scan uploaded files", noUsual: true },
    { id: "address", label: "ClamAV server address", noUsual: true, say: (a: string) => a || "empty" },
    { id: "timeout_seconds", label: "Timeout", say: (n: number | null) => sayTime(n) },
    { id: "max_bytes", label: "Largest file to scan", say: (n: number | null) => (n === null ? "empty" : formatBytes(n)) },
  ],
  read: (s) => ({ enabled: s.enabled ?? false, address: s.address ?? "", timeout_seconds: s.timeout_seconds ?? null, max_bytes: s.max_bytes ?? null }),
  write: (f, was) => ({ enabled: f.enabled, address: tidyAddress(f.address), timeout_seconds: f.timeout_seconds ?? was.timeout_seconds, max_bytes: f.max_bytes ?? was.max_bytes }),
};

const sayUses = (n: number) => plural(n, "form or automation", "forms and automations");

/** `silent` is the address that was tried and did not answer. */
export function risksOf(was: ScannerForm, now: ScannerForm, uses: number, silent: string | undefined): Risk[] {
  const risks: Risk[] = [];
  if (was.enabled && !now.enabled) {
    risks.push({ title: "Turn off virus scanning?", text: `Files are accepted without a virus check.${uses ? ` This affects ${sayUses(uses)}. Automations that scan files get no result and may reject the files.` : ""}`, act: "Turn off" });
  }
  if (now.enabled && silent === tidyAddress(now.address)) {
    risks.push({ title: "Save an address that does not respond?", text: `Files are rejected until the scanner responds${uses ? ` by ${sayUses(uses)}` : ""}.`, act: "Save anyway" });
  }
  return risks;
}

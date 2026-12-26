import { useMutation } from "@tanstack/react-query";

import { apiFetchRaw } from "@/api/portal/client";
import { saveBlob } from "@/lib/download";
import { startJob } from "./jobs";
import { exportPath } from "./moves";
import type { Refusal, Release } from "./types";

// An application as a file, for another portal (#3368, #3375).

const FORMAT = "mcp-data-platform.application";
const NEWEST = 2;
export const FILE_MOST = 64 * 1024 * 1024;

export type NameGroup = "connections" | "secrets" | "sources" | "bot_checks";

interface BundledScript {
  name: string;
  display_name?: string;
  source?: string;
  handlers?: { endpoints?: BundledAddress[] | null } | null;
  /** Its one address, in a file of the first format. */
  endpoint?: BundledAddress | null;
}

interface BundledAddress {
  name: string;
  auth_mode?: string;
}

export interface Bundle {
  format: string;
  format_version: number;
  application: { name: string; description?: string };
  release: number;
  scripts?: BundledScript[] | null;
  schema?: { connection: string; migrations?: { version: number }[] | null } | null;
  sites?: string[] | null;
  /** What it calls things of the portal it comes from. */
  names?: Partial<Record<NameGroup, string[] | null>>;
}

/** The file as an application, or why it is none. */
export function readBundle(text: string, file: string): Bundle | string {
  const wrong = `“${file}” is not an exported application. Choose the file that Export created.`;
  let found: Bundle;
  try {
    found = JSON.parse(text) as Bundle;
  } catch {
    return wrong;
  }
  if (found?.format !== FORMAT || !found.application?.name) return wrong;
  return found.format_version > NEWEST ? "This file comes from a newer version of the portal. Update this portal first, then import the file again." : found;
}

/** A form that people open without signing in here. An import approves nothing, so it waits for an administrator. */
export interface WaitingForm {
  script: string;
  script_id: string;
  endpoint: string;
  auth_mode: string;
  /** The imported version. */
  version: number;
  /** What people get until it is approved. */
  approved_version?: number;
}

const isForm = (source = "") => /^def form_spec\(/m.test(source) && /^def form_submit\(/m.test(source);

/** The addresses of the forms that will wait for an approval. */
export const formsToApprove = ({ scripts }: Bundle): string[] =>
  (scripts ?? []).filter((s) => isForm(s.source)).flatMap((s) => s.handlers?.endpoints ?? (s.endpoint ? [s.endpoint] : [])).filter((e) => e.auth_mode && e.auth_mode !== "authenticated").map((e) => e.name);

export interface Imported {
  application: string;
  created?: boolean;
  scripts: Record<string, "created" | "new_version" | "unchanged"> | null;
  schedules_off?: number;
  left_out?: { kind: string; name: string }[] | null;
  forms_waiting?: WaitingForm[] | null;
  release?: Release;
}

/** What an import that stopped had already written. */
export interface ImportRefusal extends Refusal {
  imported?: Imported;
}

export const startImport = (bundle: Bundle, map: Record<string, string>) => startJob("/applications/import", { bundle, map });

/** Fetches the file of a release and saves it on the reader's computer. */
export function useExport(app: string, name: string) {
  return useMutation({
    mutationFn: async (release: number) => {
      const res = await apiFetchRaw(exportPath(app, release));
      if (!res.ok) throw new Error(((await res.json().catch(() => ({}))) as Refusal).detail ?? "The server did not answer.");
      const file = /filename="?([^";]+)"?/i.exec(res.headers.get("Content-Disposition") ?? "")?.[1] ?? `${name}-release-${release}.json`;
      saveBlob(await res.blob(), file);
      return file;
    },
  });
}

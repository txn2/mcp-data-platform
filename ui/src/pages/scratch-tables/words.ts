import { CircleCheck, FileText, History, LayoutGrid, Loader, Pin, TriangleAlert, Webhook, type LucideIcon } from "lucide-react";

import type { ScratchRow, ScratchUses, TableState } from "@/api/tables/scratch";
import type { ScratchSourceKind } from "@/api/tables/types";
import { COLUMN_TYPES } from "@/components/tables/shape";
import { entityHref } from "@/lib/entityRefs";
import type { Tone } from "@/lib/status";
import { plural, sayCount } from "@/lib/values";

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

export const LIST = "/scratch-tables";
export const RECONCILE = `${LIST}/reconcile`;
/** The two parts that administrators have, as the tabs name them. */
export const TABLE_PARTS = [{ path: LIST, label: "Tables" }, { path: RECONCILE, label: "Reconcile" }] as const;
export const pageOf = (id: string) => `${LIST}/${encodeURIComponent(id)}`;

const versions = ({ version, newest_version }: ScratchRow) => `Shows version ${sayCount(version)} of ${sayCount(newest_version)}`;
const done = ({ percent }: ScratchRow) => (percent === undefined ? "" : `${percent}% done`);

export const STATES: Record<TableState, { word: string; tone: Tone; icon: LucideIcon; more?: (row: ScratchRow) => string }> = {
  ok: { word: "Up to date", tone: "ok", icon: CircleCheck },
  live: { word: "Live", tone: "ok", icon: CircleCheck },
  pinned: { word: "Fixed version", tone: "off", icon: Pin, more: ({ version }) => `Version ${sayCount(version)}` },
  older: { word: "Outdated", tone: "warn", icon: History, more: versions },
  stuck: { word: "Update failed", tone: "bad", icon: TriangleAlert, more: versions },
  making: { word: "Creating", tone: "go", icon: Loader, more: done },
  updating: { word: "Updating", tone: "go", icon: Loader, more: done },
  failed: { word: "Creation failed", tone: "bad", icon: TriangleAlert },
  file_gone: { word: "Source file deleted", tone: "bad", icon: TriangleAlert },
};

export const NEEDS_ATTENTION: TableState[] = ["older", "stuck", "failed", "file_gone"];

export const FROM: Record<ScratchSourceKind, { word: string; icon: LucideIcon }> = {
  resource: { word: "Resource", icon: FileText },
  asset: { word: "Asset", icon: LayoutGrid },
  webhook: { word: "Webhook", icon: Webhook },
};

/** The page of what a table was made from, for a reader who may open it. */
export function sourcePage({ source }: ScratchRow): string | null {
  if (source.missing || !source.may_open) return null;
  return source.kind === "webhook" ? `/admin/webhooks/${encodeURIComponent(source.id)}` : entityHref(source.kind, source.id);
}

/** Why the reader cannot open the file, or undefined. */
export function noFile({ source }: ScratchRow): string | undefined {
  if (source.missing) return "The file was deleted";
  return source.may_open ? undefined : "You do not have access to this file";
}

/** Nothing can be asked of it. */
export const isNotMade = ({ state }: ScratchRow) => state === "making" || state === "failed";

/** Why the reader cannot change it, or undefined. */
export function whyNot({ may_change, source }: ScratchRow): string | undefined {
  if (may_change) return undefined;
  return source.kind === "webhook" ? "This table is managed by its webhook" : "Only the creator or an administrator can do this";
}

/** A query to start with, where the list knows only the name. */
export const queryFor = (row: ScratchRow) => `SELECT *\nFROM ${row.full_name}\nLIMIT 100`;

const TYPES = new Map(COLUMN_TYPES.map((t) => [t.value, t.label]));
const LIKE: [RegExp, string][] = [
  [/^(big|small|tiny)?int(eger)?$/i, "BIGINT"],
  [/^(double|real|decimal.*)$/i, "DOUBLE"],
  [/^timestamp/i, "TIMESTAMP"],
  [/^(var)?char/i, "VARCHAR"],
];

/** What the type of a column is called: "Whole number". */
export function sayType(type: string): string {
  const known = LIKE.find(([like]) => like.test(type))?.[1] ?? type.toUpperCase();
  return TYPES.get(known) ?? "";
}

/** What uses a table and is not named to this person: "2 automations and 1 prompt". */
export const sayHidden = ({ hidden_automations: automations, hidden_prompts: prompts }: Pick<ScratchUses, "hidden_automations" | "hidden_prompts">, more = "") =>
  ([[automations, "automation"], [prompts, "prompt"]] as const).filter(([n]) => n > 0).map(([n, kind]) => plural(n, `${more}${kind}`)).join(" and ");

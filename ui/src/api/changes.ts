import type { Nouns } from "@/lib/list";
import { toast, type ToastMessage } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { apiFetch as portalFetch } from "./portal/client";

// What the pages share about changing things (#3584): noticing that somebody
// else saved first, taking a change back, and changing many at once.

/** Goes with a save, so that it is refused when somebody else saved since. */
export const basedOn = (version: string | number | undefined): Record<string, string> => (version === undefined ? {} : { "If-Match": `"${version}"` });

export interface ChangedSince {
  by?: string;
  at?: string;
}

const CHANGED = "urn:mcp-data-platform:problem:changed-since";

/** Who saved first, when that is why a save was refused. */
export function changedSince(error: unknown): ChangedSince | null {
  const body = (error as { body?: { type?: string; changed_by?: string; changed_at?: string } } | null)?.body;
  return body?.type === CHANGED ? { by: body.changed_by, at: body.changed_at } : null;
}

/** The version there is now, when a save was refused because somebody else saved first. */
export const latestVersion = (error: unknown): string | undefined =>
  changedSince(error) ? (error as { body: { latest_version?: string } }).body.latest_version : undefined;

/** Another version is current than the one a decision was made on, so nothing was done. */
export interface NewerVersion {
  /** The one that was looked at. */
  version: number;
  latest_version: number;
  changed_by?: string;
  changed_at?: string;
}

/** The two versions, when that is why an approval or a publication was refused. */
export function newerVersion(error: unknown): NewerVersion | null {
  const body = (error as { body?: NewerVersion & { type?: string } } | null)?.body;
  return body?.type === "urn:mcp-data-platform:problem:newer-version" ? body : null;
}

const PROBLEM = "urn:mcp-data-platform:problem:";

/** Which field a refusal is about, as the server names it, or "". */
export function refusedField(error: unknown): string {
  const body = (error as { body?: { type?: string; field?: string } } | null)?.body;
  if (body?.field) return body.field;
  return body?.type?.startsWith(PROBLEM) && body.type !== CHANGED ? body.type.slice(PROBLEM.length) : "";
}

/** Comes with the answer to a change that can be taken back for a few minutes. */
export interface UndoTicket {
  id: string;
  until: string;
}

export interface Undone {
  status: string;
  /** How many were not restored. */
  not_restored?: number;
  /** Those can be taken back by the same ticket until its time is over. */
  again?: boolean;
}

export const undoChange = (ticket: UndoTicket) => portalFetch<Undone>(`/undo/${encodeURIComponent(ticket.id)}`, { method: "POST" });

/** Says what was done, with Undo beside it where it can be taken back. `after` reads again what the change was about, `left` says how many Undo did not change. */
export function toastWithUndo(text: string, undo: (() => Promise<unknown>) | undefined, after: () => void, done = "Undone", left = notPutBack): void {
  const run = undo && (() => {
    undo().then((answer) => toast(sayUndone(answer as Partial<Undone> | undefined, done, left, run)), (e: Error) => toast({ text: `The change could not be undone: ${e.message}`, undo: mayLater(e) ? run : undefined })).finally(after);
  });
  toast({ text, undo: run });
}

/** Whoever may not do it any more can still press Undo once they may again: the ticket stays good. */
const mayLater = (e: Error) => (e as { status?: number }).status === 403;

const notPutBack = (n: number) => `${sayCount(n)} ${n === 1 ? "was" : "were"} not restored`;

/** Whether everything was put back, and Undo once more where the rest may work now. */
function sayUndone(answer: Partial<Undone> | undefined, done: string, left: (n: number) => string, again?: () => void): ToastMessage {
  const rest = answer?.not_restored ?? 0;
  if (rest === 0) return { text: done };
  return { text: `${done}, but ${left(rest)}`, undo: answer!.again ? again : undefined };
}

export interface BulkResult {
  action: string;
  requested: number;
  applied: string[];
  skipped: { id: string; reason: string }[];
}

/** One action on many items. `path` is the list's own bulk route. */
export const bulk = (path: string, action: string, ids: Iterable<string>, args?: object, send: typeof portalFetch = portalFetch) =>
  send<BulkResult>(path, { method: "POST", body: JSON.stringify({ action, ids: [...ids], args }) });

/** "12 automations paused. 2 were not: they are running." */
export function sayBulk({ applied, skipped }: BulkResult, [one, many]: Nouns, did: string): string {
  const done = applied.length ? `${plural(applied.length, one, many)} ${did}.` : "";
  if (skipped.length === 0) return done;
  const reasons = [...new Set(skipped.map((s) => s.reason))];
  const why = reasons.length === 1 ? `: ${reasons[0]!.replace(/\.$/, "")}` : `, for ${reasons.length} different reasons`;
  return `${done} ${done ? `${skipped.length} ${skipped.length === 1 ? "was" : "were"} not` : `None ${did}`}${why}.`.trim();
}

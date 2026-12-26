import { findToAdd, type Candidate, type FoundToAdd, type ToAdd } from "@/api/portal/hooks/projectItems";
import type { ProjectKind } from "@/api/portal/hooks/projects";
import type { Found, PickItem, PickSource } from "@/lib/picker";
import { KINDS } from "./things";

// What the picker of "Add to this project" offers, and when (#3628).

export const keyOf = (kind: ProjectKind, id: string) => `${kind}:${id}`;

/** The kinds that are not listed: still on their way, or not to be had. */
export type Missing = Pick<FoundToAdd, "waiting" | "failed">;

const namesOf = (kinds: ProjectKind[]) => kinds.map((k) => KINDS[k].many).join(", ");

/** Says which kinds are not in the list, or undefined when none is missing. */
export function sayMissing({ waiting, failed }: Missing): string | undefined {
  const said = [
    waiting.length > 0 && `Still loading: ${namesOf(waiting)}.`,
    failed.length > 0 && `Could not be loaded: ${namesOf(failed)}. Search again to retry.`,
  ].filter(Boolean);
  return said.length ? said.join(" ") : undefined;
}

const itemOf = (c: Candidate, here: ReadonlySet<string>): PickItem => ({
  id: keyOf(c.kind, c.id),
  name: c.name || "No name",
  detail: [KINDS[c.kind].one, c.detail].filter(Boolean).join(" · "),
  group: KINDS[c.kind].many,
  icon: KINDS[c.kind].icon,
  reason: here.has(keyOf(c.kind, c.id)) ? "Already added" : undefined,
});

/** How long the results wait for what was used last, which stands above them. */
const FOR_RECENT = 400;
/** After this long, a kind that has not answered is named. */
const SLOW = 700;

const within = <T,>(promise: Promise<T>, ms: number) =>
  Promise.race([promise.catch(() => undefined), new Promise<undefined>((done) => { setTimeout(() => done(undefined), ms); })]);

interface Search {
  project: string;
  admin: boolean;
  only?: ProjectKind[];
  /** What was used last, and what the project has already. */
  start: () => Promise<ToAdd>;
  onMissing: (missing: Missing) => void;
}

/** What there is to offer: what was used last, then the kinds that have answered. */
function offered(text: string, began: ToAdd | undefined, only: ProjectKind[] | undefined, found: FoundToAdd["found"]): Found {
  const here = new Set(began?.here.map((h) => keyOf(h.kind, h.id)));
  const used = text.trim() ? [] : (began?.recent ?? []).filter((r) => !only || only.includes(r.kind));
  const recent = used.map((r) => itemOf({ kind: r.kind, id: r.id, name: r.name }, here));
  const parts = [...found.values()];
  const rest = parts.flatMap((f) => f.items.map((c) => itemOf(c, here))).filter((i) => !recent.some((r) => r.id === i.id));
  const further = parts.reduce((n, f) => n + Math.max(0, f.all - f.items.length), 0);
  return { items: [...recent, ...rest], total: recent.length + rest.length + further };
}

/** Asks every kind at once. What was used last is offered before any of them has answered. */
export const searchToAdd = ({ project, admin, only, start, onMissing }: Search): NonNullable<PickSource["search"]> => async (text, signal, partly) => {
  let now: FoundToAdd = { found: new Map(), waiting: [], failed: [] };
  let slow = false;
  const tell = () => {
    if (!signal.aborted) onMissing({ waiting: slow ? now.waiting : [], failed: now.failed });
  };
  const timer = setTimeout(() => { slow = true; tell(); }, SLOW);
  const beginning = within(start(), FOR_RECENT);
  const show = (began: ToAdd | undefined) => {
    const have = offered(text, began, only, now.found);
    if (have.items.length) partly?.(have);
    tell();
  };
  const onFound = (more: FoundToAdd) => {
    now = more;
    void beginning.then(show);
  };
  try {
    const [began, all] = await Promise.all([beginning.then((b) => { show(b); return b; }), findToAdd(project, text, { admin, only, signal, onFound })]);
    now = all;
    return offered(text, began, only, now.found);
  } finally {
    clearTimeout(timer);
    tell();
  }
};

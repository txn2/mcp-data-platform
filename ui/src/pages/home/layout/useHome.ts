import { useCallback, useMemo, useState } from "react";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";

import { ApiError } from "@/api/portal/client";
import { homeKey, resetHome, saveHome, useHomeArrangement, type HomeArrangement } from "@/api/portal/hooks/home";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { toast } from "@/lib/toast";
import { defaultsFor, named, plain, same, type Item } from "./arrangement";

/** What is kept while the page is open: the arrangement with its ids, so that a widget is the same one after it is saved. */
interface Kept extends Omit<HomeArrangement, "widgets"> {
  widgets: Item[] | null;
}

const waiting = new WeakMap<QueryClient, { last: Promise<unknown>; newest: number }>();

/**
 * Saves one after the other, each over the version the one before it made. Of
 * several that wait only the newest is sent, since each holds everything.
 */
function send(qc: QueryClient, widgets: Item[] | null, over?: number): Promise<void> {
  const line = waiting.get(qc) ?? { last: Promise.resolve(), newest: 0 };
  waiting.set(qc, line);
  const mine = ++line.newest;
  const run = async () => {
    if (mine !== line.newest) return;
    const version = over ?? qc.getQueryData<Kept>(homeKey)?.version ?? 0;
    const saved = widgets ? await saveHome(version, plain(widgets)) : await resetHome(version);
    await qc.cancelQueries({ queryKey: homeKey });
    qc.setQueryData<Kept>(homeKey, (now) => ({ version: saved.version, widgets: mine === line.newest || !now ? widgets : now.widgets }));
  };
  const done = line.last.then(run, run);
  line.last = done.catch(() => undefined);
  return done;
}

const isOlder = (e: unknown) => e instanceof ApiError && e.status === 409;
const whyNot = (e: unknown) => (e instanceof ApiError && e.status < 500 ? e.detail : "Home could not be saved. Try again in a moment.");

interface Draft {
  items: Item[];
  steps: Item[][];
  /** The version it is based on. */
  over: number;
}

/** What is stored, and what stands on Home by it. */
function useStored() {
  const query = useHomeArrangement();
  const { external } = usePortalAccess();
  const defaults = useMemo(() => defaultsFor(external), [external]);
  const own = query.data?.widgets;
  const live = useMemo(() => (own ? named(own) : defaults), [own, defaults]);
  return { query, defaults, own, live, version: query.data?.version ?? 0 };
}

/** A person's Home: what stands on it, and everything that changes it. */
export function useHome() {
  const qc = useQueryClient();
  const { query, defaults, own, live, version } = useStored();
  const [draft, setDraft] = useState<Draft | null>(null);
  const [saving, setSaving] = useState(false);
  const [failure, setFailure] = useState("");
  const stored = useCallback((items: Item[]) => (same(items, defaults) ? null : items), [defaults]);

  /** Shows the change at once and saves it. */
  const keep = useCallback(async (items: Item[]) => {
    await qc.cancelQueries({ queryKey: homeKey });
    qc.setQueryData<Kept>(homeKey, (now) => ({ version: now?.version ?? 0, widgets: stored(items) }));
    try {
      await send(qc, stored(items));
    } catch (e) {
      await qc.invalidateQueries({ queryKey: homeKey });
      toast({ text: isOlder(e) ? "Home was changed in another window. This is how it is now." : whyNot(e) });
    }
  }, [qc, stored]);

  const change = (items: Item[], said?: string) => {
    if (draft) {
      setDraft({ ...draft, items, steps: [...draft.steps, draft.items] });
      return;
    }
    if (said) toast({ text: said, undo: () => void keep(live) });
    void keep(items);
  };

  const begin = (items = live, over = version) => {
    setFailure("");
    setDraft({ items, steps: [], over });
  };
  const cancel = () => {
    if (draft && !same(draft.items, live)) {
      const was = draft;
      toast({ text: "Your changes were not kept.", undo: () => setDraft(was) });
    }
    setFailure("");
    setDraft(null);
  };
  const undo = () => {
    if (draft?.steps.length) setDraft({ ...draft, items: draft.steps[draft.steps.length - 1]!, steps: draft.steps.slice(0, -1) });
  };

  /** Another window was first: its Home is shown, and what was changed here can be taken up again. */
  const secondWindow = async (mine: Item[]) => {
    setDraft(null);
    await qc.invalidateQueries({ queryKey: homeKey });
    const now = qc.getQueryData<Kept>(homeKey)?.version ?? 0;
    toast({ text: "Home was changed in another window. This is how it is now.", open: { label: "Edit your version", run: () => begin(mine, now) } });
  };

  const done = async () => {
    if (!draft) return true;
    const before = live;
    if (same(draft.items, before) && draft.over === version) {
      setDraft(null);
      return true;
    }
    setSaving(true);
    setFailure("");
    try {
      await send(qc, stored(draft.items), draft.over);
      setDraft(null);
      toast({ text: "Home is saved.", undo: () => void keep(before) });
      return true;
    } catch (e) {
      if (!isOlder(e)) {
        setFailure(whyNot(e));
        return false;
      }
      await secondWindow(draft.items);
      return true;
    } finally {
      setSaving(false);
    }
  };

  const items = draft?.items ?? live;
  return {
    /** The arrangement is known, or could not be read: then this is the default, and it cannot be changed. */
    ready: query.data !== undefined || query.isError,
    unread: query.data === undefined && query.isError,
    retry: () => void query.refetch(),
    items,
    defaults,
    editing: draft !== null,
    dirty: draft !== null && !same(draft.items, live),
    isDefault: same(items, defaults),
    own: Boolean(own),
    canUndo: (draft?.steps.length ?? 0) > 0,
    saving,
    failure,
    change,
    begin: () => begin(),
    cancel,
    undo,
    done,
  };
}

export type Home = ReturnType<typeof useHome>;

import * as React from "react";

import { useLatest } from "@/lib/useLatest";
import { finds, tidy, type Found, type PickItem, type PickSource } from "./picker";

/** What a source offers for the text typed, wherever it comes from. */
export interface Offers {
  items: PickItem[];
  /** Set when the server did the matching: how many it has. */
  server?: { total: number };
  loading: boolean;
  failed: boolean;
  retry: () => void;
}

const WAIT = 200;

interface Answer {
  text: string;
  /** More is on its way. */
  partly: boolean;
  items: PickItem[];
  total: number;
}

/** Asks a source's own `search`, a moment after the last letter. Only the newest answer counts. */
function useSearch(source: PickSource, text: string, on: boolean) {
  const [answer, setAnswer] = React.useState<Answer | null>(null);
  const [failed, setFailed] = React.useState<string | null>(null);
  const [round, setRound] = React.useState(0);
  const search = useLatest(source.search);
  const asks = source.search !== undefined && on;
  React.useEffect(() => {
    if (!asks) return;
    const stop = new AbortController();
    const show = (partly: boolean) => ({ items, total }: Found) => {
      if (stop.signal.aborted) return;
      setAnswer({ text, partly, items, total: total ?? items.length });
      setFailed(null);
    };
    const ask = () => {
      search.current?.(text, stop.signal, show(true)).then(
        show(false),
        () => { if (!stop.signal.aborted) setFailed(text); },
      );
    };
    const timer = setTimeout(ask, text ? WAIT : 0);
    return () => {
      clearTimeout(timer);
      stop.abort();
    };
  }, [asks, text, round, search]);
  return { answer, failed: failed === text, retry: () => { setFailed(null); setRound((n) => n + 1); } };
}

/** Tells a page that asks through a hook what is typed, a moment after the last letter. */
function useTelling(source: PickSource, text: string, on: boolean): string {
  const [told, setTold] = React.useState("");
  const tell = useLatest(source.onSearch);
  React.useEffect(() => {
    if (!on) return;
    const timer = setTimeout(() => {
      setTold(text);
      tell.current?.(text);
    }, text ? WAIT : 0);
    return () => clearTimeout(timer);
  }, [on, text, tell]);
  return told;
}

/**
 * A page that asks through a hook has nothing until the next answer is there.
 * The last answer stays on hand until then, so that a line somebody is about to
 * press does not go away and come back.
 */
function useLastAnswer(source: PickSource): PickSource {
  const last = React.useRef<PickItem[]>([]);
  React.useEffect(() => { if (!source.loading) last.current = source.items ?? []; });
  if (!source.onSearch || !source.loading) return source;
  const held = last.current;
  return { ...source, items: [...held, ...(source.items ?? []).filter((i) => !held.some((h) => h.id === i.id))] };
}

/** What is on hand and still fits, while the server has not answered yet. */
const meanwhile = (items: PickItem[], text: string) => (text ? items.filter((i) => finds(i, text)) : items);

/** What the server sent for this text, or what of the last answer still fits. */
function ofServer(state: Pick<Offers, "failed" | "retry">, current: boolean, items: PickItem[], total: number, text: string): Offers {
  if (current) return { ...state, items, server: { total }, loading: false };
  const shown = meanwhile(items, text);
  return { ...state, items: shown, server: { total: shown.length }, loading: !state.failed };
}

const nothing = () => {};

/** What the page gave: everything, or what its last search found. */
function ofPage(source: PickSource, text: string, told: string): Offers {
  const { items = [], loading = false, failed = false, onRetry = nothing } = source;
  if (!source.onSearch) return { items, loading, failed, retry: onRetry };
  return ofServer({ failed, retry: onRetry }, told === text && !loading, items, source.total ?? items.length, text);
}

export function useOffers(given: PickSource, typed: string, on: boolean): Offers {
  const source = useLastAnswer(given);
  const text = tidy(typed);
  const { answer, failed, retry } = useSearch(source, text, on);
  const told = useTelling(source, text, on);
  if (!source.search) return ofPage(source, text, told);
  const offers = ofServer({ failed, retry }, answer?.text === text, answer?.items ?? [], answer?.total ?? 0, text);
  return { ...offers, loading: offers.loading || (answer?.partly === true && !failed) };
}

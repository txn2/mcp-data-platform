import { useCallback, useMemo, useRef } from "react";

import { inBase } from "./inApp";
import { fromAddress, toAddress, type ListState } from "./list";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** The row that is open beside the list, which `?open=` in the address names. */
export interface OpenRow {
  id: string | null;
  /** The link to one row: the list as it is, with this row open. */
  href: (id: string) => string;
  onOpen: (id: string) => void;
  /** Shows another row in its place, with the list behind it changed so that it holds the row: its page, or no filters. */
  onStep: (id: string, list?: Partial<ListState>) => void;
  onClose: () => void;
}

const OPEN = "open";

function withOpen(search: string, id: string | null) {
  const q = new URLSearchParams(search);
  if (id === null) q.delete(OPEN);
  else q.set(OPEN, id);
  return q.toString();
}

/**
 * What a person chose for a list, kept in the address: a link, the back button
 * and a reload give the same list. A choice rewrites the address and adds no
 * step to go back through. Opening a row does add one, so that Back closes it.
 */
export function useListAddress(currentPath: string, navigate: Navigate): [ListState, (state: ListState) => void, OpenRow] {
  const [, route = "", search = "", hash = ""] = /^([^?#]*)(\?[^#]*)?(#.*)?$/.exec(currentPath) ?? [];
  const state = useMemo(() => fromAddress(search), [search]);
  const onState = useCallback((next: ListState) => navigate(route + toAddress(next, search) + hash, { replace: true }), [navigate, route, search, hash]);
  // The list the row was opened from, when that is the step before this one.
  const from = useRef<string | null>(null);
  const id = new URLSearchParams(search).get(OPEN);
  if (id === null) from.current = null;
  const at = (row: string | null, list?: Partial<ListState>) => route + toAddress({ ...state, ...list }, withOpen(search, row)) + hash;
  const open: OpenRow = {
    id,
    href: (row) => inBase(at(row)),
    onOpen: (row) => {
      navigate(at(row));
      from.current = toAddress(state);
    },
    onStep: (row, list) => navigate(at(row, list), { replace: true }),
    onClose: () => {
      // Going back leaves no second entry of the same list behind.
      if (from.current === toAddress(state)) window.history.back();
      else navigate(at(null), { replace: true });
    },
  };
  return [state, onState, open];
}

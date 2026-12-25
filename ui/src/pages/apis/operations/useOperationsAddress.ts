import * as React from "react";

import type { Does, Look, OperationRef } from "@/api/apis/operations";
import { inBase } from "@/lib/inApp";
import { useAhead, wordsKey } from "@/lib/useAhead";
import { useLatest } from "@/lib/useLatest";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

const DOES: readonly string[] = ["read", "change"];

/** What the address says: the search, and the operation that is open. */
export interface OperationsAddress {
  look: Look;
  onLook: (look: Look) => void;
  op: OperationRef | null;
  hrefOf: (op: OperationRef) => string;
  onOpen: (op: OperationRef) => void;
  /** The list without an operation. */
  listHref: string;
  /** Goes to it, with everything in it again when asked. */
  onAll: (whole?: boolean) => void;
}

const WAIT_MS = 300;
const keyOf = (look: Look) => `${look.does}|${wordsKey(look.q)}`;

/**
 * The search and the chosen operation, kept in the address. A search rewrites
 * it; an operation adds a step, so that Back returns to the list.
 */
export function useOperationsAddress(currentPath: string, navigate: Navigate, { op, to }: {
  /** The operation the address names. */
  op: OperationRef | null;
  /** The path and the query of one operation, or of none. */
  to: (op: OperationRef | null, query: URLSearchParams) => string;
}): OperationsAddress {
  const [, search = ""] = /^[^?#]*(\?[^#]*)?/.exec(currentPath) ?? [];
  const query = new URLSearchParams(search);
  const there: Look = { q: query.get("q") ?? "", does: (DOES.includes(query.get("do") ?? "") ? query.get("do") : "") as Does };
  // What is typed shows at once; the address follows when the person pauses.
  const { value: look, set: setLook, sent } = useAhead(there, keyOf);
  const pathOf = (one: OperationRef | null, now: Look) => {
    const next = new URLSearchParams(search);
    const set = (name: string, value: string) => (value ? next.set(name, value) : next.delete(name));
    set("q", now.q.trim());
    set("do", now.does);
    return to(one, next);
  };
  const write = useLatest((now: Look) => {
    sent(now);
    navigate(pathOf(op, now), { replace: true });
  });
  const changed = look.q.trim() !== there.q || look.does !== there.does;
  React.useEffect(() => {
    if (!changed) return;
    const t = setTimeout(() => write.current(look), WAIT_MS);
    return () => clearTimeout(t);
  }, [changed, look, write]);
  return {
    look, op,
    onLook: setLook,
    hrefOf: (one) => inBase(pathOf(one, look)),
    onOpen: (one) => {
      // What was typed a moment ago is written first, so that Back returns to it.
      if (changed) write.current(look);
      navigate(pathOf(one, look));
    },
    listHref: inBase(pathOf(null, look)),
    onAll: (whole) => {
      if (whole) setLook({ q: "", does: "" });
      navigate(pathOf(null, whole ? { q: "", does: "" } : look));
    },
  };
}

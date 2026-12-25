import { useState } from "react";

import { useAuthStore } from "@/stores/auth";

// What was typed and run in the console. It is kept while the portal is open,
// so that a look at Health does not lose it, and nowhere else: SQL can hold
// what nobody should find later.

export interface RanBefore {
  sql: string;
  readOnly: boolean;
  at: string;
}

interface Visit {
  text: string;
  ran: RanBefore[];
}

const MOST = 50;
const visits = new Map<string, Visit>();

const placeOf = (name: string) => `${useAuthStore.getState().user?.email ?? ""}/${name}`;

export function useVisit(name: string) {
  const place = placeOf(name);
  const [visit, setVisit] = useState<Visit>(() => visits.get(place) ?? { text: "", ran: [] });
  const change = (next: (before: Visit) => Visit) => setVisit((before) => {
    const after = next(before);
    visits.set(place, after);
    return after;
  });
  return {
    ...visit,
    setText: (text: string) => change((v) => ({ ...v, text })),
    keep: (sql: string, readOnly: boolean) => change((v) => ({ ...v, ran: [{ sql, readOnly, at: new Date().toISOString() }, ...v.ran.filter((r) => r.sql !== sql)].slice(0, MOST) })),
  };
}

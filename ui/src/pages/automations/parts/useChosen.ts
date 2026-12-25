import { useRef, useState } from "react";

/** The chosen rows, also those of other pages, as the page last saw them. */
export function useChosen<R extends { id: string }>(rows: R[]) {
  const [ids, setIds] = useState<Set<string>>(new Set());
  const seen = useRef(new Map<string, R>());
  rows.forEach((r) => seen.current.set(r.id, r));
  return { ids, onChange: setIds, max: 500, chosen: () => [...ids].flatMap((id) => seen.current.get(id) ?? []) };
}

import { useLayoutEffect, useMemo, useRef, useState } from "react";

import { useIsMobile } from "@/hooks/useIsMobile";
import { findNodes, foldable, groupKey, layOut, type DiagramFacts } from "./diagram";

export const SMALLEST = 0.1;
export const LARGEST = 2;

/** How the drawing should move the next time it is drawn. */
export type Move = { to: "box"; id: string; center?: boolean } | { to: "all" } | { to: "middle"; x: number; y: number };

const FIRST_ROWS = 30;

/** What the reader has chosen, opened, looked for and where the cursor goes. Each
 * thing that can hold the cursor has a name in data-spot. */
export function useDiagram(facts: DiagramFacts, start?: string) {
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set());
  const [chosen, setChosen] = useState<string | null>(start ?? null);
  const [cursor, setCursor] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const [match, setMatch] = useState(0);
  const [zoom, setZoom] = useState(1);
  const [row, setRow] = useState<string | null>(null);
  const [rows, setRows] = useState(FIRST_ROWS);
  const phone = useIsMobile();
  const root = useRef<HTMLElement>(null);
  const focus = useRef<string | null>(null);
  const move = useRef<Move | null>(start ? { to: "box", id: start, center: true } : null);
  const [, redraw] = useState(0);

  const layout = useMemo(() => layOut(facts, opened), [facts, opened]);
  const folds = useMemo(() => foldable(facts.nodes), [facts]);
  const found = useMemo(() => findNodes(facts.nodes, query), [facts, query]);
  const byId = useMemo(() => new Map(facts.nodes.map((n) => [n.id, n])), [facts]);

  // After every change, since what takes the cursor may only now be there.
  useLayoutEffect(() => {
    if (!focus.current) return;
    const spot = root.current?.querySelector<HTMLElement>(`[data-spot="${CSS.escape(focus.current)}"]`);
    focus.current = null;
    spot?.focus({ preventScroll: spot.dataset["spot"]?.startsWith("box:") });
  });

  /** Opens the group a node stands in and brings the node into view. */
  const show = (id: string, center = false) => {
    const node = byId.get(id);
    const key = node && groupKey(node);
    if (key && layout.boxOf.get(id) !== id) setOpened(new Set([...opened, key]));
    setCursor(id);
    move.current = { to: "box", id, center };
  };

  const toMatch = (by: number) => {
    if (found.length === 0) return;
    const next = (Math.min(match, found.length - 1) + by + found.length) % found.length;
    setMatch(next);
    show(found[next]!.id);
  };

  return {
    facts, layout, folds, found, opened, query, zoom, row, rows, root, move,
    cursor,
    /** The chosen node, while it is still there. */
    chosen: chosen === null ? null : (byId.get(chosen) ?? null),
    match: Math.min(match, Math.max(0, found.length - 1)),
    byId,
    focusOn: (spot: string) => { focus.current = spot; },
    allOpen: folds.every((k) => opened.has(k)),

    pick(id: string) {
      setCursor(id);
      setChosen(id === chosen ? null : id);
      if (id === chosen) return;
      move.current = { to: "box", id, center: true };
      // On a phone what is said about it stands under the drawing, out of view.
      if (phone) focus.current = "about";
    },
    letGo() {
      if (chosen !== null) focus.current = `box:${layout.boxOf.get(chosen) ?? chosen}`;
      setChosen(null);
    },
    /** From the panel to one it names. */
    goTo(id: string) {
      show(id, true);
      setChosen(id);
      focus.current = "about";
    },
    moveTo(boxId: string) {
      setCursor(boxId);
      focus.current = `box:${boxId}`;
      move.current = { to: "box", id: boxId };
    },
    openGroup(key: string) {
      const first = facts.nodes.find((n) => groupKey(n) === key)!;
      setOpened(new Set([...opened, key]));
      setCursor(first.id);
      focus.current = `box:${first.id}`;
      move.current = { to: "box", id: first.id };
    },
    closeGroup(key: string) {
      const node = chosen === null ? undefined : byId.get(chosen);
      if (node && groupKey(node) === key) setChosen(null);
      setOpened(new Set([...opened].filter((k) => k !== key)));
      setCursor(`group:${key}`);
      focus.current = `box:group:${key}`;
      move.current = { to: "box", id: `group:${key}` };
    },
    foldAll(open: boolean) {
      setOpened(new Set(open ? folds : []));
      setCursor(null);
    },
    search(text: string) {
      setQuery(text);
      setMatch(0);
      setRows(FIRST_ROWS);
      const first = findNodes(facts.nodes, text)[0];
      // One letter is in most names, so it opens nothing yet.
      if (first && text.trim().length > 1) show(first.id);
    },
    toMatch,
    zoomTo(next: number, middle?: { x: number; y: number }) {
      if (middle) move.current = { to: "middle", ...middle };
      setZoom(next);
    },
    /** The size at which all of it is in view. */
    showAll() {
      move.current = { to: "all" };
      redraw((n) => n + 1);
    },
    /** To a row of the table, whatever was looked for. */
    toRow(id: string) {
      setQuery("");
      setRow(id);
      setRows((r) => Math.max(r, facts.nodes.findIndex((n) => n.id === id) + 5));
      focus.current = `row:${id}`;
    },
    moreRows(shown: readonly { id: string }[]) {
      if (shown[rows]) focus.current = `row:${shown[rows].id}`;
      setRows(rows + 50);
    },
    /** What was looked at in the table is in view in the drawing. */
    toDrawing() {
      const id = row ?? chosen;
      if (id && byId.has(id)) show(id);
    },
  };
}

export type DiagramState = ReturnType<typeof useDiagram>;

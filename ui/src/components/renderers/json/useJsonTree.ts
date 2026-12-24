import { useCallback, useMemo, useRef, useState } from "react";
import { allContainerPaths, ancestorPaths, defaultCollapsed, flattenJson, searchNodes, visibleNodes, type JsonNode, type JsonValue } from "./model";

export interface JsonTreeState {
  /** Every name and value of the document. */
  nodes: JsonNode[];
  truncated: boolean;
  /** The rows to draw. */
  visible: JsonNode[];
  collapsed: ReadonlySet<string>;
  toggle: (path: string) => void;
  openAll: () => void;
  closeAll: () => void;
  selected: string;
  select: (path: string) => void;
  query: string;
  look: (query: string) => void;
  matches: ReadonlySet<string>;
  matchCount: number;
  /** The match the reader is at, counted from 0. */
  at: number;
  current?: string;
  step: (by: 1 | -1) => void;
  /** Changes when a row is to be brought into view. */
  moved: number;
}

/** The outline of a document: what is open, what is chosen, and what is looked for. */
export function useJsonTree(data: JsonValue): JsonTreeState {
  const { nodes, truncated } = useMemo(() => flattenJson(data), [data]);
  // What the reader did belongs to this document, not to the next one.
  const fresh = { nodes, collapsed: defaultCollapsed(nodes), selected: "$", at: 0 };
  const [kept, setKept] = useState(fresh);
  const state = kept.nodes === nodes ? kept : fresh;
  const [query, setQuery] = useState("");
  const [moved, setMoved] = useState(0);
  const change = (part: Partial<Omit<typeof fresh, "nodes">>) => setKept({ ...state, ...part });

  const matches = useMemo(() => searchNodes(nodes, query).map((m) => m.path), [nodes, query]);
  const matchSet = useMemo(() => new Set(matches), [matches]);
  // The document itself has no name to show, so its row is left out.
  const visible = useMemo(() => {
    const all = visibleNodes(nodes, state.collapsed);
    return all[0]?.container ? all.slice(1) : all;
  }, [nodes, state.collapsed]);

  /** Goes to a match, and opens what it is inside of. */
  const goTo = (paths: string[], at: number) => {
    const path = paths[at];
    if (path === undefined) return change({ at: 0 });
    const collapsed = new Set(state.collapsed);
    for (const a of ancestorPaths(nodes, path)) collapsed.delete(a);
    change({ at, selected: path, collapsed });
    setMoved((n) => n + 1);
  };

  return {
    nodes, truncated, visible, query, moved,
    collapsed: state.collapsed,
    selected: state.selected,
    at: state.at,
    matches: matchSet,
    matchCount: matches.length,
    current: matches[state.at],
    toggle: (path) => {
      const collapsed = new Set(state.collapsed);
      if (!collapsed.delete(path)) collapsed.add(path);
      change({ collapsed, selected: path });
    },
    openAll: () => change({ collapsed: new Set() }),
    closeAll: () => {
      const collapsed = allContainerPaths(nodes);
      collapsed.delete("$");
      change({ collapsed });
    },
    select: (path) => change({ selected: path }),
    look: (next) => {
      setQuery(next);
      goTo(searchNodes(nodes, next).map((m) => m.path), 0);
    },
    step: (by) => {
      if (matches.length) goTo(matches, (state.at + by + matches.length) % matches.length);
    },
  };
}

/** The arrow keys in an outline: up and down go by row, right opens, left closes or goes out. */
export function useTreeKeys(tree: JsonTreeState, show: (index: number) => void) {
  const latest = useRef(tree);
  latest.current = tree;
  return useCallback((e: React.KeyboardEvent) => {
    if (e.target !== e.currentTarget || e.metaKey || e.ctrlKey || e.altKey) return;
    const t = latest.current;
    const i = t.visible.findIndex((n) => n.path === t.selected);
    const node = t.visible[i];
    const go = (to: number) => {
      const next = t.visible[Math.max(0, Math.min(t.visible.length - 1, to))];
      if (!next) return;
      t.select(next.path);
      show(t.visible.indexOf(next));
    };
    const closed = node?.container && t.collapsed.has(node.path);
    const keys: Record<string, () => void> = {
      ArrowDown: () => go(i + 1),
      ArrowUp: () => go(i - 1),
      Home: () => go(0),
      End: () => go(t.visible.length - 1),
      ArrowRight: () => (closed ? t.toggle(node.path) : go(i + 1)),
      ArrowLeft: () => {
        if (node?.container && !closed) t.toggle(node.path);
        else go(t.visible.findIndex((n) => n.path === node?.parentPath));
      },
      Enter: () => { if (node?.container) t.toggle(node.path); },
      " ": () => { if (node?.container) t.toggle(node.path); },
    };
    const act = keys[e.key];
    if (!act) return;
    e.preventDefault();
    act();
  }, [show]);
}

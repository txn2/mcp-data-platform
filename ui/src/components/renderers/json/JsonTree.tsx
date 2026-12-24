import { useEffect, useRef } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { ChevronDown, ChevronRight } from "lucide-react";
import { Marked } from "@/components/ui/document-parts";
import { useIsMobile } from "@/hooks/useIsMobile";
import { placesIn } from "@/lib/documentFind";
import { cn } from "@/lib/utils";
import { containerSummary, shownKey, type JsonNode } from "./model";
import type { JsonTreeState } from "./useJsonTree";

/** Fixed, so that a row's place is known without drawing the ones before it. */
const ROW = 22;
/** As high as a finger needs. */
const ROW_ON_PHONE = 44;
const INDENT = 14;

export const rowId = (treeId: string, index: number): string => `${treeId}-${index}`;

/**
 * The rows of a JSON document. Only the ones in view are in the page, so a
 * document of several megabytes stays quick. The box around them scrolls and
 * has the keys.
 */
export function JsonTree({ id, tree, box, onScroller }: {
  id: string;
  tree: JsonTreeState;
  box: React.RefObject<HTMLDivElement | null>;
  /** Takes the function that brings a row into view. */
  onScroller: (show: (index: number) => void) => void;
}) {
  const height = useIsMobile() ? ROW_ON_PHONE : ROW;
  const rows = useVirtualizer({
    count: tree.visible.length,
    getScrollElement: () => box.current,
    estimateSize: () => height,
    overscan: 24,
  });
  useEffect(() => rows.measure(), [rows, height]);
  useEffect(() => onScroller((i) => rows.scrollToIndex(i, { align: "auto" })), [rows, onScroller]);

  const { moved, current, visible } = tree;
  // A row that opens or closes later does not move the reader.
  const went = useRef(0);
  useEffect(() => {
    if (went.current === moved || !current) return;
    went.current = moved;
    const i = visible.findIndex((n) => n.path === current);
    if (i >= 0) rows.scrollToIndex(i, { align: "center" });
  }, [moved, current, visible, rows]);

  return (
    <div role="presentation" className="relative w-full font-mono text-code" style={{ height: rows.getTotalSize() }}>
      {rows.getVirtualItems().map((item) => {
        const node = visible[item.index];
        if (!node) return null;
        return (
          <div key={node.path} role="presentation" className="absolute top-0 left-0 w-full" style={{ height, transform: `translateY(${item.start}px)` }}>
            <JsonRow
              id={rowId(id, item.index)}
              node={node}
              closed={tree.collapsed.has(node.path)}
              chosen={tree.selected === node.path}
              here={current === node.path}
              query={tree.matches.has(node.path) ? tree.query.trim() : ""}
              onPress={() => (node.container ? tree.toggle(node.path) : tree.select(node.path))}
            />
          </div>
        );
      })}
    </div>
  );
}

function JsonRow({ id, node, closed, chosen, here, query, onPress }: {
  id: string;
  node: JsonNode;
  closed: boolean;
  chosen: boolean;
  /** The match the reader is at. */
  here: boolean;
  query: string;
  onPress: () => void;
}) {
  const Arrow = closed ? ChevronRight : ChevronDown;
  return (
    <div
      id={id}
      role="treeitem"
      aria-level={Math.max(1, node.depth)}
      aria-expanded={node.container ? !closed : undefined}
      aria-selected={chosen}
      className={cn("flex h-full w-max min-w-full cursor-pointer items-center gap-1 pr-3 whitespace-nowrap hover:bg-accent", chosen && "bg-selected", here && "bg-warn-surface")}
      style={{ paddingLeft: 10 + Math.max(0, node.depth - 1) * INDENT }}
      onClick={onPress}
    >
      <span aria-hidden className="grid size-4 shrink-0 place-items-center">{node.container && <Arrow className="size-3.5 text-muted-foreground" />}</span>
      {node.depth > 0 && <span className="shrink-0 font-semibold text-link"><Found text={shownKey(node)} query={node.inList ? "" : query} here={here} /></span>}
      {node.container ? <span className="text-muted-foreground">{containerSummary(node)}</span> : <Value node={node} query={query} here={here} />}
    </div>
  );
}

function Value({ node, query, here }: { node: JsonNode; query: string; here: boolean }) {
  if (node.type === "null") return <span className="text-muted-foreground">empty</span>;
  const text = <Found text={String(node.value)} query={query} here={here} />;
  return node.type === "string" ? <span className="text-ok">“{text}”</span> : <span>{text}</span>;
}

function Found({ text, query, here }: { text: string; query: string; here: boolean }) {
  const places = placesIn(text, query);
  return <Marked text={text} places={places} at={here ? places[0]?.from : undefined} />;
}

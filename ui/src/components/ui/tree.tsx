import * as React from "react";
import { ArrowRight, ChevronDown, ChevronRight, Plus } from "lucide-react";

import { useIsMobile } from "@/hooks/useIsMobile";
import { useFocusAfter } from "@/lib/boardFocus";
import { beside, useDrag, type Drag, type Landing } from "@/lib/boardDrag";
import { byToast, useMoves, type Move, type Moves, type MoveWords, type Notify } from "@/lib/boardMoves";
import { countAt, inside, type Placed } from "@/lib/boardOrder";
import { altPlace, canStandIn, hits, pathOf, rowsOf, type TreeNode, type TreeRow } from "@/lib/treeOrder";
import { cn } from "@/lib/utils";
import { ActionMenu, type Action } from "./action-menu";
import { itemLook, Refused, Said, Saving, stepActions } from "./board-parts";
import { Button, IconButton } from "./button";
import { Marked } from "./picker-item";
import { TreeFound, TreeLevel } from "./tree-level";
import { TreeMove, TreeSearch, type TreeNoun } from "./tree-move";

export interface TreeProps {
  /** What the tree is: "Pages". */
  label: string;
  /** In order, each naming the one above it in `in`, or "" at the top. */
  nodes: TreeNode[];
  current?: string;
  noun?: TreeNoun;
  onOpen: (id: string) => void;
  /** Saves a move. As for a board, it resolves once `nodes` holds the new order, and rejects with the reason. */
  onMove?: (move: Move) => Promise<unknown>;
  /** Makes a new one under another, or at the top when `where` is "". */
  onAdd?: (where: string) => void;
  /** Where a finished move is said, with Undo. The portal's own message when left out. */
  notify?: Notify;
  /** The one that always stands first and stays where it is, and why. */
  first?: { id: string; reason: string };
  /** What else can be done with one, before and after what moves it. */
  more?: (id: string) => { actions?: Action[]; destructive?: Action[] };
  /** It stands in a card of the page, which has a search of its own. */
  bare?: boolean;
  /** Every level starts open, for a tree that is short enough to be seen as a whole. */
  unfolded?: boolean;
}

export interface TreeShared {
  moves: Moves<TreeNode>;
  noun: TreeNoun;
  current?: string;
  onOpen: (id: string) => void;
  canMove: boolean;
  /** It cannot be dragged or moved with the keys. */
  stays: (id: string) => boolean;
  menu: (node: TreeNode, stop?: number) => React.ReactNode;
  /** Takes the reason off, and the cursor back to the name. */
  settle: (id: string) => void;
}

const PAGES: TreeNoun = { one: "page", many: "pages" };
/** A search field is worth its room from here on. */
const SEARCH_FROM = 9;
const DRAWN = 400;

const wordsIn = (nodes: TreeNode[]): MoveWords => ({
  at: (items: Placed[], id) => {
    const above = nodes.find((x) => x.id === items.find((y) => y.id === id)?.in);
    return `${above ? `under ${above.title}` : "at the top"}, ${countAt(items, id)}`;
  },
  moved: "Now",
  is: "is",
  back: () => "It went back.",
});

/** On the middle of a row it goes under it. Near an edge it goes beside it, and an open one has only its first page below it. */
function landingOn(e: React.DragEvent<HTMLElement>, nodes: TreeNode[], dragged: string, { node, open }: TreeRow<TreeNode>): Landing | null {
  if (dragged === node.id) return null;
  const r = e.currentTarget.getBoundingClientRect();
  const y = (e.clientY - r.top) / r.height;
  const below = y > 0.75 && !open;
  const to: Landing = y > 0.3 && !below ? { in: node.id, mark: { id: node.id, side: "into" } } : beside(nodes, dragged, node.id, below);
  return canStandIn(nodes, dragged, to.in) ? to : null;
}

interface RowProps {
  row: TreeRow<TreeNode>;
  tree: TreeShared;
  drag: Drag;
  text: string;
  /** The one row that Tab stops at. */
  stop: boolean;
  onFold: () => void;
}

/** For the mouse only: the keys fold with the arrows, and the row says whether it is open. */
function Fold({ has, open, onFold }: { has: boolean; open: boolean; onFold: () => void }) {
  const Icon = open ? ChevronDown : ChevronRight;
  return <span aria-hidden className="grid w-5 shrink-0 cursor-pointer place-items-center self-stretch text-muted-foreground" onClick={onFold}>{has && <Icon className="size-3.5" />}</span>;
}

/** The description is shown only when it is why the page was found. */
function Name({ node, text }: { node: TreeNode; text: string }) {
  const byDescription = text !== "" && !hits({ ...node, description: "" }, text);
  return (
    <>
      <span className="line-clamp-3 wrap-anywhere"><Marked text={node.title} typed={text} /></span>
      {byDescription && <span className="block text-xs font-normal text-muted-foreground"><Marked text={node.description ?? ""} typed={text} starts /></span>}
    </>
  );
}

const NotMoved = ({ id, tree: { moves, settle } }: { id: string; tree: TreeShared }) => moves.refused[id] && <div role="row"><div role="gridcell"><Refused item={id} refusal={moves.refused[id]} onOk={() => settle(id)} /></div></div>;

function Row({ row, tree, drag, text, stop, onFold }: RowProps) {
  const { node, depth, has, open } = row;
  const { id, title } = node;
  const { moves, current } = tree;
  const siblings = inside(moves.items, node.in);
  const isCurrent = id === current;
  const drags = tree.canMove && !tree.stays(id);
  return (
    <>
      <div
        role="row"
        aria-level={depth + 1}
        aria-setsize={siblings.length}
        aria-posinset={siblings.indexOf(node) + 1}
        aria-expanded={has ? open : undefined}
        data-item={id}
        {...(drags && drag.source(id))}
        {...drag.target((e, dragged) => landingOn(e, moves.items, dragged, row))}
        className={cn("flex min-h-control items-center rounded-sm hover:bg-accent", isCurrent && "bg-selected hover:bg-selected", itemLook(id, moves, drag))}
        style={{ paddingLeft: `calc(${depth} * 0.875rem)` }}
      >
        <div role="gridcell" className="flex min-w-0 flex-1 items-center self-stretch">
          <Fold has={has} open={open} onFold={onFold} />
          <button
            type="button"
            data-focus={`open-${id}`}
            data-node={id}
            tabIndex={stop ? 0 : -1}
            aria-current={isCurrent ? "page" : undefined}
            title={title}
            className="min-w-0 flex-1 cursor-pointer rounded-sm px-1 py-1 text-left outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring aria-[current]:font-semibold"
            onClick={() => tree.onOpen(id)}
          >
            <Name node={node} text={text} />
          </button>
        </div>
        {tree.canMove && <div role="gridcell">{moves.isSaving(id) ? <Saving /> : tree.menu(node, stop ? 0 : -1)}</div>}
      </div>
      <NotMoved id={id} tree={tree} />
    </>
  );
}

/** Arrows go through the rows and open and close them. Null when the key is not one of them. */
function goTo(key: string, rows: TreeRow<TreeNode>[], i: number, fold: (open: boolean) => void): string | undefined | null {
  const row = rows[i]!;
  const ways: Record<string, () => string | undefined> = {
    ArrowDown: () => rows[i + 1]?.node.id,
    ArrowUp: () => rows[i - 1]?.node.id,
    Home: () => rows[0]?.node.id,
    End: () => rows[rows.length - 1]?.node.id,
    ArrowRight: () => {
      if (row.has && !row.open) fold(true);
      return row.open ? rows[i + 1]?.node.id : undefined;
    },
    ArrowLeft: () => {
      if (row.open) fold(false);
      return row.open ? undefined : row.node.in;
    },
  };
  const way = ways[key];
  return way ? way() : null;
}

/** What is said when Alt with an arrow leads nowhere. */
const ENDS: Record<string, string> = { ArrowUp: "It is the first", ArrowDown: "It is the last", ArrowLeft: "It is at the top", ArrowRight: "Nothing stands above it to go under" };

/** The whole tree, for a window wide enough for its levels. */
function Rows({ label, tree, drag, text, open, onFold }: { label: string; tree: TreeShared; drag: Drag; text: string; open: ReadonlySet<string>; onFold: (id: string, open: boolean) => void }) {
  const { moves, current } = tree;
  const [at, setAt] = React.useState("");
  const [limit, setLimit] = React.useState(DRAWN);
  const all = rowsOf(moves.items, open, text);
  const rows = all.slice(0, limit);
  const stop = [at, moves.last, current, rows[0]?.node.id].find((id) => rows.some((r) => r.node.id === id));

  const grid = React.useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(grid);
  const moveBy = (e: React.KeyboardEvent, id: string) => {
    if (!(e.key in ENDS) || text || !tree.canMove || tree.stays(id)) return;
    e.preventDefault();
    const to = altPlace(moves.items, id, e.key);
    if (to) void moves.move(id, to, `open-${id}`);
    else moves.say(ENDS[e.key]!);
  };
  const walk = (e: React.KeyboardEvent, id: string) => {
    const next = goTo(e.key, rows, rows.findIndex((r) => r.node.id === id), (isOpen) => !text && onFold(id, isOpen));
    if (next === null) return;
    e.preventDefault();
    if (next) grid.current?.querySelector<HTMLElement>(`[data-node="${CSS.escape(next)}"]`)?.focus();
  };
  const keys = (e: React.KeyboardEvent) => {
    // The menu of a row has keys of its own.
    const id = (e.target as HTMLElement).dataset["node"];
    if (id !== undefined) (e.altKey ? moveBy : walk)(e, id);
  };
  return (
    <>
      <div
        ref={grid}
        role="treegrid"
        aria-label={label}
        className="max-h-[70vh] overflow-auto p-0.5"
        onKeyDown={keys}
        onFocus={(e) => setAt(e.target.closest<HTMLElement>("[data-item]")?.dataset["item"] ?? at)}
      >
        {rows.map((row) => (
          <Row key={row.node.id} row={row} tree={tree} drag={drag} text={text} stop={row.node.id === stop} onFold={() => row.has && !text && onFold(row.node.id, !row.open)} />
        ))}
      </div>
      {all.length > limit && <Button variant="link" className="justify-self-start px-1" onClick={() => { setLimit(limit + DRAWN); focus(`open-${all[limit]!.node.id}`); }}>Show more. {(all.length - limit).toLocaleString("en-US")} are left</Button>}
    </>
  );
}

/** What is unfolded, and on a phone the level that is shown. */
function useOpen(nodes: TreeNode[], current?: string, unfolded = false) {
  const [open, setOpen] = React.useState<ReadonlySet<string>>(() => new Set(unfolded ? nodes.map((x) => x.in) : []));
  const [level, setLevel] = React.useState("");
  const [seen, setSeen] = React.useState<string>();
  const reveal = (where: string) => {
    setLevel(where);
    setOpen((all) => new Set([...all, where, ...pathOf(nodes, where).map((x) => x.id)]));
  };
  // What is current is always in view, also when the page changes it.
  const now = current === seen ? undefined : nodes.find((x) => x.id === current);
  if (now) {
    setSeen(now.id);
    reveal(now.in);
  }
  const fold = (id: string, isOpen: boolean) => setOpen(isOpen ? new Set([...open, id]) : new Set([...open].filter((x) => x !== id)));
  return { open, level, setLevel, reveal, fold };
}

/** Refuses a move above the one that always stands first. */
const belowFirst = (onMove: NonNullable<TreeProps["onMove"]>, first: TreeProps["first"]) => (move: Move) => (first && move.to.before === first.id ? Promise.reject(new Error(first.reason)) : onMove(move));

/** Things that stand under other things, for people who know roughly where to look. */
export function Tree({ label, nodes, current, noun = PAGES, onOpen, onMove, onAdd, notify = byToast, first, more, bare = false, unfolded }: TreeProps) {
  const phone = useIsMobile();
  const box = React.useRef<HTMLDivElement>(null);
  const { open, level, setLevel, reveal, fold } = useOpen(nodes, current, unfolded);
  const [text, setText] = React.useState("");
  const [moving, setMoving] = React.useState<TreeNode | null>(null);

  const searches = !bare && nodes.length >= SEARCH_FROM;
  const moves = useMoves<TreeNode>({
    box, notify,
    onMove: onMove && belowFirst(onMove, first),
    items: nodes,
    nameOf: (id) => nodes.find((x) => x.id === id)?.title ?? "",
    words: wordsIn(nodes),
    onReveal: reveal,
  });
  const drag = useDrag((id, to) => void moves.move(id, to, `open-${id}`));
  const tree: TreeShared = {
    moves, noun, current, onOpen,
    settle: (id) => { moves.dismiss(id); moves.focus(`open-${id}`); },
    canMove: onMove !== undefined,
    stays: (id) => id === first?.id,
    menu: (node, stop) => onMove && (
      <RowMenu node={node} stop={stop} noun={noun} moves={moves} first={first} more={more?.(node.id)} onAdd={onAdd} onChoose={() => setMoving(node)} />
    ),
  };
  return (
    <div ref={box} role="navigation" aria-label={label} className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-2", !bare && "rounded-lg border bg-card p-2.5")}>
      <Said said={moves.said} />
      <Head label={label} count={nodes.length} noun={noun} onAdd={onAdd} />
      {searches && <Found nodes={nodes} noun={noun} text={text} onText={setText} />}
      {phone
        ? <Phone tree={tree} text={text} level={level} onLevel={(to, focus) => { setLevel(to); moves.focus(focus); }} />
        : <Rows label={label} tree={tree} drag={drag} text={text} open={open} onFold={fold} />}
      {moving && <TreeMove nodes={nodes} node={moving} noun={noun} onClose={() => setMoving(null)} onMove={(where) => { setMoving(null); void moves.move(moving.id, { in: where }, `open-${moving.id}`); }} />}
    </div>
  );
}

function Head({ label, count, noun, onAdd }: { label: string; count: number; noun: TreeNoun; onAdd?: (where: string) => void }) {
  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-base font-semibold">{label} <span className="text-sm font-normal text-muted-foreground">{count.toLocaleString("en-US")}</span></h3>
        {onAdd && <IconButton label={`Add a ${noun.one}`} onClick={() => onAdd("")}><Plus aria-hidden /></IconButton>}
      </div>
      {count === 0 && <p className="text-muted-foreground">No {noun.many} yet.{onAdd && " Add the first one."}</p>}
    </>
  );
}

function Found({ nodes, noun, text, onText }: { nodes: TreeNode[]; noun: TreeNoun; text: string; onText: (text: string) => void }) {
  const n = text.trim() ? nodes.filter((x) => hits(x, text)).length : 0;
  return (
    <>
      <TreeSearch noun={noun} value={text} onChange={onText} />
      {text.trim() && <p role="status" className="text-xs text-muted-foreground">{n ? `${n} ${n === 1 ? noun.one : noun.many}` : `No ${noun.one} has that in its name or description.`}</p>}
    </>
  );
}

function Phone({ tree, text, level, onLevel }: { tree: TreeShared; text: string; level: string; onLevel: (level: string, focus: string) => void }) {
  const nodes = tree.moves.items;
  if (!nodes.length) return null;
  if (!text.trim()) return <TreeLevel tree={tree} level={level} onLevel={onLevel} />;
  const found = nodes.filter((x) => hits(x, text)).map((node) => ({ node, depth: 0, has: false, open: false }));
  return <TreeFound tree={tree} rows={found} text={text} />;
}

interface RowMenuProps extends Pick<TreeProps, "first" | "onAdd"> {
  node: TreeNode;
  /** -1 where Tab reaches only the menu of the row it is on. */
  stop?: number;
  noun: TreeNoun;
  moves: Moves<TreeNode>;
  more?: ReturnType<NonNullable<TreeProps["more"]>>;
  onChoose: () => void;
}

function RowMenu({ node: { id, title }, noun, moves, stop, first, more = {}, onAdd, onChoose }: RowMenuProps) {
  // Nothing goes above the one that always stands first.
  const others = first ? moves.items.filter((x) => x.id !== first.id) : moves.items;
  const move: Action[] = id === first?.id ? [] : [
    { id: "to", label: "Move to…", icon: ArrowRight, onSelect: onChoose },
    ...stepActions(others, id, (to) => void moves.move(id, to, `open-${id}`), ["up", "down"]),
  ];
  const add: Action[] = onAdd ? [{ id: "add", label: `Add a ${noun.one} under it`, icon: Plus, onSelect: () => onAdd(id) }] : [];
  return (
    <ActionMenu
      tabIndex={stop}
      label={more.actions || more.destructive ? `More for ${title}` : `Move ${title}, or add under it`}
      groups={[more.actions ?? [], move, add].filter((g) => g.length > 0)}
      destructive={more.destructive}
    />
  );
}

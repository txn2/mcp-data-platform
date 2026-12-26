import * as React from "react";
import { ArrowRight, ChevronDown, ChevronRight, Pencil, Plus, Trash2, X, type LucideIcon } from "lucide-react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { useIsMobile } from "@/hooks/useIsMobile";
import { landingBy, landingIn, useDrag, type Drag } from "@/lib/boardDrag";
import { byToast, quoted, useMoves, wordsFor, type Move, type Moves, type Notify } from "@/lib/boardMoves";
import { countAt, inside, keyPlace, type Place, type Placed } from "@/lib/boardOrder";
import { nameInTitle } from "@/lib/question";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { ActionMenu } from "./action-menu";
import { columnActions, Grip, itemLook, OpenName, Refused, Said, Saving, stepActions, useShown } from "./board-parts";
import { SectionEdit, type SectionText } from "./board-section-edit";
import { Button } from "./button";
import { PickOneField } from "./picker";
import { Sheet } from "./sheet";

export interface SectionItem extends Placed {
  title: string;
  /** What kind of thing it is, such as "Knowledge page". */
  kind: string;
  icon: LucideIcon;
  /** Drawn in place of the icon, such as a small picture of it. */
  picture?: React.ReactNode;
  /** It is gone, or closed to the reader: its name does not open it. */
  closed?: boolean;
}

export interface SectionInfo {
  id: string;
  title: string;
  description?: string;
  /** Drawn above its items in place of the description, such as the fields that change it. */
  body?: React.ReactNode;
}

/** What someone who may change the order can do. Each one resolves once the
 * page has the new state, and rejects with an Error that says why not. */
export interface SectionChanges {
  onMove: (move: Move) => Promise<unknown>;
  onMoveSection: (move: Move) => Promise<unknown>;
  /** Opens the list of what can be added. */
  onAdd: (section: string) => void;
  /** Resolves with what puts it back, when it can be put back. */
  onTakeOut: (id: string) => Promise<(() => void) | void>;
  /** What is added, on the button: "Add assets". */
  addWord?: string;
  /** Asks for the name and description of a section. A new one when `id` is left out. */
  onSaveSection?: (text: SectionText, id?: string) => Promise<unknown>;
  /**
   * For a page where nothing is saved yet: a section is added at once, below
   * `after` or at the end, and one is removed without a question, because Undo
   * brings it back. Answers the id of the new one.
   */
  onAddSection?: (after?: string) => string;
  /** The most sections, and the most items in one. */
  most?: { sections: number; items: number };
  onRemoveSection: (id: string) => Promise<(() => void) | void>;
}

export interface SectionsProps {
  sections: SectionInfo[];
  /** In order. An item names its section in `in`. */
  items: SectionItem[];
  onOpen: (id: string) => void;
  /** Where a finished move is said, with Undo. The portal's own message when left out. */
  notify?: Notify;
  /** Left out for someone who can only read. */
  changes?: SectionChanges;
  /** Names the whole, with the number of sections, and closes or opens them all. */
  heading?: string;
  /** What the items are taken out of, such as "the collection". */
  whole?: string;
}

interface Shared {
  moves: Moves<SectionItem>;
  drag: Drag;
  sections: SectionInfo[];
  canMove: boolean;
  phone: boolean;
  onOpen: (id: string) => void;
  onTakeOut: (id: string) => void;
  whole: string;
  leaving: string[];
  fullOf: (section: string) => string | undefined;
  /** Asks where to, where there are too many sections for a menu. */
  onWhere: (id: string) => void;
}

/** More other sections than this are chosen from a list and not from the menu. */
const IN_MENU = 6;

function ItemMenu({ item, moves, sections, fullOf, onWhere, onTakeOut, whole }: Shared & { item: SectionItem }) {
  const { id } = item;
  const move = (to: Place) => void moves.move(id, to, `open-${id}`);
  return (
    <ActionMenu
      label={`Move or remove ${item.title}`}
      groups={[
        sections.length > IN_MENU + 1
          ? [{ id: "where", label: "Move to another section…", icon: ArrowRight, onSelect: () => onWhere(id) }]
          : columnActions(sections.map((s) => ({ ...s, lock: fullOf(s.id) })), item.in, move),
        stepActions(moves.items, id, move),
        [{ id: "out", label: `Remove from ${whole}`, icon: X, onSelect: () => onTakeOut(id) }],
      ]}
    />
  );
}

function ItemGrip({ item: { id, title }, moves, sections }: Shared & { item: SectionItem }) {
  return (
    <Grip
      name={title}
      item={id}
      held={moves.held === id}
      onPick={(back) => moves.pick(id, back)}
      onArrow={(key, back) => moves.step(keyPlace(moves.items, sections.map((s) => s.id), id, key), back)}
      onPutBack={moves.putBack}
    />
  );
}

function Item({ item, ...shared }: Shared & { item: SectionItem }) {
  const { moves, drag, canMove, phone, onOpen, leaving } = shared;
  const { id, icon: Icon } = item;
  const saving = moves.isSaving(id) || leaving.includes(id);
  const dragged = canMove && !phone;
  return (
    <li
      data-item={id}
      {...(dragged && drag.source(id))}
      className={cn("flex items-center gap-2 border-t py-1.5 first:border-t-0", itemLook(id, moves, drag))}
    >
      {dragged && <ItemGrip item={item} {...shared} />}
      {item.picture ?? <Icon className="size-4 shrink-0 text-soft-foreground" aria-hidden />}
      <div className="min-w-0 flex-1">
        {item.closed ? <span className="font-medium">{item.title}</span> : <OpenName item={id} name={item.title} onOpen={onOpen} />}
        <div className="text-xs text-muted-foreground">{item.kind}</div>
        <Refused item={id} refusal={moves.refused[id]} onOk={() => { moves.dismiss(id); moves.focus(`open-${id}`); }} />
      </div>
      {saving && <Saving />}
      {canMove && !saving && <ItemMenu item={item} {...shared} />}
    </li>
  );
}

interface HeadProps {
  section: SectionInfo;
  count: number;
  open: boolean;
  onFold: () => void;
  order: Moves<Placed>;
  drag: Drag;
  phone: boolean;
  onAdd?: () => void;
  addWord?: string;
  /** Why nothing more can be added to it. */
  full?: string;
  onEdit?: () => void;
  onAddBelow?: () => void;
  /** Why there can be no more sections. */
  noMore?: string;
  onRemove: () => void;
}

/** What can be done with a section. */
function HeadActions({ section: { id, title }, order, onAdd, addWord = "Add", full, onEdit, onAddBelow, noMore, onRemove }: HeadProps) {
  return (
    <div className="flex shrink-0 items-center gap-1">
      <Button type="button" variant="ghost" data-focus={`add-${id}`} aria-label={`${addWord} to ${title}`} reason={full} onClick={onAdd}><Plus aria-hidden />{addWord}</Button>
      <ActionMenu
        label={`More actions for section ${title}`}
        groups={[
          onEdit ? [{ id: "edit", label: "Edit name and description…", icon: Pencil, onSelect: onEdit }] : [],
          stepActions(order.items, id, (to) => void order.move(id, to, `fold-${id}`), ["up", "down"]),
          onAddBelow ? [{ id: "below", label: "Add section below", icon: Plus, reason: noMore, onSelect: onAddBelow }] : [],
        ]}
        destructive={[{ id: "remove", label: onEdit ? "Remove section…" : "Remove section", icon: Trash2, onSelect: onRemove }]}
      />
    </div>
  );
}

function Head(props: HeadProps) {
  const { section, count, open, onFold, order, drag, phone, onAdd } = props;
  const { id, title } = section;
  const Fold = open ? ChevronDown : ChevronRight;
  const movable = onAdd && !phone;
  return (
    <div className="flex items-center justify-between gap-2" {...(movable && drag.source(id))}>
      {movable && (
        <Grip
          name={`the section ${title}`}
          item={id}
          held={order.held === id}
          onPick={(back) => order.pick(id, back)}
          onArrow={(key, back) => order.step(keyPlace(order.items, [""], id, key), back)}
          onPutBack={order.putBack}
        />
      )}
      <h3 className="min-w-0 flex-1">
        <button type="button" data-focus={`fold-${id}`} aria-expanded={open} className="flex min-h-control w-full cursor-pointer items-center gap-1.5 rounded-sm text-left text-base font-semibold outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring" onClick={onFold}>
          <Fold className="size-4 shrink-0" aria-hidden />
          <span className="min-w-0 wrap-anywhere">{title} <span className="text-sm font-normal text-muted-foreground">{count.toLocaleString("en-US")}</span></span>
        </button>
      </h3>
      {order.isSaving(id) && <Saving />}
      {onAdd && !order.isSaving(id) && <HeadActions {...props} />}
    </div>
  );
}

const whatGoes = (count: number, whole: string) => {
  if (count === 0) return "The section is empty.";
  return count === 1 ? `Its item is also removed from ${whole}. The item itself is not deleted.` : `Its ${count} items are also removed from ${whole}. The items themselves are not deleted.`;
};

/** The order of the sections themselves: the same moves, in one column. */
function useSectionOrder(box: React.RefObject<HTMLElement | null>, sections: SectionInfo[], notify: Notify, changes?: SectionChanges) {
  return useMoves<Placed>({
    box,
    items: sections.map((s) => ({ id: s.id, in: "" })),
    nameOf: (id) => sections.find((s) => s.id === id)?.title ?? "",
    words: { at: (items, id) => `section ${countAt(items, id)}`, moved: "Now", is: "is now", back: () => "The move was undone." },
    notify,
    onMove: changes?.onMoveSection,
  });
}

type Asked = { kind: "add" } | { kind: "edit" | "remove"; section: SectionInfo } | { kind: "where"; item: SectionItem } | null;

/** Why a section can take no more, and why there can be no more sections. */
function limitsOf(most: SectionChanges["most"], items: SectionItem[], sections: number) {
  if (!most) return { fullOf: () => undefined, noMore: undefined };
  return {
    fullOf: (section: string) => (inside(items, section).length >= most.items ? `The limit of ${sayCount(most.items)} items is reached.` : undefined),
    noMore: sections >= most.sections ? `The limit is ${sayCount(most.sections)} sections.` : undefined,
  };
}

/** The name of the whole, how many sections it has, and one button that closes or opens them all. */
function Whole({ heading, sections, most, folded, onFolded }: { heading: string; sections: SectionInfo[]; most?: number; folded: string[]; onFolded: (ids: string[]) => void }) {
  const all = sections.length > 0 && sections.every((s) => folded.includes(s.id));
  const count = most && sections.length > most * 0.8 ? `${sayCount(sections.length)} of ${sayCount(most)}` : sayCount(sections.length);
  return (
    <div className="flex items-center justify-between gap-2">
      <h2 className="text-base font-semibold">{heading} {sections.length > 0 && <span className="font-normal text-muted-foreground">{count}</span>}</h2>
      {sections.length > 1 && <Button type="button" variant="ghost" onClick={() => onFolded(all ? [] : sections.map((s) => s.id))}>{all ? "Expand all" : "Collapse all"}</Button>}
    </div>
  );
}

/** What the head of a section can do, where its order may be changed. */
const headChanges = (section: SectionInfo, changes: SectionChanges | undefined, { add, remove, ask }: { add: (after: string) => void; remove: (section: SectionInfo) => void; ask: (asked: Asked) => void }) => ({
  onAdd: changes && (() => changes.onAdd(section.id)),
  addWord: changes?.addWord,
  onEdit: changes?.onSaveSection && (() => ask({ kind: "edit", section })),
  onAddBelow: changes?.onAddSection && (() => add(section.id)),
  onRemove: () => (changes?.onAddSection ? remove(section) : ask({ kind: "remove", section })),
});

const NONE: Partial<SectionChanges> = {};

/** Things in named sections, for when someone decides the order in which others read. */
export function Sections({ sections: given, items, onOpen, notify = byToast, changes, whole = "the collection", heading }: SectionsProps) {
  const phone = useIsMobile();
  const box = React.useRef<HTMLDivElement>(null);
  const [folded, setFolded] = React.useState<string[]>([]);
  const [leaving, setLeaving] = React.useState<string[]>([]);
  const [asked, setAsked] = React.useState<Asked>(null);
  const order = useSectionOrder(box, given, notify, changes);
  const sections = order.items.map((o) => given.find((s) => s.id === o.id)!);
  const { most, onMove, addWord } = changes ?? NONE;
  const { fullOf, noMore } = limitsOf(most, items, given.length);
  const moves = useMoves<SectionItem>({
    box,
    items,
    nameOf: (id) => items.find((x) => x.id === id)?.title ?? "",
    words: wordsFor(sections),
    notify,
    onMove,
    locked: (section) => fullOf(section),
    onReveal: (section) => setFolded((all) => all.filter((x) => x !== section)),
  });
  const drag = useDrag((id, to) => void moves.move(id, to, `open-${id}`));
  const dragSection = useDrag((id, to) => void order.move(id, to, `fold-${id}`));
  const shown = useShown(moves.focus);

  const takeOut = async (id: string) => {
    const { title, in: section } = items.find((x) => x.id === id)!;
    const beside = inside(moves.items, section);
    const i = beside.findIndex((x) => x.id === id);
    const next = beside[i + 1] ?? beside[i - 1];
    moves.dismiss(id);
    setLeaving((all) => [...all, id]);
    moves.focus(`open-${id}`);
    try {
      const undo = await changes!.onTakeOut(id);
      moves.focus(...(next ? [`open-${next.id}`] : []), `fold-${section}`);
      moves.say(`${title} removed from ${whole}`);
      notify(`${quoted(title)} removed from ${whole}. The item itself is not deleted.`, undo ?? undefined);
    } catch (e) {
      moves.refuse(id, { text: `The item could not be removed. ${e instanceof Error ? e.message : "Try again."}`, again: () => void takeOut(id) });
      moves.focus(`open-${id}`);
    } finally {
      setLeaving((all) => all.filter((x) => x !== id));
    }
  };
  const remove = async (section: SectionInfo) => {
    const i = sections.indexOf(section);
    const next = sections[i + 1] ?? sections[i - 1];
    const undo = await changes!.onRemoveSection(section.id);
    setAsked(null);
    moves.focus(next ? `fold-${next.id}` : "add-section");
    notify(changes!.onAddSection ? `${quoted(section.title)} removed` : "Section removed", undo ?? undefined);
  };
  const add = (after?: string) => {
    if (!changes!.onAddSection) return setAsked({ kind: "add" });
    const id = changes!.onAddSection(after);
    moves.focus(`title-${id}`, `fold-${id}`);
  };
  const shared = { moves, drag, sections, canMove: changes !== undefined, phone, onOpen, onTakeOut: (id: string) => void takeOut(id), whole, leaving, fullOf, onWhere: (id: string) => setAsked({ kind: "where", item: items.find((x) => x.id === id)! }) };
  const countOf = (id: string) => inside(items, id).length;
  return (
    <div ref={box} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
      <Said said={moves.said} />
      <Said said={order.said} />
      {heading && <Whole heading={heading} sections={sections} most={most?.sections} folded={folded} onFolded={setFolded} />}
      {sections.map((section) => {
        const open = !folded.includes(section.id);
        return (
          <Section key={section.id} section={section} open={open} addWord={addWord} shown={shown} dragSection={dragSection} order={order} {...shared}>
            <Head
              section={section}
              count={inside(moves.items, section.id).length}
              open={open}
              onFold={() => setFolded(open ? [...folded, section.id] : folded.filter((x) => x !== section.id))}
              order={order}
              drag={dragSection}
              phone={phone}
              full={fullOf(section.id)}
              noMore={noMore}
              {...headChanges(section, changes, { add, remove: (s) => void remove(s), ask: setAsked })}
            />
          </Section>
        );
      })}
      {changes && <div><Button type="button" variant="outline" data-focus="add-section" reason={noMore} onClick={() => add()}><Plus aria-hidden />Add section</Button></div>}
      {asked?.kind === "where" && <MoveTo item={asked.item} sections={sections} fullOf={fullOf} countOf={countOf} onClose={() => setAsked(null)} onMove={(to) => { setAsked(null); void moves.move(asked.item.id, { in: to }, `open-${asked.item.id}`); }} />}
      {changes && <Questions asked={asked} onClose={() => setAsked(null)} changes={changes} whole={whole} countOf={countOf} onRemove={remove} notify={notify} />}
    </div>
  );
}

function Questions({ asked, onClose, changes, whole, countOf, onRemove, notify }: {
  asked: Asked;
  onClose: () => void;
  changes: SectionChanges;
  whole: string;
  countOf: (id: string) => number;
  onRemove: (section: SectionInfo) => Promise<void>;
  notify: Notify;
}) {
  if (!asked || asked.kind === "where") return null;
  if (asked.kind === "remove") {
    const { section } = asked;
    return (
      <ConfirmDialog
        open
        onOpenChange={(open) => !open && onClose()}
        destructive
        name={section.title}
        title={`Remove section ${nameInTitle(section.title, "section")}?`}
        description={whatGoes(countOf(section.id), whole)}
        confirmLabel="Remove section"
        onConfirm={() => onRemove(section)}
      />
    );
  }
  const section = asked.kind === "edit" ? asked.section : undefined;
  return (
    <SectionEdit
      open
      now={section && { title: section.title, description: section.description ?? "" }}
      onClose={onClose}
      onSave={async (text) => {
        await changes.onSaveSection!(text, section?.id);
        notify(section ? "Section updated" : "Section added");
      }}
    />
  );
}

function Items({ section, items, shown, addWord = "Add", ...shared }: Shared & { addWord?: string; section: SectionInfo; items: SectionItem[]; shown: ReturnType<typeof useShown> }) {
  const { limit, more } = shown(section.id, items, shared.moves.last);
  const hint = shared.phone ? ` Select ${addWord}.` : ` Select ${addWord}, or drag an item here.`;
  return (
    <>
      {section.body}
      {!section.body && section.description && <p className="text-muted-foreground wrap-anywhere">{section.description}</p>}
      {items.length > 0
        ? <ul>{items.slice(0, limit).map((item) => <Item key={item.id} item={item} {...shared} />)}</ul>
        : <p className="px-1 py-2.5 text-muted-foreground">No items yet.{shared.canMove && hint}</p>}
      {more}
    </>
  );
}

function Section({ section, open, addWord, shown, dragSection, order, children, ...shared }: Shared & {
  section: SectionInfo;
  addWord?: string;
  open: boolean;
  shown: ReturnType<typeof useShown>;
  dragSection: Drag;
  order: Moves<Placed>;
  /** Its name and what can be done with it. */
  children: React.ReactNode;
}) {
  const { moves, drag } = shared;
  const { id } = section;
  const lights = drag.over?.in === id && !drag.over.mark;
  const land = dragSection.id
    ? dragSection.target((e, dragged) => landingBy(e, order.items, dragged, id))
    : drag.target((e, dragged) => landingIn(e, moves.items, dragged, id));
  return (
    <div
      role="group"
      aria-label={section.title}
      data-item={id}
      {...land}
      className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1.5 rounded-lg border bg-card px-3.5 py-2.5", itemLook(id, order, dragSection), lights && "outline-2 -outline-offset-1 outline-primary")}
    >
      {children}
      <Refused item={id} refusal={order.refused[id]} onOk={() => { order.dismiss(id); order.focus(`fold-${id}`); }} />
      {open && <Items section={section} items={inside(moves.items, id)} shown={shown} addWord={addWord} {...shared} />}
    </div>
  );
}

/** Chooses the section that an item goes to, where there are too many for a menu. */
function MoveTo({ item, sections, fullOf, countOf, onMove, onClose }: {
  item: SectionItem;
  sections: SectionInfo[];
  fullOf: (section: string) => string | undefined;
  countOf: (section: string) => number;
  onMove: (section: string) => void;
  onClose: () => void;
}) {
  const [to, setTo] = React.useState<string | null>(null);
  const items = sections.map((s) => ({ id: s.id, name: s.title, detail: plural(countOf(s.id), "item"), reason: s.id === item.in ? "Current section" : fullOf(s.id) }));
  return (
    <Sheet
      open
      kind="small"
      title="Move to another section"
      about={quoted(item.title)}
      dirty={to !== null}
      onClose={onClose}
      onSubmit={() => to && onMove(to)}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">Move</Button></>}
    >
      <PickOneField label="Section" required missing="Select a section." source={{ word: ["section", "sections"], placeholder: "Search sections", items }} value={to} onChange={setTo} />
    </Sheet>
  );
}

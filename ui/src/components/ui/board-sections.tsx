import * as React from "react";
import { ChevronDown, ChevronRight, Pencil, Plus, Trash2, X, type LucideIcon } from "lucide-react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { useIsMobile } from "@/hooks/useIsMobile";
import { landingBy, landingIn, useDrag, type Drag } from "@/lib/boardDrag";
import { byToast, quoted, useMoves, wordsFor, type Move, type Moves, type Notify } from "@/lib/boardMoves";
import { countAt, inside, keyPlace, type Place, type Placed } from "@/lib/boardOrder";
import { nameInTitle } from "@/lib/question";
import { cn } from "@/lib/utils";
import { ActionMenu } from "./action-menu";
import { columnActions, Grip, itemLook, OpenName, Refused, Said, Saving, stepActions, useShown } from "./board-parts";
import { SectionEdit, type SectionText } from "./board-section-edit";
import { Button } from "./button";

export interface SectionItem extends Placed {
  title: string;
  /** What kind of thing it is, such as "Knowledge page". */
  kind: string;
  icon: LucideIcon;
}

export interface SectionInfo {
  id: string;
  title: string;
  description?: string;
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
  /** A new section when `id` is left out. */
  onSaveSection: (text: SectionText, id?: string) => Promise<unknown>;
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
}

function Item({ item, moves, drag, sections, canMove, phone, onOpen, onTakeOut, whole, leaving }: Shared & { item: SectionItem }) {
  const { id, icon: Icon } = item;
  const move = (to: Place) => void moves.move(id, to, `open-${id}`);
  const saving = moves.isSaving(id) || leaving.includes(id);
  return (
    <li
      data-item={id}
      {...(canMove && !phone && drag.source(id))}
      className={cn("flex items-center gap-2 border-t py-1.5 first:border-t-0", itemLook(id, moves, drag))}
    >
      {canMove && !phone && (
        <Grip
          name={item.title}
          item={id}
          held={moves.held === id}
          onPick={(back) => moves.pick(id, back)}
          onArrow={(key, back) => moves.step(keyPlace(moves.items, sections.map((s) => s.id), id, key), back)}
          onPutBack={moves.putBack}
        />
      )}
      <Icon className="size-4 shrink-0 text-soft-foreground" aria-hidden />
      <div className="min-w-0 flex-1">
        <OpenName item={id} name={item.title} onOpen={onOpen} />
        <div className="text-xs text-muted-foreground">{item.kind}</div>
        <Refused item={id} refusal={moves.refused[id]} onOk={() => { moves.dismiss(id); moves.focus(`open-${id}`); }} />
      </div>
      {saving && <Saving />}
      {canMove && !saving && (
        <ActionMenu
          label={`Move or remove ${item.title}`}
          groups={[
            columnActions(sections, item.in, move),
            stepActions(moves.items, id, move),
            [{ id: "out", label: `Take out of ${whole}`, icon: X, onSelect: () => onTakeOut(id) }],
          ]}
        />
      )}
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
  onEdit: () => void;
  onRemove: () => void;
}

function Head({ section, count, open, onFold, order, drag, phone, onAdd, onEdit, onRemove }: HeadProps) {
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
      {onAdd && !order.isSaving(id) && (
        <div className="flex shrink-0 items-center gap-1">
          <Button variant="ghost" aria-label={`Add to ${title}`} onClick={onAdd}><Plus aria-hidden />Add</Button>
          <ActionMenu
            label={`More for the section ${title}`}
            groups={[
              [{ id: "edit", label: "Change name or description…", icon: Pencil, onSelect: onEdit }],
              stepActions(order.items, id, (to) => void order.move(id, to, `fold-${id}`), ["up", "down"]),
            ]}
            destructive={[{ id: "remove", label: "Remove the section…", icon: Trash2, onSelect: onRemove }]}
          />
        </div>
      )}
    </div>
  );
}

const whatGoes = (count: number, whole: string) => {
  if (count === 0) return "It is empty.";
  return count === 1 ? `Its 1 item leaves ${whole}. It still exists.` : `Its ${count} items leave ${whole}. They still exist.`;
};

/** The order of the sections themselves: the same moves, in one column. */
function useSectionOrder(box: React.RefObject<HTMLElement | null>, sections: SectionInfo[], notify: Notify, changes?: SectionChanges) {
  return useMoves<Placed>({
    box,
    items: sections.map((s) => ({ id: s.id, in: "" })),
    nameOf: (id) => sections.find((s) => s.id === id)?.title ?? "",
    words: { at: (items, id) => `section ${countAt(items, id)}`, moved: "Now", is: "is", back: () => "It went back." },
    notify,
    onMove: changes?.onMoveSection,
  });
}

type Asked = { kind: "add" } | { kind: "edit" | "remove"; section: SectionInfo } | null;

/** Things in named sections, for when someone decides the order in which others read. */
export function Sections({ sections: given, items, onOpen, notify = byToast, changes, whole = "the collection" }: SectionsProps) {
  const phone = useIsMobile();
  const box = React.useRef<HTMLDivElement>(null);
  const [folded, setFolded] = React.useState<string[]>([]);
  const [leaving, setLeaving] = React.useState<string[]>([]);
  const [asked, setAsked] = React.useState<Asked>(null);
  const order = useSectionOrder(box, given, notify, changes);
  const sections = order.items.map((o) => given.find((s) => s.id === o.id)!);
  const moves = useMoves<SectionItem>({
    box,
    items,
    nameOf: (id) => items.find((x) => x.id === id)?.title ?? "",
    words: wordsFor(sections),
    notify,
    onMove: changes?.onMove,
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
      moves.say(`${title} is no longer in ${whole}`);
      notify(`${quoted(title)} is no longer in ${whole}. It still exists.`, undo ?? undefined);
    } catch (e) {
      moves.refuse(id, { text: `It stayed. ${e instanceof Error ? e.message : "It could not be taken out."}`, again: () => void takeOut(id) });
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
    notify("Section removed", undo ?? undefined);
  };
  const shared = { moves, drag, sections, canMove: changes !== undefined, phone, onOpen, onTakeOut: (id: string) => void takeOut(id), whole, leaving };
  return (
    <div ref={box} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
      <Said said={moves.said} />
      <Said said={order.said} />
      {sections.map((section) => {
        const open = !folded.includes(section.id);
        return (
          <Section key={section.id} section={section} open={open} shown={shown} dragSection={dragSection} order={order} {...shared}>
            <Head
              section={section}
              count={inside(moves.items, section.id).length}
              open={open}
              onFold={() => setFolded(open ? [...folded, section.id] : folded.filter((x) => x !== section.id))}
              order={order}
              drag={dragSection}
              phone={phone}
              onAdd={changes && (() => changes.onAdd(section.id))}
              onEdit={() => setAsked({ kind: "edit", section })}
              onRemove={() => setAsked({ kind: "remove", section })}
            />
          </Section>
        );
      })}
      {changes && <div><Button variant="outline" data-focus="add-section" onClick={() => setAsked({ kind: "add" })}><Plus aria-hidden />Add a section</Button></div>}
      {changes && <Questions asked={asked} onClose={() => setAsked(null)} changes={changes} whole={whole} countOf={(id) => inside(items, id).length} onRemove={remove} notify={notify} />}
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
  if (!asked) return null;
  if (asked.kind === "remove") {
    const { section } = asked;
    return (
      <ConfirmDialog
        open
        onOpenChange={(open) => !open && onClose()}
        destructive
        name={section.title}
        title={`Remove the section ${nameInTitle(section.title, "section")}?`}
        description={whatGoes(countOf(section.id), whole)}
        confirmLabel="Remove the section"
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
        await changes.onSaveSection(text, section?.id);
        notify(section ? "Section changed" : "Section added");
      }}
    />
  );
}

function Items({ section, items, shown, ...shared }: Shared & { section: SectionInfo; items: SectionItem[]; shown: ReturnType<typeof useShown> }) {
  const { limit, more } = shown(section.id, items, shared.moves.last);
  const hint = shared.phone ? " Press Add." : " Press Add, or drop something here.";
  return (
    <>
      {section.description && <p className="text-muted-foreground wrap-anywhere">{section.description}</p>}
      {items.length > 0
        ? <ul>{items.slice(0, limit).map((item) => <Item key={item.id} item={item} {...shared} />)}</ul>
        : <p className="px-1 py-2.5 text-muted-foreground">Nothing here yet.{shared.canMove && hint}</p>}
      {more}
    </>
  );
}

function Section({ section, open, shown, dragSection, order, children, ...shared }: Shared & {
  section: SectionInfo;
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
      {open && <Items section={section} items={inside(moves.items, id)} shown={shown} {...shared} />}
    </div>
  );
}

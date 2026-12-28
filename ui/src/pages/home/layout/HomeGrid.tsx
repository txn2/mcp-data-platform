import { useCallback, useEffect, useLayoutEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { DndContext, PointerSensor, useDraggable, useSensor, useSensors, type DragEndEvent, type DragMoveEvent } from "@dnd-kit/core";

import type { ProjectSummary } from "@/api/portal/hooks/projects";
import { useElementWidth } from "@/hooks/useElementWidth";
import { useIsMobile } from "@/hooks/useIsMobile";
import { cn } from "@/lib/utils";
import type { Go, SettingValue, Width } from "../widgets/contract";
import { heightKept } from "./heights";
import { isChanged, merged, resetOne, settingsOf, specOf, stepped, withSetting, withWidth, without, type Item } from "./arrangement";
import { columnsAt, dragged, nudged, place, widthAt, type Spot } from "./place";
import { SettingsPlace } from "./SettingsPlace";
import type { Home } from "./useHome";
import { WidgetFrame, type Held } from "./WidgetFrame";
import { WidgetSettings } from "./WidgetSettings";

/** The height of the bar that stays in sight while editing. */
const BAR = 56;
/** How far below the screen a widget begins to read. */
const NEAR = "400px";
/** As high as a widget is taken to be before it was ever drawn. */
const USUAL = 260;

const nameOf = (item: Item) => specOf(item.kind)?.name ?? "";

/** How high each widget is, followed as its content changes. */
function useHeights() {
  const [heights, setHeights] = useState<Record<string, number>>({});
  const report = useCallback((id: string, height: number) => setHeights((now) => (now[id] === height ? now : { ...now, [id]: height })), []);
  const heightOf = (id: string) => heights[id] ?? ((heightKept(id) ?? USUAL - 60) + 60);
  return { heightOf, report };
}

/** A move that is not settled yet: the order as it would be, and where the widget is on the way. */
interface Moving {
  id: string;
  items: Item[];
  /** Where it was taken up, and where it is now, in the grid. */
  from: Spot;
  x: number;
  y: number;
}

interface GridProps {
  home: Home;
  /** The widgets in sight, in order. Those that are empty and hidden still read. */
  sight: Item[];
  away: Item[];
  fresh: string;
  projects: ProjectSummary[] | undefined;
  onHeld: (id: string, held: Held) => void;
  onNavigate: Go;
  say: (text: string) => void;
}

// The page says itself where a widget is, so the library's own words are left out.
const SILENT = { announcements: { onDragStart: () => undefined, onDragOver: () => undefined, onDragEnd: () => undefined, onDragCancel: () => undefined }, screenReaderInstructions: { draggable: "" } };

/** The widgets, each where the arrangement puts it. While editing they can be dragged, moved with the arrow keys and made wider. */
export function HomeGrid({ home, sight, away, fresh, projects, onHeld, onNavigate, say }: GridProps) {
  const grid = useRef<HTMLDivElement>(null);
  const width = useElementWidth(grid, 1308);
  const phone = useIsMobile();
  const { heightOf, report } = useHeights();
  const [moving, setMoving] = useState<Moving | null>(null);
  const [open, setOpen] = useState("");
  const movable = home.editing && !phone;
  const shown = moving?.items ?? sight;
  const places = place(shown, width, heightOf);
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 5 } }));
  const keepIn = (items: Item[]) => merged(home.items, items);

  const start = (id: string) => {
    setOpen("");
    const from = places.at[id]!;
    setMoving({ id, items: sight, from, x: from.x, y: from.y });
  };
  const move = ({ delta }: DragMoveEvent) =>
    setMoving((m) => {
      if (!m) return m;
      const [x, y] = [m.from.x + delta.x, m.from.y + delta.y];
      return { ...m, x, y, items: dragged(m.items, m.id, { x, y }, width, heightOf) };
    });
  const drop = ({ active }: DragEndEvent) => {
    const items = moving?.items;
    setMoving(null);
    if (!items || !differ(items, sight)) return;
    home.change(keepIn(items));
    say(`${nameOf(items.find((it) => it.id === active.id)!)} is number ${items.findIndex((it) => it.id === active.id) + 1} of ${items.length}`);
  };

  const nudge = (id: string, e: React.KeyboardEvent) => {
    if (!e.key.startsWith("Arrow")) return;
    e.preventDefault();
    const next = nudged(sight, id, e.key, width, heightOf);
    if (next === sight) return;
    home.change(keepIn(next));
    const at = next.findIndex((it) => it.id === id);
    const column = columnsAt(width) === 6 ? `column ${next[at]!.column + 1} of 6, ` : "";
    say(`${nameOf(next[at]!)}: ${column}number ${at + 1} of ${next.length}`);
    // The widget is put elsewhere in the page, which takes the cursor off its grip.
    requestAnimationFrame(() => {
      const grip = grid.current?.querySelector<HTMLElement>(`[data-grip="${id}"]`);
      grip?.focus({ preventScroll: true });
      grip?.closest("section")?.scrollIntoView({ block: "nearest" });
    });
  };

  // While one is dragged the widgets keep their order in the document: taking
  // the one under a finger out of it would end the drag.
  const drawn = moving ? sight : shown;
  return (
    <DndContext sensors={sensors} accessibility={SILENT} autoScroll={{ layoutShiftCompensation: false }} onDragStart={({ active }) => start(String(active.id))} onDragMove={move} onDragEnd={drop} onDragCancel={() => setMoving(null)}>
      <div ref={grid} className="relative" style={{ height: places.height }}>
        {moving && <Slot spot={places.at[moving.id]!} />}
        {[...drawn, ...away].map((item) => {
          const spot = places.at[item.id];
          return (
            <Placed
              key={item.id}
              item={moving?.items.find((it) => it.id === item.id) ?? item}
              spot={spot}
              held={moving?.id === item.id ? moving : undefined}
              slides={moving !== null}
              movable={movable && !home.saving}
              fixed={home.unread}
              report={report}
              frame={{ onHeld, onNavigate, editing: home.editing, fresh: fresh === item.id, project: projectOf(item, projects), settingsOpen: open === item.id }}
              onNudge={(e) => nudge(item.id, e)}
              onOpen={(on) => setOpen(on ? item.id : "")}
              onWidth={(w) => home.change(withWidth(home.items, item.id, w))}
              gridWidth={width}
              settings={{ home, sight, projects, phone, say }}
            />
          );
        })}
      </div>
    </DndContext>
  );
}

const differ = (a: Item[], b: Item[]) => a.some((it, i) => it.id !== b[i]?.id || it.column !== b[i]?.column);

/** The name of the project a widget is about, "" when the person can no longer open it. While the projects load it reads as usual. */
function projectOf(item: Item, projects: ProjectSummary[] | undefined): string | undefined {
  const id = item.settings?.project;
  if (!id || !projects) return undefined;
  return projects.find((p) => p.id === id)?.name ?? "";
}

/** Where the dragged widget will stand. */
const Slot = ({ spot }: { spot: Spot }) => (
  <div aria-hidden data-testid="home-slot" className="absolute top-0 left-0 rounded-lg border-2 border-dashed border-primary bg-selected opacity-70" style={{ width: spot.w, height: spot.h, transform: `translate(${spot.x}px, ${spot.y}px)` }} />
);

interface PlacedProps {
  item: Item;
  /** Nothing for one that is hidden while it is empty. */
  spot?: Spot;
  held?: Moving;
  slides: boolean;
  movable: boolean;
  /** Nothing about it can be changed, since what the person has is not known. */
  fixed: boolean;
  report: (id: string, height: number) => void;
  frame: { onHeld: (id: string, held: Held) => void; onNavigate: Go; editing: boolean; fresh: boolean; project?: string; settingsOpen: boolean };
  onNudge: (e: React.KeyboardEvent) => void;
  onOpen: (open: boolean) => void;
  onWidth: (width: Width) => void;
  gridWidth: number;
  settings: Omit<OwnSettingsProps, "item" | "spot" | "offers" | "opener" | "onClose">;
}

/** One widget at its place. */
function Placed({ item, spot, held, slides, movable, fixed, report, frame, onNudge, onOpen, onWidth, gridWidth, settings }: PlacedProps) {
  const box = useRef<HTMLElement | null>(null);
  const opener = useRef<HTMLButtonElement>(null);
  const { setNodeRef, listeners } = useDraggable({ id: item.id, disabled: !movable });
  const [wide, setWide] = useState<Width | null>(null);
  const near = useNear(box, spot === undefined);
  const setBox = useCallback((el: HTMLElement | null) => {
    box.current = el;
    setNodeRef(el);
  }, [setNodeRef]);

  useHeight(box, item.id, spot !== undefined, report);
  const press = (e: ReactPointerEvent<HTMLElement>) => {
    const at = e.target as HTMLElement;
    // A finger on the widget scrolls the page; on the grip it moves the widget.
    if (at.closest("[data-no-drag]") || (e.pointerType === "touch" && !at.closest("[data-grip]"))) return;
    (listeners?.onPointerDown as ((e: ReactPointerEvent) => void) | undefined)?.(e);
  };
  const widened = (width: Width) => {
    setWide(null);
    if (width !== item.width) onWidth(width);
  };
  return (
    <WidgetFrame
      item={item}
      on={near}
      {...frame}
      away={!spot}
      onSettings={fixed ? undefined : () => onOpen(!frame.settingsOpen)}
      opener={opener}
      box={setBox}
      style={spot && whereIs(item, held ? { ...spot, x: held.x, y: held.y } : spot, wide, gridWidth)}
      className={looks(Boolean(held), slides, wide !== null)}
      grip={movable ? { onKeyDown: onNudge } : undefined}
      edge={movable && spot && <Edge name={nameOf(item)} left={spot.x} grid={gridWidth} box={box} onWide={setWide} onDone={widened} />}
      onPointerDown={movable ? press : undefined}
    >
      {(offers) => frame.settingsOpen && spot && <OwnSettings {...settings} item={item} spot={spot} offers={offers} opener={opener} onClose={() => onOpen(false)} />}
    </WidgetFrame>
  );
}

const moveTo = (x: number, y: number) => `translate(${x}px, ${y}px)`;

const looks = (held: boolean, slides: boolean, widens: boolean) =>
  cn("absolute top-0 left-0", held && "cursor-grabbing border-primary shadow-lg", slides && !held && "transition-transform duration-150 ease-out motion-reduce:transition-none", (held || widens) && "z-10");

/** Its place and width on the page, with the width it would have while its edge is dragged. */
function whereIs(item: Item, spot: Spot, wide: Width | null, gridWidth: number) {
  const at = wide === null ? spot : place([{ id: item.id, column: Math.min(item.column, 6 - wide), width: wide }], gridWidth, () => 0).at[item.id]!;
  return { width: at.w, transform: moveTo(at.x, spot.y) };
}

/** Tells how high a widget is: it decides where the ones below stand, so it is known before anything is drawn. */
function useHeight(box: React.RefObject<HTMLElement | null>, id: string, stands: boolean, report: (id: string, height: number) => void) {
  useLayoutEffect(() => {
    const el = box.current;
    if (!el || !stands) return;
    const read = () => report(id, el.offsetHeight);
    read();
    const follow = new ResizeObserver(read);
    follow.observe(el);
    return () => follow.disconnect();
  }, [box, id, stands, report]);
}

/** Whether a widget has come near the screen. One that is hidden while empty reads at once: only then is known whether it is. */
function useNear(box: React.RefObject<HTMLElement | null>, away: boolean): boolean {
  const [near, setNear] = useState(typeof IntersectionObserver === "undefined");
  useEffect(() => {
    const el = box.current;
    if (near || away || !el) return;
    const watch = new IntersectionObserver((seen) => { if (seen.some((s) => s.isIntersecting)) setNear(true); }, { rootMargin: `0px 0px ${NEAR} 0px` });
    watch.observe(el);
    return () => watch.disconnect();
  }, [box, near, away]);
  return near || away;
}

/** The right edge of a widget, which is dragged to make it wider or narrower. The settings do the same from the keyboard. */
function Edge({ name, left, grid, box, onWide, onDone }: { name: string; left: number; grid: number; box: React.RefObject<HTMLElement | null>; onWide: (width: Width | null) => void; onDone: (width: Width) => void }) {
  const stop = useRef<(() => void) | null>(null);
  useEffect(() => () => stop.current?.(), []);
  const take = (e: ReactPointerEvent) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const zero = (box.current?.getBoundingClientRect().left ?? 0) - left;
    let width: Width | null = null;
    const follow = (m: PointerEvent) => {
      width = widthAt(m.clientX - zero - left, grid);
      onWide(width);
    };
    const end = () => {
      stop.current?.();
      if (width) onDone(width);
    };
    const drop = () => {
      stop.current?.();
      onWide(null);
    };
    const key = (k: KeyboardEvent) => { if (k.key === "Escape") drop(); };
    stop.current = () => {
      window.removeEventListener("pointermove", follow);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", drop);
      window.removeEventListener("keydown", key);
      stop.current = null;
    };
    window.addEventListener("pointermove", follow);
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", drop);
    window.addEventListener("keydown", key);
  };
  return (
    <span data-no-drag data-testid={`home-edge-${name}`} aria-hidden title="Drag to change the width" onPointerDown={take} className="group/edge absolute inset-y-0 -right-1.75 grid w-3.5 cursor-ew-resize touch-none place-items-center">
      <span className="h-8.5 w-1 rounded-full bg-input group-hover/edge:bg-primary" />
    </span>
  );
}

interface OwnSettingsProps {
  item: Item;
  spot: Spot;
  home: Home;
  sight: Item[];
  projects: ProjectSummary[] | undefined;
  phone: boolean;
  say: (text: string) => void;
  offers: (setting: string, choice?: string | number) => boolean;
  opener: React.RefObject<HTMLButtonElement | null>;
  onClose: () => void;
}

/** The settings of one widget of Home, and what each does to the arrangement. */
function OwnSettings({ item, spot, home, sight, projects, phone, say, offers, opener, onClose }: OwnSettingsProps) {
  const name = nameOf(item);
  const { items, defaults, change, editing } = home;
  const at = sight.findIndex((it) => it.id === item.id);
  const step = (by: -1 | 1) => {
    change(stepped(items, sight, item.id, by));
    say(`${name} is number ${at + by + 1} of ${sight.length}`);
  };
  const remove = () => {
    onClose();
    change(without(items, item.id), `${name} is removed from Home.`);
    if (editing) say(`${name} is removed.`);
    // Its three dots are gone, so the cursor goes to the top of the page.
    document.querySelector<HTMLElement>("h1")?.focus({ preventScroll: true });
  };
  return (
    <SettingsPlace title={`Settings of ${name}`} beside={spot} bar={editing ? BAR : 0} opener={opener} onClose={onClose}>
      <WidgetSettings
        item={item}
        settings={settingsOf(item)}
        offers={offers}
        projects={projects}
        changed={isChanged(item, defaults)}
        first={at === 0}
        last={at === sight.length - 1}
        phone={phone}
        onSetting={(key: string, value: SettingValue) => change(withSetting(items, item.id, key, value))}
        onWidth={(w) => change(withWidth(items, item.id, w))}
        onStep={step}
        onReset={() => change(resetOne(items, item.id, defaults), `${name} has its default settings.`)}
        onRemove={remove}
      />
    </SettingsPlace>
  );
}

import { useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties, type PointerEventHandler, type ReactNode, type Ref } from "react";
import { EllipsisVertical, EyeOff, GripVertical } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { IconButton } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { cn } from "@/lib/utils";
import { Nothing, PartLink } from "../Part";
import type { Go, Settings, Widget } from "../widgets/contract";
import { REGISTRY } from "../widgets/registry";
import { heightKept, keepHeight } from "./heights";
import { choicesInTitle, settingsOf, specOf, type Item } from "./arrangement";

/** What the page knows of a widget: how many items it has, -1 when it could not be read, undefined while it loads. */
export type Held = number | undefined;

export interface FrameProps {
  item: Item;
  onNavigate: Go;
  /** Reads now. A widget far below the screen waits until it comes near. */
  on: boolean;
  /** The name of the chosen project, "" for one that is gone, undefined for none. */
  project?: string;
  onHeld?: (id: string, held: Held) => void;
  /** A preview: no settings, and nothing in it can be pressed. */
  bare?: boolean;
  editing?: boolean;
  /** Not on Home now, since it is empty. It still reads, so that it comes back. */
  away?: boolean;
  fresh?: boolean;
  settingsOpen?: boolean;
  onSettings?: () => void;
  opener?: Ref<HTMLButtonElement>;
  box?: Ref<HTMLElement>;
  style?: CSSProperties;
  className?: string;
  grip?: { onKeyDown: (e: React.KeyboardEvent) => void };
  edge?: ReactNode;
  onPointerDown?: PointerEventHandler<HTMLElement>;
  /** The settings, which know what the widget holds. */
  children?: (offers: (setting: string, choice?: string | number) => boolean) => ReactNode;
}

/** What a widget holds now, and how much of it. */
function useContent(widget: Widget, settings: Settings, on: boolean, gone: boolean) {
  const read = widget.useRead(settings, on && !gone);
  const data = gone ? undefined : read.data;
  const failed = read.isError && !gone && data === undefined;
  return { data, failed, held: heldBy(widget, data, failed || gone), refetch: read.refetch };
}

const totalOf = (widget: Widget, data: unknown) => (data === undefined ? undefined : widget.total?.(data));
const namedBy = (widget: Widget, data: unknown) => (data === undefined ? undefined : widget.named?.(data));
const hidesNow = (settings: Settings, held: Held) => settings.hide === true && held === 0;
const heldBy = (widget: Widget, data: unknown, lost: boolean): Held => (data !== undefined ? widget.count(data) : lost ? -1 : undefined);

/** The one frame of every widget: the three dots, the title, the count, the link, and what is in it or why there is nothing. */
export function WidgetFrame(p: FrameProps) {
  const { item, on, onHeld } = p;
  const { name } = specOf(item.kind)!;
  const widget = REGISTRY[item.kind]!;
  const settings = settingsOf(item);
  const id = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  const gone = p.project === "";
  const { data, failed, held, refetch } = useContent(widget, settings, on, gone);
  useEffect(() => onHeld?.(item.id, held), [onHeld, item.id, held]);
  const again = () => {
    heading.current?.focus();
    void refetch();
  };
  return (
    <>
      <Box frame={p} id={id}>
        <Head frame={p} name={name} id={id} heading={heading} widget={widget} settings={settings} count={totalOf(widget, data)} named={namedBy(widget, data)} />
        <Body item={item} widget={widget} settings={settings} data={data} failed={failed} gone={gone} on={on} away={p.away} still={p.bare || p.editing} onNavigate={p.onNavigate} onAgain={again} name={name} />
        {p.editing && hidesNow(settings, held) && <p className="mt-2 flex items-center gap-1.5 border-t pt-2 text-muted-foreground"><EyeOff aria-hidden className="size-4 shrink-0" />Not shown on Home while it is empty</p>}
        {p.edge}
      </Box>
      {p.children?.((setting, choice) => widget.offers?.(setting, choice, settings, data) ?? true)}
    </>
  );
}

/** The card, as it stands on Home, in a preview and while Home is changed. */
const Box = ({ frame: p, id, children }: { frame: FrameProps; id: string; children: ReactNode }) => (
  <section
    ref={p.box}
    aria-labelledby={id}
    hidden={p.away}
    data-widget={p.bare ? undefined : p.item.kind}
    data-fresh={p.fresh || undefined}
    style={p.style}
    onPointerDown={p.onPointerDown}
    className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-1 rounded-lg border bg-card px-3.5 pt-2.5 pb-3 max-md:pt-1", p.away && "hidden", p.editing && "border-input select-none md:cursor-grab", p.fresh && "outline-2 outline-offset-2 outline-primary outline-solid", p.className)}
  >
    {children}
  </section>
);

interface HeadProps {
  frame: FrameProps;
  name: string;
  id: string;
  heading: Ref<HTMLHeadingElement>;
  widget: Widget;
  settings: Settings;
  count?: number;
  named?: string;
}

/** The grip while editing, the three dots, the title with what was chosen, how many there are, and where to see all. */
function Head({ frame: p, name, id, heading, widget, settings, count = 0, named }: HeadProps) {
  const said = [named, ...choicesInTitle(p.item), p.project].filter(Boolean).join(", ");
  return (
    <div className="-ml-2 flex min-h-8 items-center gap-1.5 max-md:-ml-3.5 max-md:gap-0">
      {p.grip && <IconButton label={`Move ${name}`} title="Drag to move, or use the arrow keys" data-grip={p.item.id} className="-mr-1.5 size-7 cursor-grab touch-none text-muted-foreground" onKeyDown={p.grip.onKeyDown}><GripVertical /></IconButton>}
      {p.onSettings && <IconButton ref={p.opener} label={`Settings of ${name}`} title="Settings" data-no-drag aria-haspopup="dialog" aria-expanded={p.settingsOpen} className="text-muted-foreground aria-expanded:bg-accent aria-expanded:text-foreground md:size-7" onClick={p.onSettings}><EllipsisVertical /></IconButton>}
      <h2 ref={heading} tabIndex={-1} className={cn("flex min-w-0 flex-wrap items-center gap-x-1.5 font-semibold outline-none", !p.onSettings && "pl-2 max-md:pl-3.5")}>
        <span id={id} className="min-w-0 wrap-anywhere">{name}</span>
        {said && <span className="min-w-0 text-sm font-normal text-muted-foreground wrap-anywhere">· {said}</span>}
        {count > 0 && <Badge variant="muted" className="font-semibold text-foreground">{count > 99 ? "99+" : count}</Badge>}
      </h2>
      {widget.link && <HeadLink link={widget.link} settings={settings} bare={p.bare} hidden={p.editing} onNavigate={p.onNavigate} />}
    </div>
  );
}

/** In a preview it is the words alone, and while editing it keeps its room. */
function HeadLink({ link: { label, to }, settings, bare, hidden, onNavigate }: { link: NonNullable<Widget["link"]>; settings: Settings; bare?: boolean; hidden?: boolean; onNavigate: Go }) {
  return (
    <span className={cn("ml-auto shrink-0", hidden && "invisible")}>
      {bare ? <span className="font-medium text-link underline underline-offset-2">{label}</span> : <PartLink to={typeof to === "string" ? to : to(settings)} onNavigate={onNavigate}>{label}</PartLink>}
    </span>
  );
}

interface BodyProps {
  item: Item;
  widget: Widget;
  settings: Settings;
  data: unknown;
  failed: boolean;
  gone: boolean;
  on: boolean;
  away?: boolean;
  /** Nothing in it can be pressed. */
  still?: boolean;
  onNavigate: Go;
  onAgain: () => void;
  name: string;
}

function useKeptHeight({ item, data, away, still }: BodyProps) {
  const box = useRef<HTMLDivElement>(null);
  const [height] = useState(() => heightKept(item.id));
  useLayoutEffect(() => {
    if (data !== undefined && !still && box.current) keepHeight(item.id, away ? 0 : box.current.offsetHeight);
  });
  return { box, height };
}

/** What is in a widget, or why there is nothing. While it loads it is as high as it was last time. */
function Body(p: BodyProps) {
  const { data, failed, gone } = p;
  const loads = data === undefined && !failed && !gone;
  const { box, height } = useKeptHeight(p);
  return (
    <div ref={box} inert={p.still} className="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-1" style={loads && height ? { height } : undefined}>
      {gone && <Nothing>This project is no longer available. Choose another one in the settings of this widget.</Nothing>}
      {failed && <NotLoaded small what={p.name} still={p.widget.still} onRetry={p.onAgain} />}
      {loads && <Waits on={p.on} name={p.name} height={height || 150} onAgain={p.onAgain} />}
      {data !== undefined && <Filled {...p} />}
    </div>
  );
}

/** One that is not read yet looks the same, and says nothing. */
function Waits({ on, name, height, onAgain }: { on: boolean; name: string; height: number; onAgain: () => void }) {
  const rows = <LoadingRows rows={Math.max(1, Math.round(height / 54))} />;
  return on ? <Loading label={`Loading ${name.toLowerCase()}`} onRestart={onAgain}>{rows}</Loading> : <div aria-hidden>{rows}</div>;
}

function Filled({ widget, data, settings, onNavigate }: BodyProps) {
  const { Show, none } = widget;
  if (widget.always || widget.count(data) !== 0) return <Show data={data} settings={settings} onNavigate={onNavigate} />;
  return <Nothing>{typeof none === "string" ? none : none(settings)}</Nothing>;
}

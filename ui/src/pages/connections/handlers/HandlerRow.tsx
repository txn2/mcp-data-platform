import type { ReactNode } from "react";
import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, List, Pencil, Trash2, Zap } from "lucide-react";

import type { ConnectionHandler } from "@/api/admin/hooks/connectionHandlers";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button, IconButton } from "@/components/ui/button";
import { SwitchField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { toAutomation } from "@/pages/automations/routes";
import { InnerLink } from "../InnerLink";
import { HandlerDetails } from "./HandlerDetails";
import { activityOf, automationName, sayCannot, sayConditions, sayFailed, sayLast, sayOperations, sayProtected, sayWho, versionsOf } from "./words";

/** What can be asked about one handler, answered in a window over the page. */
export type Question = "change" | "off" | "delete" | "approve";

export interface RowProps {
  handler: ConnectionHandler;
  /** Its place among the transforms, which run one after the other. */
  place?: { at: number; count: number; move: (by: -1 | 1) => void };
  open: boolean;
  busy: boolean;
  nameOf: (email: string) => string;
  onOpen: () => void;
  onAsk: (question: Question) => void;
  onTurnOn: () => void;
  go: (path: string) => void;
}

function Versions({ handler: h, onAsk, go }: Pick<RowProps, "handler" | "onAsk" | "go">) {
  const { runs, newest } = versionsOf(h);
  if (runs === newest) return null;
  return (
    <Note
      tone="warn"
      title={runs ? `Version ${sayCount(newest)} is waiting for approval.` : "No version is approved yet."}
    >
      {runs ? `Until then, version ${sayCount(runs)} is used. ` : `${sayCannot(h)} until then. `}
      <InnerLink to={toAutomation(h.script_id, runs ? "versions" : "source")} go={go}>{runs ? "View changes" : "View code"}</InnerLink>{" "}
      <Button type="button" variant="link" className="px-1" onClick={() => onAsk("approve")}>Approve version {sayCount(newest)}…</Button>
    </Note>
  );
}

/** What stops it, or needs a look. One that is off needs nothing. */
function Trouble(props: Pick<RowProps, "handler" | "onAsk" | "go" | "open" | "onOpen">) {
  const { handler: h, open, onOpen } = props;
  if (!h.enabled) return null;
  if (h.cannot_run) return <Note tone="error" title="This handler cannot run."><span className="wrap-anywhere">{h.cannot_run}</span> {sayCannot(h)}.</Note>;
  const { runs, newest } = versionsOf(h);
  if (runs !== newest) return <Versions {...props} />;
  if (!h.stats?.errors || open) return null;
  return <Note tone="warn" title={`${plural(h.stats.errors, "failure")} in the last 24 hours.`}>{sayFailed(h)} <Button type="button" variant="link" className="px-1" onClick={onOpen}>View failures</Button></Note>;
}

const Cell = ({ children, quiet }: { children: ReactNode; quiet?: boolean }) => <span className={cn("wrap-anywhere max-md:hidden", quiet && "text-muted-foreground")}>{children}</span>;

function Head({ handler: h, open, nameOf, onOpen }: Pick<RowProps, "handler" | "open" | "nameOf" | "onOpen">) {
  const Arrow = open ? ChevronDown : ChevronRight;
  const [who, last] = [sayWho(h, nameOf), sayLast(h)];
  return (
    <Button type="button" variant="ghost" wrap aria-expanded={open} onClick={onOpen} className="flex-1 justify-start px-1.5 font-normal">
      <Arrow aria-hidden className="size-4 self-start mt-0.5 text-muted-foreground" />
      <span className={cn("grid min-w-0 flex-1 gap-x-3", h.kind === "transform" ? "md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)]" : "md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1.3fr)]")}>
        <span className="grid min-w-0">
          <span className="font-semibold wrap-anywhere">{automationName(h)}</span>
          <span className="text-muted-foreground wrap-anywhere">{sayOperations(h.operations)}{sayConditions(h.conditions)}</span>
          <span className="text-muted-foreground wrap-anywhere md:hidden">{who}. {last}{h.stats?.matched ? " in 24 hours" : " in the last 24 hours"}</span>
        </span>
        <Cell>{who}</Cell>
        {h.kind === "transform" && <Cell quiet={!h.protected?.length}>{sayProtected(h.protected)}</Cell>}
        <Cell quiet={!h.stats?.matched}>{last}</Cell>
      </span>
    </Button>
  );
}

function menuOf({ handler: h, place, onAsk, go }: RowProps, connection: string): Action[][] {
  const watch = h.kind === "watch";
  return [
    [
      { id: "change", label: "Edit…", icon: Pencil, onSelect: () => onAsk("change") },
      { id: "automation", label: "Open automation", icon: Zap, onSelect: () => go(toAutomation(h.script_id)) },
      { id: "calls", label: watch ? "View runs" : "View calls", icon: List, reason: h.stats?.matched ? undefined : "None in the last 24 hours", onSelect: () => go(activityOf(h, connection)) },
    ],
    place && place.count > 1 ? [
      { id: "up", label: "Move up", icon: ArrowUp, reason: place.at === 0 ? "Already first" : undefined, onSelect: () => place.move(-1) },
      { id: "down", label: "Move down", icon: ArrowDown, reason: place.at === place.count - 1 ? "Already last" : undefined, onSelect: () => place.move(1) },
    ] : [],
  ];
}

function Arrows({ name, place }: { name: string; place: NonNullable<RowProps["place"]> }) {
  return (
    <span className="flex max-md:hidden">
      <IconButton label={`Move ${name} up`} reason={place.at === 0 ? "Already first" : undefined} onClick={() => place.move(-1)}><ArrowUp aria-hidden /></IconButton>
      <IconButton label={`Move ${name} down`} reason={place.at === place.count - 1 ? "Already last" : undefined} onClick={() => place.move(1)}><ArrowDown aria-hidden /></IconButton>
    </span>
  );
}

/** One handler: what it works on, its last day, and a switch. It opens in its place. */
export function HandlerRow(props: RowProps & { connection: string }) {
  const { handler: h, place, open, busy, nameOf, onOpen, onAsk, onTurnOn, connection } = props;
  const name = automationName(h);
  const several = place && place.count > 1 ? place : undefined;
  return (
    <li className="grid gap-2 border-b py-1.5 last:border-b-0">
      <div className="flex min-w-0 flex-wrap items-center gap-1 md:flex-nowrap">
        {several && <span aria-hidden className="w-4 shrink-0 text-center text-muted-foreground">{several.at + 1}</span>}
        <Head handler={h} open={open} nameOf={nameOf} onOpen={onOpen} />
        <span className="flex items-center gap-1 max-md:ml-auto">
          {several && <Arrows name={name} place={several} />}
          <SwitchField alone label={`Turn ${name} on or off`} value={h.enabled} busy={busy} onChange={(on) => (on ? onTurnOn() : onAsk("off"))} />
          <ActionMenu label={`More actions for ${name}`} groups={menuOf(props, connection)} destructive={[{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => onAsk("delete") }]} />
        </span>
      </div>
      <Trouble {...props} />
      {open && <HandlerDetails {...props} />}
    </li>
  );
}

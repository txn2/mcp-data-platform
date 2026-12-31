import { useEffect, useRef } from "react";
import { ChevronDown, ChevronRight, Copy, ExternalLink, List, Pencil, Trash2 } from "lucide-react";

import type { OfHandler } from "@/api/automations/of";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { SwitchField } from "@/components/ui/choice-field";
import { copyText } from "@/lib/copyLink";
import { useHere } from "@/lib/scheduleHere";
import { cn } from "@/lib/utils";
import { ACCESS } from "../endpoints/endpointWords";
import { HANDLER } from "../words";
import type { Ctx } from "./facts";
import { addressOf, isOnCalls, kindName, nameOfHandler, pageOf, sayWhenOf, startsRuns, type May } from "./handlerWords";
import { sayOnlyWhen } from "./projectEvents";
import { activityName, activityOf, Opened } from "./Opened";
import { Troubles } from "./Troubles";

export interface RowDoing {
  onOpen: () => void;
  onTurn: (on: boolean) => void;
  onDelete: () => void;
  onTurnAutomationOn: () => void;
  /** Missing where nothing of it can be changed. */
  onChange?: () => void;
}

interface Props extends RowDoing {
  handler: OfHandler;
  may: May;
  ctx: Ctx;
  open: boolean;
  /** The address of the page asked for this one. */
  asked: boolean;
  busy: boolean;
  /** The automation itself is turned off. */
  off: boolean;
}

/** Below the name: where it works, who can call it, and why it cannot be changed. */
const aboutOf = (h: OfHandler, { why }: May) => [h.only_when?.length && `Only when ${sayOnlyWhen(h)}`, h.environment && `In ${h.environment}`, h.auth_mode && ACCESS[h.auth_mode as keyof typeof ACCESS]?.name, why].filter(Boolean);

function Head({ handler: h, may, open, off, onOpen }: Pick<Props, "handler" | "may" | "open" | "off" | "onOpen">) {
  const here = useHere();
  const Arrow = open ? ChevronDown : ChevronRight;
  const { icon: Icon, name } = HANDLER[h.type];
  const about = aboutOf(h, may);
  const when = sayWhenOf(h, !off && !h.cannot_run, here);
  return (
    <Button type="button" variant="ghost" wrap aria-expanded={open} onClick={onOpen} className="h-auto min-w-0 flex-1 justify-start gap-2 px-1.5 py-1.5 text-left font-normal">
      <Arrow aria-hidden className="mt-0.5 size-4 self-start text-muted-foreground" />
      <Icon aria-hidden className={cn("mt-0.5 size-4.5 self-start text-muted-foreground max-sm:hidden", !h.enabled && "opacity-60")} />
      <span className="grid min-w-0 flex-1 gap-x-4 md:grid-cols-[minmax(0,1fr)_6.5rem_13rem]">
        <span className="min-w-0">
          <span className={cn("line-clamp-3 font-semibold wrap-anywhere", !h.enabled && "text-muted-foreground")}>{nameOfHandler(h)}</span>
          <span className="block text-xs text-muted-foreground wrap-anywhere md:hidden">{[name, when, ...about].filter(Boolean).join(". ")}</span>
          {about.length > 0 && <span className="block text-xs text-muted-foreground wrap-anywhere max-md:hidden">{about.join(". ")}</span>}
        </span>
        <span className="text-muted-foreground max-md:hidden">{name}</span>
        <span className="text-muted-foreground max-md:hidden">{when}</span>
      </span>
    </Button>
  );
}

const answers = (h: OfHandler) => h.type === "form" || h.type === "endpoint";

function addressActions(h: OfHandler): Action[] {
  const page = pageOf(h);
  if (!answers(h)) return [];
  const copy = { id: "copy", label: "Copy the address", icon: Copy, onSelect: () => copyText(addressOf(h), "The address") };
  if (!page?.startsWith("https://")) return [copy];
  return [copy, { id: "page", label: h.type === "form" ? "Open the form" : "Open the page", icon: ExternalLink, onSelect: () => void window.open(page, "_blank", "noopener,noreferrer") }];
}

function whyNoActivity(h: OfHandler): string | undefined {
  if (startsRuns(h.type)) return h.runs?.total ? undefined : "It has not started a run yet";
  return h.calls?.total ? undefined : "There are no calls yet";
}

function menuOf({ handler: h, ctx: { one }, onChange, may }: Props): Action[][] {
  const to = activityOf(h, one);
  return [
    may.change && onChange ? [{ id: "change", label: h.type === "webhook" ? "Move to another environment…" : "Change…", icon: Pencil, onSelect: onChange }] : [],
    [...addressActions(h), ...(to ? [{ id: "activity", label: activityName(h), icon: List, reason: whyNoActivity(h), onSelect: () => one.go(to) }] : [])],
  ];
}

/** Runs name the schedule that started them, so such a schedule stays. */
const whyKept = (h: OfHandler) => (h.type === "schedule" && h.runs?.total ? "It has started runs, and they name it. Turn it off instead." : undefined);

function Ends(props: Props) {
  const { handler: h, may, busy, onTurn, onDelete } = props;
  const name = nameOfHandler(h).slice(0, 80);
  if (h.type === "integration") return <span className="px-2 text-xs text-muted-foreground">Set in Settings</span>;
  return (
    <span className="flex items-center gap-1 max-md:ml-auto">
      <SwitchField alone label={`${name}, on or off`} value={h.enabled} busy={busy} reason={(h.enabled ? may.off : may.on) ? undefined : may.why ?? "Only an administrator can turn it on"} onChange={onTurn} />
      <ActionMenu label={`More actions for ${name}`} groups={menuOf(props)} destructive={may.remove ? [{ id: "delete", label: `Delete the ${kindName(h.type)}…`, icon: Trash2, reason: whyKept(h), onSelect: onDelete }] : []} />
    </span>
  );
}

/** One thing that starts the automation. It opens in its place. */
export function HandlerRow(props: Props) {
  const { handler: h, may, ctx, open, asked, off, onChange, onDelete, onTurnAutomationOn } = props;
  const box = useRef<HTMLLIElement>(null);
  useEffect(() => { if (asked) box.current?.scrollIntoView({ block: "nearest" }); }, [asked]);
  // Its code still checks and changes calls while the automation is off.
  const stopped = off && !isOnCalls(h.type);
  return (
    <li ref={box} className="grid scroll-mt-20 grid-cols-[minmax(0,1fr)] gap-2 border-t py-1.5 first:border-t-0">
      <div className="flex min-w-0 flex-wrap items-center gap-1 md:flex-nowrap">
        <Head {...props} />
        <Ends {...props} />
      </div>
      <Troubles handler={h} may={may} admin={ctx.one.admin} off={stopped} go={ctx.one.go} onChange={onChange ?? onDelete} onDelete={onDelete} onTurnAutomationOn={onTurnAutomationOn} />
      {open && <div className="grid grid-cols-[minmax(0,1fr)] gap-3 pb-2 md:pl-13"><Opened handler={h} may={may} ctx={ctx} onChange={onChange} /></div>}
    </li>
  );
}

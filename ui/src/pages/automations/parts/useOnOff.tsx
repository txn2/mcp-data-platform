import { useState } from "react";

import { bulkHandlers, useAutomationsChanged } from "@/api/automations/list";
import type { HandlerType, NamedAutomation } from "@/api/automations/types";
import { toastWithUndo, type BulkResult } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { HANDLER, quoted, titleOf, whyNot } from "../words";

// Turning what starts automations on and off, with what each of them no longer
// does while it is off.

export interface Switchable {
  id: string;
  type: HandlerType;
  automation: Pick<NamedAutomation, "name" | "display_name">;
  /** "Mondays at 7:00 AM", "/endpoints/stock". */
  what: string;
  on: boolean;
  /** An integration is turned off where it was set up. */
  fixed?: boolean;
  /** A run was due while it was off, and starts at once. */
  due?: boolean;
  /** How much it is used, for one that is turned off. */
  used?: string;
  /** Nothing else starts the automation by itself. */
  last?: boolean;
  /** The reader can turn it off, and not on again. */
  oneWay?: boolean;
}

const EFFECT: Partial<Record<HandlerType, React.ReactNode>> = {
  schedule: "the automation does not start at its times until it is turned on again",
  endpoint: "its address answers “404 Not found”",
  form: "people cannot open or send the form",
  webhook: "events are still stored, but events that arrive while it is off never start it",
  data: "new versions of the file do not start it, also not later",
  project: "what happens in the project while it is off never starts it",
  policy: <b>calls that it would stop or hold for approval go through</b>,
  transform: <b>people get the answers unchanged, also data that it would hide</b>,
  watch: "calls that people make while it is off never start it",
};
/** Without these, something that was stopped or hidden is not any more. */
const GUARDS: HandlerType[] = ["policy", "transform"];
const isAddress = (h: Switchable) => h.type === "endpoint" || h.type === "form";
const low = (text: string) => text.charAt(0).toLowerCase() + text.slice(1);

type Noun = "handler" | "endpoint";
type Asked = { kind: "off" | "due"; list: Switchable[]; all: Switchable[] } | null;

function Kinds({ list }: { list: Switchable[] }) {
  const kinds = [...new Set(list.map((h) => h.type))];
  return <ul className="mt-1 list-disc pl-5">{kinds.map((t) => <li key={t}>{HANDLER[t].name}, {sayCount(list.filter((h) => h.type === t).length)}: {EFFECT[t]}.</li>)}</ul>;
}

function Rest({ all }: { all: Switchable[] }) {
  const off = all.filter((h) => !h.on).length;
  const fixed = all.filter((h) => h.fixed).length;
  if (off + fixed === 0) return null;
  return (
    <p className="mt-2">
      {off > 0 && `${sayCount(off)} ${off === 1 ? "is" : "are"} off already. `}
      {fixed > 0 && `${plural(fixed, "integration")} ${fixed === 1 ? "stays" : "stay"} on. Change ${fixed === 1 ? "it" : "them"} in Settings, Integrations.`}
    </p>
  );
}

interface QuestionProps {
  noun: Noun;
  list: Switchable[];
  all: Switchable[];
  onClose: () => void;
  onYes: () => Promise<void>;
}

const nameOf = (one: Switchable) => (isAddress(one) ? one.what : `this ${low(HANDLER[one.type].name)}`);

/** What stops while one of them is off. */
function OneOff({ one }: { one: Switchable }) {
  return (
    <>
      {!isAddress(one) && <p className="mb-2 wrap-anywhere">{one.what}. It starts {quoted(titleOf(one.automation), 80)}.</p>}
      <p>While it is off, {EFFECT[one.type]}.</p>
      {one.used && <p className="mt-2">{one.used}</p>}
      {one.last && <p className="mt-2">Nothing else starts this automation. It can still be run by hand.</p>}
    </>
  );
}

function OffQuestion({ noun, list, all, onClose, onYes }: QuestionProps) {
  const one = all.length === 1 ? list[0] : undefined;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Turn off ${one ? nameOf(one) : plural(list.length, noun)}?`}
      description={
        <>
          {one ? <OneOff one={one} /> : <><p>While they are off:</p><Kinds list={list} /><Rest all={all} /></>}
          <p className="mt-2">{list.some((h) => h.oneWay) ? <b>Only an administrator can turn it on again.</b> : `You can turn ${list.length === 1 ? "it" : "them"} on again at any time.`}</p>
        </>
      }
      destructive={list.some((h) => GUARDS.includes(h.type))}
      confirmLabel="Turn off"
      busyLabel="Turning off…"
      onConfirm={onYes}
    />
  );
}

function DueQuestion({ list, onClose, onYes }: QuestionProps) {
  const due = list.filter((h) => h.due);
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={list.length === 1 ? "Turn on and run once?" : `Turn on ${plural(list.length, "handler")}?`}
      description={<p>{due.length === 1 ? `${quoted(titleOf(due[0]!.automation), 80)} missed a planned time while its schedule was paused. It runs once now, and then at its times again.` : `${plural(due.length, "automation")} missed a planned time while the schedules were paused. Each runs once now, and then at its times again.`}</p>}
      confirmLabel="Turn on and run once"
      busyLabel="Turning on…"
      onConfirm={onYes}
    />
  );
}

function sayOnce(due: number, one: boolean): string {
  if (due === 0) return "";
  if (due > 1) return `. ${plural(due, "automation")} run once now`;
  return `. ${one ? "It" : "One automation"} runs once now`;
}

const sayOne = (h: Switchable) => (isAddress(h) ? h.what : `The ${low(HANDLER[h.type].name)} of ${quoted(titleOf(h.automation), 40)}`);

function said(noun: Noun, all: Switchable[], list: Switchable[], on: boolean, { applied, skipped }: BulkResult): string {
  const word = on ? "on" : "off";
  const once = on ? sayOnce(list.filter((h) => h.due && applied.includes(h.id)).length, all.length === 1) : "";
  if (all.length === 1 && applied.length === 1) return `${sayOne(list[0]!)} is ${word}${once}`;
  const rest = all.length - applied.length;
  const why = skipped[0] ? `: ${skipped[0].reason}` : "";
  return `${plural(applied.length, noun)} turned ${word}${once}${rest > 0 ? `. ${plural(rest, "other")} ${rest === 1 ? "was" : "were"} not changed${why}` : ""}`;
}

/** Turns them on or off, and asks before something is lost by it. */
export function useOnOff(noun: Noun) {
  const after = useAutomationsChanged();
  const [asked, setAsked] = useState<Asked>(null);
  const [busy, setBusy] = useState<string[]>([]);
  const put = async (all: Switchable[], list: Switchable[], on: boolean) => {
    setBusy(list.map((h) => h.id));
    try {
      const result = (await bulkHandlers(on ? "enable" : "disable", list.map((h) => h.id))) as BulkResult;
      await after();
      const back = () => bulkHandlers(on ? "disable" : "enable", result.applied);
      const canUndo = result.applied.length > 0 && !list.some((h) => h.oneWay);
      toastWithUndo(said(noun, all, list, on, result), canUndo ? back : undefined, after);
    } finally {
      setBusy([]);
    }
  };
  const turn = (all: Switchable[], on: boolean) => {
    const list = all.filter((h) => !h.fixed && h.on !== on);
    if (list.length === 0) return toast({ text: `None of the selected ${noun}s can be turned ${on ? "on" : "off"}.` });
    if (!on) return setAsked({ kind: "off", list, all });
    if (list.some((h) => h.due)) return setAsked({ kind: "due", list, all });
    put(all, list, on).catch((err) => toast({ text: `Nothing was changed. ${whyNot(err)}` }));
  };
  const close = () => setAsked(null);
  const Question = asked?.kind === "due" ? DueQuestion : OffQuestion;
  const question = asked && <Question noun={noun} list={asked.list} all={asked.all} onClose={close} onYes={() => put(asked.all, asked.list, asked.kind === "due").then(close)} />;
  return { turn, question, busy };
}

import { useState, type ReactNode } from "react";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { addHandler, changeHandler, readHandler, useAutomationChoices, useHandlerChange, type AutomationChoice, type CallHandlerKind, type ConnectionHandler, type ScriptParam } from "@/api/admin/hooks/connectionHandlers";
import { changedSince, newerVersion, type NewerVersion } from "@/api/changes";
import { useNames } from "@/api/portal/hooks/names";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { toast } from "@/lib/toast";
import { sayNewer } from "@/pages/automations/parts/SavedSince";
import { approvalOf, draftOf, sentOf, type HandlerDraft } from "./draft";
import { AutomationField } from "./AutomationField";
import { MatchFields } from "./MatchFields";
import { KindFields } from "./KindFields";
import { ValueFields } from "./ValueFields";
import { VersionField } from "./VersionField";
import { WhatItDoes } from "./WhatItDoes";
import { automationName, HANDLER_KINDS, sayCannot, whatChanged } from "./words";

export interface FormProps {
  kind: CallHandlerKind;
  connection: ListedConnection;
  d: HandlerDraft;
  set: (part: Partial<HandlerDraft>) => void;
}

export const LEADS: Partial<Record<CallHandlerKind, { title: string; text: string }>> = {
  transform: { title: "The code can read everything that you can read.", text: "Everyone selected below sees the data it adds to a response, even without access to the source." },
  watch: { title: "The run receives the request and the response.", text: "Only administrators can open these runs." },
};

/** The version that runs now, and the newest one. */
export interface Versions {
  runs: number;
  newest: number;
}

function versionsOf(h?: ConnectionHandler, chosen?: AutomationChoice | null): Versions | null {
  if (h) return { runs: h.running_version ?? 0, newest: Math.max(h.automation.version, h.waiting_version ?? 0) };
  // An approved version that is not written for this cannot be used, so the newest one has to be approved.
  return chosen ? { runs: chosen.running_defines ? chosen.running_version : 0, newest: chosen.version } : null;
}

function useSaving(kind: CallHandlerKind, h: ConnectionHandler | undefined, { onSaved, onNewer, onClash }: { onSaved: (id: string) => void; onNewer: (newer: NewerVersion) => void; onClash: (error: Error) => void }) {
  const change = useHandlerChange();
  const { one } = HANDLER_KINDS[kind];
  const save = (send: () => Promise<ConnectionHandler>) => {
    let made: ConnectionHandler | undefined;
    change.mutate(async () => { made = await send(); }, {
      onSuccess: () => {
        const waits = made && !made.running_version;
        const done = h ? "The changes were saved." : `The ${one} was added.`;
        toast({ text: waits ? `${done} No version is approved yet. ${sayCannot(made!)} until then.` : `${done} It applies from the next call.` });
        onSaved(made?.handler ?? "");
      },
      onError: (e) => {
        const newer = newerVersion(e);
        if (newer) onNewer(newer);
        else if (changedSince(e)) onClash(e);
      },
    });
  };
  const asks = newerVersion(change.error) !== null || changedSince(change.error) !== null;
  return { save, busy: change.isPending, error: asks ? null : change.error };
}

interface Props {
  kind: CallHandlerKind;
  handler?: ConnectionHandler;
  connection: ListedConnection;
  /** The name of the connection as its calls have it. */
  calls: string;
  go: (path: string) => void;
  onClose: () => void;
  onSaved: (id: string) => void;
}

/** Adds a policy, a transform or a watch to a connection, or changes one. */
export const HandlerSheet = (props: Props) => (props.handler ? <Change {...props} handler={props.handler} /> : <Add {...props} />);

function Add(props: Props) {
  const { kind, calls } = props;
  const [chosen, setChosen] = useState<AutomationChoice | null>(null);
  const { one } = HANDLER_KINDS[kind];
  return (
    <Window
      {...props}
      words={{ title: `Add ${one}`, about: props.connection.name, save: `Add ${one}` }}
      params={chosen?.parameters ?? []}
      automation={chosen?.id ?? ""}
      versions={versionsOf(undefined, chosen)}
      send={(d, params, approval) => addHandler(chosen?.id ?? "", { ...sentOf(kind, calls, d, params), ...approval })}
      first={(set) => <AutomationField kind={kind} chosen={chosen} onChange={(automation) => { setChosen(automation); set({ automation: automation?.id ?? null, args: {} }); }} />}
    />
  );
}

function Change(props: Props & { handler: ConnectionHandler }) {
  const { kind, handler: h } = props;
  const known = useAutomationChoices(kind, h.automation.name);
  return (
    <Window
      {...props}
      calls={h.connection}
      words={{ title: `Edit ${HANDLER_KINDS[kind].one}`, about: automationName(h), save: "Save" }}
      params={known.data?.scripts.find((s) => s.id === h.script_id)?.parameters ?? []}
      automation={h.script_id}
      versions={versionsOf(h)}
      send={(d, params, approval, version) => changeHandler(h.handler, { ...sentOf(kind, h.connection, d, params), ...approval }, version)}
    />
  );
}

interface WindowProps extends Props {
  words: { title: string; about: string; save: string };
  params: ScriptParam[];
  automation: string;
  versions: Versions | null;
  send: (d: HandlerDraft, params: ScriptParam[], approval: ReturnType<typeof approvalOf>, version?: string) => Promise<ConnectionHandler>;
  /** What is asked before the calls. */
  first?: (set: FormProps["set"]) => ReactNode;
}

/** The version that the form offers to approve: the newest when it was opened, or the one that was saved since. */
function useOffered(versions: Versions | null, automation: string) {
  const [since, setSince] = useState<{ automation: string; newer: NewerVersion } | null>(null);
  const newer = since?.automation === automation ? since.newer : null;
  const now = versions && newer ? { ...versions, newest: newer.latest_version } : versions;
  const offered = now && now.runs !== now.newest ? now.newest : null;
  return { newer, now, offered, setNewer: (n: NewerVersion) => setSince({ automation, newer: n }) };
}

/** The handler that the form goes on from. A new one has none. */
interface Stand {
  version: string;
  h?: ConnectionHandler;
}

const standOf = (h?: ConnectionHandler): Stand => ({ version: h?.version ?? "", h });

/** Notices that somebody else changed the handler while the form was open. */
function useClash(handler: ConnectionHandler | undefined, calls: string, onTheirs: (h: ConnectionHandler) => void) {
  const [gone, setGone] = useState("");
  const names = useNames(handler?.users ?? []);
  const { based, caught, note } = useSavedFirst<Stand>({
    start: standOf(handler),
    read: async () => {
      const h = await readHandler(calls, handler!.handler);
      if (!h) throw new Error("another person deleted it while you were editing.");
      return standOf(h);
    },
    differ: (was, now) => whatChanged(was.h!, now.h!, (email) => names[email.toLowerCase()] ?? email),
    onTheirs: ({ h }) => onTheirs(h!),
  });
  const onClash = (e: Error) => { setGone(""); caught(e).catch((why: Error) => setGone(why.message)); };
  return { version: based.version || undefined, note, gone, onClash };
}

const sayFailure = (kind: CallHandlerKind, why: string, newer: NewerVersion | null) => (why ? `The ${HANDLER_KINDS[kind].one} could not be saved: ${why}` : newer && sayNewer(newer));

function Window({ kind, handler, connection, calls, go, onClose, onSaved, words, params, automation, versions, send, first }: WindowProps) {
  const [start] = useState(() => draftOf(kind, handler));
  const [d, setD] = useState(start);
  const set = (part: Partial<HandlerDraft>) => setD((now) => ({ ...now, ...part }));
  const { newer, setNewer, now, offered } = useOffered(versions, automation);
  const clash = useClash(handler, connection.name, (h) => { setD(draftOf(kind, h)); });
  const { save, busy, error } = useSaving(kind, handler, {
    onClash: clash.onClash,
    onSaved: (id) => { onClose(); onSaved(id); },
    // The word given for the version before does not count for this one.
    onNewer: (n) => { setNewer(n); set({ approve: false }); },
  });
  const form: FormProps = { kind, connection, d, set };
  const lead = LEADS[kind];
  return (
    <Sheet
      open
      kind="side"
      wide
      title={words.title}
      about={words.about}
      onClose={onClose}
      dirty={d !== start}
      busy={busy}
      onSubmit={() => save(() => send(d, params, approvalOf(d, offered), clash.version))}
      failure={clash.note || sayFailure(kind, error?.message || clash.gone, d.approve ? null : newer)}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={clash.note ? "Choose which values to keep first." : undefined} busy={busy && "Saving…"}>{words.save}</Button></>}
    >
      {lead && <Note title={lead.title}>{lead.text}</Note>}
      {first?.(set)}
      <MatchFields {...form} />
      <KindFields {...form} />
      <ValueFields params={params} values={d.args} onChange={(args) => set({ args })} />
      {now && <VersionField {...form} versions={now} newer={newer} automation={automation} go={go} />}
      <WhatItDoes {...form} calls={calls} />
    </Sheet>
  );
}

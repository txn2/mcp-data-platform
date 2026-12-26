import { useState } from "react";

import type { CallHandlerKind } from "@/api/admin/hooks/connectionHandlers";
import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { useConnectionsLike, type TryAsked } from "@/api/automations/callTry";
import type { HandlerSettings, OfHandler } from "@/api/automations/of";
import { useNames } from "@/api/portal/hooks/names";
import { Note } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { approvalOf, argsOf, choiceOf, draftOf, missingIn, sentOf, type HandlerDraft } from "@/pages/connections/handlers/draft";
import { LEADS, type FormProps as ConnectionForm } from "@/pages/connections/handlers/HandlerSheet";
import { KindFields } from "@/pages/connections/handlers/KindFields";
import { MatchFields } from "@/pages/connections/handlers/MatchFields";
import { ValueFields } from "@/pages/connections/handlers/ValueFields";
import { VersionField } from "@/pages/connections/handlers/VersionField";
import { WhatItDoes } from "@/pages/connections/handlers/WhatItDoes";
import { sayWho } from "@/pages/connections/handlers/words";
import type { One } from "../../page/useOne";
import { sayNewer } from "../../parts/SavedSince";
import { useReadVersion } from "../../parts/useReadVersion";
import { kindName, nameOfHandler } from "../handlerWords";
import { SaysWhatItDoes } from "../SaysWhatItDoes";
import { asOnConnection, asParams, patternProblem, unknownConnection, versionsOf } from "./callDraft";
import { ConnectionFields, nameOfWhere, useLike, type Where } from "./ConnectionFields";
import type { FormProps } from "./HandlerForm";
import { HandlerWindow } from "./HandlerWindow";
import { TryCalls } from "./TryCalls";
import { useSaveHandler, type Said } from "./useSaveHandler";

// A policy checks calls, a transform changes their answers, and a watch runs
// after them (#3414). Only administrators open this form.

const WHILE_OFF: Record<CallHandlerKind, string> = {
  policy: "The policy checks calls all the same. To stop it, turn off the policy itself.",
  transform: "The transform changes answers all the same. To stop it, turn off the transform itself.",
  watch: "You can save this. Nothing runs until the automation is on again.",
};

function Lead({ one, kind }: { one: One; kind: CallHandlerKind }) {
  if (!one.full.contract.enabled) return <Note tone="warn" title="The automation is turned off.">{WHILE_OFF[kind]}</Note>;
  const lead = LEADS[kind];
  return lead ? <Note title={lead.title}>{lead.text}</Note> : null;
}

/** The sentence and the count for one connection, and the sentence alone for several. */
function Summary({ form, where, many }: { form: ConnectionForm; where: string; many: boolean }) {
  const { kind, d } = form;
  const choice = choiceOf(d);
  const names = useNames(choice.users);
  if (!many) return <WhatItDoes {...form} calls={where} />;
  if (missingIn(d).length > 0) return null;
  return (
    <Note tone={d.who === "all" ? "warn" : "plain"} title="What it will do">
      <SaysWhatItDoes handler={{ ...choice, type: kind, enabled: true, connection: where } as unknown as OfHandler} nameOf={(email) => names[email.toLowerCase()] ?? email} />
      {d.who === "all" && <p><b>It works for everyone who uses these connections,</b> also for administrators and automations.</p>}
    </Note>
  );
}

const PARTS: Said = [
  ["Calls", nameOfHandler],
  ["Only when", (h) => (h.conditions ?? []).map((c) => `${c.name} is ${c.equals}`).join(", ")],
  ["Whose calls", (h) => sayWho({ personas: h.personas, users: h.users }, (email) => email)],
  ["Protected fields", (h) => (h.protected ?? []).join(", ")],
  ["Longest time", (h) => `${(h.timeout_ms ?? 0) / 1000} seconds`],
  ["Values for the code", (h) => JSON.stringify(h.args ?? {})],
];

const whereOf = (connection = ""): Where => (connection.includes("*") ? { mode: "like", one: "", like: connection } : { mode: "one", one: connection, like: "" });

/** The connection whose operations are offered: the chosen one, or the first that fits. */
function useKnown(where: Where): { known?: ListedConnection; many: boolean } {
  const like = useLike(where)?.fit;
  // A handler that is changed has only the name of its connection.
  const named = useConnectionsLike(where.mode === "one" && !where.known ? where.one : "").data?.fit;
  const name = nameOfWhere(where);
  if (!name || patternProblem(name)) return { many: false };
  const first = (fit?: ListedConnection[]) => fit && (fit[0] ?? unknownConnection(name));
  return where.mode === "like" ? { many: true, known: first(like) } : { many: false, known: where.known ?? first(named) };
}

function sayDone(kind: CallHandlerKind, { running_version: running }: OfHandler, changed: boolean, version: number, off: boolean): string {
  const done = changed ? "Saved" : `The ${kind} is added`;
  if (running === 0) return `${done}. It works when version ${sayCount(version)} is approved`;
  return kind === "watch" && off ? done : `${done}. It works on the next call`;
}

const triedWith = (kind: CallHandlerKind, connection: string, d: HandlerDraft, sent: HandlerSettings, id?: string): TryAsked => ({
  kind, connection, handler: id, ...choiceOf(d), args: sent.args ?? {}, timeout_ms: sent.timeout_ms, on_failure: sent.on_failure, items_path: sent.items_path, approve: d.approve,
});

function useCallDraft({ one, of, type, now, onClose }: FormProps) {
  const kind = type as CallHandlerKind;
  const params = asParams(one.full.contract.params);
  const { runs, newest } = versionsOf(one, of);
  const read = useReadVersion(one.id, newest);
  const versions = { runs, newest: read.version };
  const draftFrom = (h?: OfHandler): HandlerDraft => ({ ...draftOf(kind, h && asOnConnection(h, one.id)), automation: one.id, approve: !h && versions.runs !== versions.newest });
  const [start] = useState(() => ({ d: draftFrom(now), where: whereOf(now?.connection) }));
  const [d, setD] = useState(start.d);
  const [where, setWhere] = useState(start.where);
  const name = nameOfWhere(where);
  const saving = useSaveHandler({
    automation: one.id, now, parts: PARTS, onClose,
    onTheirs: (theirs) => { setD(draftFrom(theirs)); setWhere(whereOf(theirs.connection)); },
    // The word given for the version before does not approve the new one.
    onNewer: (err) => read.caught(err) && (set({ approve: false }), true),
    say: (saved) => sayDone(kind, saved, Boolean(now), versions.newest, !one.full.contract.enabled),
  });
  const set = (part: Partial<HandlerDraft>) => setD((was) => ({ ...was, ...part }));
  const sent = { ...sentOf(kind, name, d, params), ...approvalOf(d, runs === read.version ? null : read.version) } as HandlerSettings;
  const send = () => { if (name && !patternProblem(name) && missingIn(d).length === 0) saving.save(sent); };
  return { kind, params, versions, newer: read.newer, d, set, where, setWhere, name, sent, send, saving, dirty: d !== start.d || where !== start.where };
}

/** Everything that is asked once a connection is chosen. */
function OfConnection({ one, of, now, draft, form, many }: Omit<FormProps, "type" | "onClose"> & { draft: ReturnType<typeof useCallDraft>; form: ConnectionForm; many: boolean }) {
  const { kind, params, versions, newer, d, set, name, sent } = draft;
  return (
    <>
      <MatchFields {...form} />
      <KindFields {...form} />
      {params.some((p) => !p.bind) && <h3 className="text-base font-semibold">Values for the code</h3>}
      <ValueFields params={params} values={d.args} onChange={(args) => set({ args })} />
      <VersionField {...form} versions={versions} newer={newer} automation={one.id} go={one.go} />
      <Summary form={form} where={name} many={many} />
      {of.environments.length > 0 && <p className="text-xs text-muted-foreground">It runs in the last environment of the application, with the connections and secrets of that environment.</p>}
      {kind === "watch" && <p className="text-xs text-muted-foreground">At most 100 runs wait. More calls than that are listed as skipped.</p>}
      {missingIn(d).length === 0 && <TryCalls one={one} asked={triedWith(kind, name, d, { ...sent, args: argsOf(d.args, params) }, now?.handler)} />}
    </>
  );
}

const sayFailure = ({ saving, newer, d }: ReturnType<typeof useCallDraft>) => saving.failure || (newer && !d.approve ? sayNewer(newer) : "");

export function CallForm(props: FormProps) {
  const { one, type, now, onClose } = props;
  const draft = useCallDraft(props);
  const { kind, d, set, where, setWhere, send, saving, dirty } = draft;
  const { known, many } = useKnown(where);
  return (
    <HandlerWindow one={one} type={type} now={now} dirty={dirty} busy={saving.busy} failure={sayFailure(draft)} clash={saving.clash} onClose={onClose} onSave={send}>
      <Lead one={one} kind={kind} />
      <ConnectionFields value={where} onChange={setWhere} />
      {known
        ? <OfConnection {...props} draft={draft} form={{ kind, connection: known, d, set }} many={many} />
        : <p className="text-xs text-muted-foreground">Choose the connection of the {kindName(type)} first. Its operations are offered then.</p>}
    </HandlerWindow>
  );
}

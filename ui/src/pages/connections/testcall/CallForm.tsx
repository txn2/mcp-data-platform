import { useState } from "react";
import { Activity, FileCode, Play } from "lucide-react";

import { useTools } from "@/api/admin/hooks";
import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { readCall, useRecentCalls, type RecentCall } from "@/api/admin/hooks/connectionHandlers";
import type { OperationDetail } from "@/api/apis/operations";
import { useSharePersonas } from "@/api/portal/hooks";
import { useName, useNames } from "@/api/portal/hooks/names";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { ListField, SegmentField } from "@/components/ui/choice-field";
import { DateTimeField } from "@/components/ui/date-field";
import { Form } from "@/components/ui/form";
import { PickOneField } from "@/components/ui/picker";
import { Loading, Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickItem } from "@/lib/picker";
import { personaItem, usePeopleSource } from "@/lib/pickerPeople";
import { useDebounced } from "@/lib/useDebounced";
import { sayWhen } from "@/lib/values";
import { Inputs } from "@/pages/apis/operations/TryIt";
import { sampleOf } from "@/pages/apis/operations/shape";
import { useOperationSource } from "../handlers/operationSource";
import { argumentsOf, callProblem, emptyDraft, fromArguments, isLine, jsonProblem, objectProblem, TOOLS, typedOf, writtenAs, type CallDraft } from "./draft";

export interface CallProps {
  connection: ListedConnection;
  d: CallDraft;
  set: (part: Partial<CallDraft>) => void;
  /** The chosen operation, once it is read. */
  op?: OperationDetail;
}

/** Fills the form in from a call that was made. */
function useTaking({ connection, d, set }: CallProps) {
  const [from, setFrom] = useState<RecentCall | null>(null);
  const [failed, setFailed] = useState("");
  const take = async (call: RecentCall) => {
    setFailed("");
    const start = { ...emptyDraft(connection.kind), who: call.person, tool: call.tool, at: d.at, answer: "" };
    try {
      const { connection: _connection, ...sent } = (call.values_kept && await readCall(call.id)) || {};
      const known = fromArguments(connection.kind, sent);
      const kept = Object.keys(sent).length > 0;
      const blank = { ...(!kept && writtenAs(connection.kind) === "operation" && { op: { id: call.operation, spec: "" } }) };
      // What the form has no field for is shown as it was sent.
      set({ ...start, ...(typeof known === "string" ? { json: JSON.stringify(sent, null, 2) } : { ...known, ...blank, json: null }) });
      setFrom({ ...call, values_kept: kept });
    } catch (e) {
      setFailed(`This call could not be read: ${(e as Error).message}`);
    }
  };
  return { from, failed, take };
}

function StartFrom(props: CallProps) {
  const { from, failed, take } = useTaking(props);
  const [text, setText] = useState("");
  const read = useRecentCalls(props.connection, useDebounced(text, 200));
  const calls = read.data?.items ?? [];
  const names = useNames([...calls.map((c) => c.person), from?.person]);
  const nameOf = (person: string) => names[person.toLowerCase()] ?? person;
  if (read.data?.all === 0) return null;
  return (
    <div className="grid gap-1.5">
      <PickOneField
        label="Start from a call that was made"
        source={{
          word: ["call", "calls"], placeholder: "Search the calls of the last 7 days", onSearch: setText, loading: read.isPending, failed: read.isError, onRetry: () => void read.refetch(), total: read.data?.total,
          items: calls.map((c): PickItem => ({ id: c.id, name: c.operation, icon: Activity, detail: [`${nameOf(c.person)}, ${sayWhen(new Date(c.at))}`, c.values_kept ? c.line : "What was sent was not kept"].filter(Boolean).join(". ") })),
        }}
        value={null}
        onChange={(id) => { const call = calls.find((c) => c.id === id); if (call) void take(call); }}
      />
      {from && <p role="status" className="text-muted-foreground wrap-anywhere">Filled in from {from.operation} by {nameOf(from.person)}, {sayWhen(new Date(from.at))}.{!from.values_kept && <b> What was sent was not kept, so fill in the values yourself.</b>}</p>}
      {failed && <Note tone="error">{failed}</Note>}
    </div>
  );
}

function Who({ d, set }: CallProps) {
  const personas = (useSharePersonas().data?.personas ?? []).map(personaItem);
  const people = usePeopleSource({}, {}, { after: personas });
  const name = useName(d.who ?? "");
  const known = d.who ? [personas.find((p) => p.id === d.who) ?? { id: d.who, name: name ?? d.who, email: d.who }] : [];
  return (
    <PickOneField
      label="Who makes the call"
      required
      missing="Choose a person or a persona."
      help="Choose a person, or a persona to test for all of its people."
      source={{ ...people, word: ["person or persona", "people and personas"], placeholder: "Search people and personas" }}
      known={known}
      value={d.who}
      onChange={(who) => set({ who })}
    />
  );
}

const lineItem = (text: string): PickItem | null => (isLine(text) ? { id: text.trim(), name: text.trim(), detail: "Typed", icon: FileCode, fresh: "Typed" } : null);

function Operation({ connection, d, set, op }: CallProps) {
  const source = useOperationSource(connection);
  const value = d.op?.id ?? (d.line || null);
  return (
    <>
      <PickOneField
        label="Operation"
        required
        missing="Choose an operation, or type a method and a path."
        source={{ ...source, placeholder: "Search operations, or type POST /path", accept: lineItem, hint: "Or type a method and a path, such as GET /orders/10482." }}
        known={value ? [{ id: value, name: value }] : []}
        value={value}
        onChange={(id) => set({ ...(id && isLine(id) ? { op: null, line: id } : { op: id ? { id, spec: "" } : null, line: "" }), given: {}, typed: null, body: "" })}
      />
      {d.op && (op ? <Inputs op={op} typed={typedOf(d, op)} files={{}} pick={() => () => undefined} set={(id) => (v) => set({ typed: { ...typedOf(d, op), [id]: v } })} /> : <Loading />)}
      {d.line && <TextAreaField label="What is sent" code rows={6} help="As JSON. Leave it empty if the call sends nothing." value={d.body} onChange={(body) => set({ body })} check={jsonProblem} />}
    </>
  );
}

const Sql = ({ d, set }: CallProps) => <TextAreaField label="SQL" required missing="Write the SQL." code rows={6} max={100_000} value={d.sql} onChange={(sql) => set({ sql })} />;

function Query({ d, set }: CallProps) {
  return (
    <>
      <TextAreaField label="Query" required missing="Write the query." code rows={6} max={100_000} value={d.query} onChange={(query) => set({ query })} />
      <TextAreaField label="Variables" code rows={3} max={100_000} help={'As JSON, such as {"id": "4711"}.'} value={d.variables} onChange={(variables) => set({ variables })} check={(v) => objectProblem(v, "the variables")} />
    </>
  );
}

function Tool({ connection, d, set }: CallProps) {
  const own = useTools().data?.tools.filter((t) => t.kind === connection.kind && (connection.kind !== "mcp" || t.connection === connection.name)).map((t) => t.name) ?? [];
  const known = TOOLS[connection.kind];
  if (known) return <SegmentField label={known.label} value={d.tool} onChange={(tool) => set({ tool })} options={known.options} />;
  return <ListField label="Tool" required value={d.tool || null} placeholder="Choose a tool" onChange={(tool) => set({ tool })} options={[...new Set(own)].map((name) => ({ value: name, label: name }))} />;
}

const FORMS = { sql: Sql, query: Query, operation: Operation };

/** What the call sends: in fields, or as one piece of JSON. */
function Sent(props: CallProps) {
  const { connection, d, set } = props;
  const written = writtenAs(connection.kind);
  if (d.json !== null || written === "json") return <TextAreaField label={written === "json" ? "What is sent, as JSON" : "The call as JSON"} required missing="Write the call." code rows={12} value={d.json ?? ""} onChange={(json) => set({ json })} check={(v) => callProblem(connection.kind, v)} />;
  const Fields = FORMS[written];
  return <Fields {...props} />;
}

const WAYS = [{ value: "form", label: "Form" }, { value: "json", label: "JSON" }];

/** Changes between the fields and the JSON, and keeps what was written. */
function WaySwitch({ connection, d, set, op }: CallProps) {
  const [problem, setProblem] = useState("");
  const change = (way: string) => {
    if (way === "json") { setProblem(""); return set({ json: written() }); }
    const wrong = callProblem(connection.kind, d.json ?? "");
    const form = wrong || fromArguments(connection.kind, JSON.parse(d.json ?? "{}") as Record<string, unknown>);
    if (typeof form === "string") return setProblem(form);
    setProblem("");
    set({ ...form, json: null });
  };
  /** A field may hold something that is not JSON yet: then it is left out. */
  const written = () => {
    try {
      return JSON.stringify(argumentsOf(connection.kind, d, op), null, 2);
    } catch {
      return JSON.stringify(argumentsOf(connection.kind, { ...d, body: "", variables: "", typed: null }, op), null, 2);
    }
  };
  if (writtenAs(connection.kind) === "json") return null;
  return <SegmentField label="How to write the call" value={d.json === null ? "form" : "json"} onChange={change} options={WAYS} error={problem || undefined} />;
}

/** An answer like the ones that the operation gives. */
const exampleOf = (op: OperationDetail) => ({ status: 200, body: sampleOf(op.responses.find((r) => r.status.startsWith("2"))?.schema, op.shapes) });

function Answer({ connection, d, set, op }: CallProps) {
  return (
    <div className="grid justify-items-start gap-1.5">
      <TextAreaField
        className="w-full"
        label="An answer to change"
        code
        rows={5}
        max={200_000}
        help={`For transforms: the answer as the portal gets it, as JSON${connection.kind === "api" ? ", with its status and body" : ""}. Without it, the test only says which transforms would work.`}
        value={d.answer}
        onChange={(answer) => set({ answer })}
        check={(v) => objectProblem(v, "the answer")}
      />
      {op && op.kind !== "graphql" && <Button type="button" variant="link" className="px-0" onClick={() => set({ answer: JSON.stringify(exampleOf(op), null, 2) })}>Use an example answer</Button>}
    </div>
  );
}

/** The call to try, in the order in which a person knows it. */
export function CallForm({ busy, onTest, ...props }: CallProps & { busy: boolean; onTest: () => void }) {
  const { d, set } = props;
  return (
    <SectionCard title="The call">
      <Form onSubmit={onTest}>
        <StartFrom {...props} />
        <Who {...props} />
        <WaySwitch {...props} />
        <Sent {...props} />
        <Tool {...props} />
        <DateTimeField label="When" value={d.at} onChange={(at) => set({ at })} help="Leave it empty to test for now. Some handlers decide by the time. Their code gets it in UTC." />
        <Answer {...props} />
        <div className="flex flex-wrap items-center gap-3">
          <Button type="submit" busy={busy && "Testing…"}><Play aria-hidden />Test</Button>
          <span className="text-muted-foreground">Nothing is sent to the service.</span>
        </div>
      </Form>
    </SectionCard>
  );
}

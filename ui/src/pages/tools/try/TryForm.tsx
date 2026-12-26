import { useState } from "react";
import { ChevronDown, ChevronRight, Database, Play } from "lucide-react";

import type { ToolPage } from "@/api/admin/hooks/tools";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { ShowAs } from "@/components/ui/document-parts";
import { Form } from "@/components/ui/form";
import { PickOneField } from "@/components/ui/picker";
import { Note, Say } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { Fact, Facts } from "@/components/ui/values";
import { plural, sayCount } from "@/lib/values";
import type { Arg } from "../args";
import { titleOf } from "../words";
import { ArgFields } from "./ArgFields";
import { isFilled } from "./draft";
import { RunAs } from "./RunAs";
import type { Trying, Values } from "./useTrying";
import { EFFECT_NOTES, labelOf, personaRefused, sayValue } from "./words";
import { Within } from "./Within";

const FOLDED_FROM = 7;
const ASKED = 8;
const CONNECTION = "connection";

function Connection({ tool, arg, trying: { now, change } }: { tool: ToolPage; arg: Arg; trying: Trying }) {
  const value = String(now.values[CONNECTION] ?? "") || null;
  const items = tool.connections.map((name) => ({ id: name, name, icon: Database }));
  return (
    <PickOneField
      label="Connection"
      help={arg.about || undefined}
      required={arg.needed}
      missing="Choose a connection."
      empty={arg.needed ? undefined : "The default connection"}
      source={{ word: ["connection", "connections"], placeholder: "Search connections", items }}
      known={value ? [{ id: value, name: value, icon: Database }] : []}
      value={value}
      onChange={(id) => change({ values: { ...now.values, [CONNECTION]: id ?? "" } })}
    />
  );
}

/** Some of the arguments in their order, with the connection as a choice. */
function Some({ of, own, tool, trying }: { of: Arg[]; own?: Arg; tool: ToolPage; trying: Trying }) {
  const { now, change } = trying;
  const part = (list: Arg[]) => <ArgFields args={list} values={now.values} onChange={(values) => change({ values })} needed />;
  const at = own ? of.indexOf(own) : -1;
  if (!own || at < 0) return part(of);
  return <>{part(of.slice(0, at))}<Connection tool={tool} arg={own} trying={trying} />{part(of.slice(at + 1))}</>;
}

/** Many optional arguments, folded. */
function Folded({ of, tool, trying }: { of: Arg[]; tool: ToolPage; trying: Trying }) {
  const [open, setOpen] = useState(false);
  const set = of.filter((a) => isFilled(a, trying.now.values[a.name])).length;
  const Chevron = open ? ChevronDown : ChevronRight;
  return (
    <>
      <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={open} onClick={() => setOpen(!open)}><Chevron aria-hidden />{sayCount(of.length)} optional values{set > 0 && `, ${sayCount(set)} set`}</Button>
      <div hidden={!open} className="grid grid-cols-[minmax(0,1fr)] gap-5 [&[hidden]]:hidden"><Within onReveal={() => setOpen(true)}><Some of={of} tool={tool} trying={trying} /></Within></div>
    </>
  );
}

/** The needed arguments, then the others, each in the order of the schema. */
function Fields({ tool, trying }: { tool: ToolPage; trying: Trying }) {
  const { args } = trying;
  const own = tool.connections.length > 0 ? args.find((a) => a.name === CONNECTION && a.kind === "text") : undefined;
  const others = args.filter((a) => !a.needed);
  // The connection stays in sight when the others are folded.
  const rest = others.filter((a) => a !== own);
  const folds = rest.length >= FOLDED_FROM;
  const shown = [...args.filter((a) => a.needed), ...(folds ? others.filter((a) => a === own) : others)];
  return (
    <>
      <Some of={shown} own={own} tool={tool} trying={trying} />
      {folds && <Folded of={rest} tool={tool} trying={trying} />}
    </>
  );
}

function ValuesToSend({ values }: { values: Values }) {
  const all = Object.entries(values);
  if (all.length === 0) return null;
  return (
    <Facts>
      {all.slice(0, ASKED).map(([k, v]) => <Fact key={k} label={labelOf(k)}><span className="line-clamp-4 wrap-anywhere">{sayValue(v)}</span></Fact>)}
      {all.length > ASKED && <Fact label="And">{plural(all.length - ASKED, "other value")}</Fact>}
    </Facts>
  );
}

function NoConnection({ tool, go }: { tool: ToolPage; go: (path: string) => void }) {
  const [title, text] = tool.kind === "trino" ? ["There is no database to run this on", "Add a connection to a database first."] : ["There is no connection to run this on", "Add a connection of this kind first."];
  return <SectionCard title="Values"><Say small icon={Database} title={title} actions={<Button type="button" onClick={() => go("/admin/connections")}>Go to Connections</Button>}>{text}</Say></SectionCard>;
}

function Asking({ tool, trying, onClose }: { tool: ToolPage; trying: Trying; onClose: () => void }) {
  const values = trying.values();
  const persona = tool.access.find((a) => a.persona === trying.now.persona)?.name;
  const where = String(values[CONNECTION] ?? "") || tool.connection || "the platform";
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Run “${titleOf(tool)}”?`}
      description={<><p>It can change or delete data in {where}, and the portal cannot undo it. It runs with {persona ? `the rights of ${persona}` : "your own access"}.</p><ValuesToSend values={values} /></>}
      confirmLabel="Run it"
      cancelLabel="Do not run it"
      destructive
      onConfirm={() => { onClose(); void trying.run(); }}
    />
  );
}

/** The values, as fields or as one text. */
function ValuesOf({ tool, trying }: { tool: ToolPage; trying: Trying }) {
  const { args, now, writeJson, problem } = trying;
  if (args.length === 0) return <p>This tool takes no arguments.</p>;
  if (now.json === null) return <Fields tool={tool} trying={trying} />;
  return <TextAreaField label="Values as JSON" required missing="Write the values as one object, in { }." code rows={14} value={now.json} onChange={writeJson} error={problem} />;
}

function Buttons({ asks, trying }: { asks: boolean; trying: Trying }) {
  if (trying.running) return <div><Button key="stop" type="button" variant="outline" onClick={trying.stop}>Stop waiting</Button></div>;
  const nothing = trying.now.persona === null && Object.keys(trying.values()).length === 0;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button key="run" type="submit"><Play aria-hidden />{asks ? "Run…" : "Run"}</Button>
      {(!nothing || trying.now.json !== null) && <Button type="button" variant="link" className="px-1" onClick={() => trying.fill({}, null, "The values are cleared")}>Clear the values</Button>}
    </div>
  );
}

/** The values to send, whose rights the run has, and the button that runs it. */
export function TryForm({ tool, trying, go }: { tool: ToolPage; trying: Trying; go: (path: string) => void }) {
  const [asking, setAsking] = useState(false);
  const { args, now } = trying;
  const asks = tool.effect === "changes";
  const note = EFFECT_NOTES[tool.effect];
  if (tool.connection_chosen && tool.connections.length === 0) return <NoConnection tool={tool} go={go} />;
  const submit = () => {
    // The field of the persona says why.
    if (trying.running || !trying.jsonIsRight() || (now.persona !== null && personaRefused(tool, trying.values()))) return;
    if (asks) setAsking(true);
    else void trying.run();
  };
  return (
    <SectionCard title="Values" action={args.length > 0 ? <ShowAs label="How to write the values" value={now.json === null ? "form" : "json"} onChange={(v) => trying.asJson(v === "json")} options={[{ value: "form", label: "Form" }, { value: "json", label: "JSON" }]} /> : undefined}>
      <Form onSubmit={submit}>
        <ValuesOf tool={tool} trying={trying} />
        <RunAs tool={tool} values={trying.values()} value={now.persona} onChange={(persona) => trying.change({ persona })} />
        {note && <Note tone={asks ? "warn" : "plain"} title={note.title}>{note.text}</Note>}
        <Buttons asks={asks} trying={trying} />
      </Form>
      {asking && <Asking tool={tool} trying={trying} onClose={() => setAsking(false)} />}
    </SectionCard>
  );
}

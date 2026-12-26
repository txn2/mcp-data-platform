import * as React from "react";

import type { CallAnswer, OperationDetail } from "@/api/apis/operations";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { NumberField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { SecretField } from "@/components/ui/secret-field";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { UploadField } from "@/components/ui/upload-field";
import type { Picked } from "@/lib/upload";
import { nameOf } from "./OperationList";
import { BODY, checkJson, checkPath, givenOf, startOf, tryFieldsOf, VARIABLES, writesBody, type TryField, type Typed } from "./tryFields";
import type { Given, OperationUse } from "./use";

type Trying = NonNullable<ReturnType<NonNullable<OperationUse["tryIt"]>>>;

const FILE_RULES = { maxSize: 100 * 1024 * 1024 };
const WHOLE_FILE = "file";

/** A window that takes the values and sends the call. Before one that changes data it says so. */
export function TryIt({ op, trying, given, onClose, onSending, onAnswer }: {
  op: OperationDetail;
  trying: Trying;
  given?: Given;
  onClose: () => void;
  onSending: (given: Given) => void;
  /** How it ended: the answer, or why the call did not leave the portal. */
  onAnswer: (answer: CallAnswer | Error) => void;
}) {
  const [start] = React.useState(() => startOf(op, given));
  const [typed, setTyped] = React.useState<Typed>(start);
  const [files, setFiles] = React.useState<Record<string, Picked>>({});
  const set = (id: string) => (value: string) => setTyped((now) => ({ ...now, [id]: value }));
  const pick = (id: string) => (file: Picked | null) => setFiles(({ [id]: _, ...rest }) => (file ? { ...rest, [id]: file } : rest));
  const send = () => {
    const now = givenOf(op, typed, files);
    onSending(now);
    trying.send(now).then(onAnswer, (e: Error) => onAnswer(e));
    onClose();
  };
  const changed = Object.keys(files).length > 0 || Object.keys(typed).some((k) => typed[k] !== start[k]);
  return (
    <Sheet
      open
      onClose={onClose}
      title="Try it"
      about={nameOf(op)}
      dirty={changed}
      question={{ title: "Discard this request?", text: "The values you entered will be lost.", leave: "Discard", stay: "Cancel" }}
      onSubmit={send}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">{op.reads ? "Send" : "Send and change data"}</Button></>}
    >
      {op.reads ? <p>This request reads data from {trying.target}. {trying.rules}</p> : <Note tone="warn"><b>This changes real data in {trying.target}.</b> {trying.warns && `${trying.warns} `}It cannot be undone in the portal.</Note>}
      <Inputs op={op} typed={typed} files={files} set={set} pick={pick} />
    </Sheet>
  );
}

interface InputsProps {
  op: OperationDetail;
  typed: Typed;
  files: Record<string, Picked>;
  set: (id: string) => (value: string) => void;
  pick: (name: string) => (file: Picked | null) => void;
}

/** A field for each value that a call sends. */
export function Inputs({ op, typed, files, set, pick }: InputsProps) {
  return (
    <>
      {tryFieldsOf(op).map((f) => f.kind === "File"
        ? <UploadField key={f.id} label={f.name} help={f.description} required={f.required} rules={FILE_RULES} value={files[f.name] ?? null} onChange={pick(f.name)} />
        : <Value key={f.id} field={f} value={typed[f.id] ?? ""} onChange={set(f.id)} />)}
      {op.kind === "graphql" && <TextAreaField label="Values (JSON)" code rows={8} required value={typed[VARIABLES] ?? ""} onChange={set(VARIABLES)} check={(v) => checkJson(v, true)} />}
      {writesBody(op) && <BodyField op={op} value={typed[BODY] ?? ""} onChange={set(BODY)} />}
      {op.body?.as === "file" && <UploadField label="File" required={op.body.required} rules={FILE_RULES} value={files[WHOLE_FILE] ?? null} onChange={pick(WHOLE_FILE)} />}
    </>
  );
}

function BodyField({ op, value, onChange }: { op: OperationDetail; value: string; onChange: (v: string) => void }) {
  const { as, required } = op.body!;
  if (as === "text") return <TextAreaField label="Body (text)" code rows={8} required={required} value={value} onChange={onChange} />;
  return <TextAreaField label="Body (JSON)" code rows={10} required={required} help="This is an example. Replace the values. They are described under “Request”." value={value} onChange={onChange} check={(v) => checkJson(v)} />;
}

/** The choice that leaves a value out. */
const NOT_SENT = "-";

function Value({ field, value, onChange }: { field: TryField; value: string; onChange: (value: string) => void }) {
  const { name, kind, required, description, choices, secret, place } = field;
  const shared = { label: name, help: description, required };
  if (secret) return <SecretField {...shared} stored={false} value={value} onChange={(v) => onChange(v ?? "")} />;
  if (choices) return <Choice {...shared} yesNo={kind === "Yes or no"} choices={choices} value={value} onChange={onChange} />;
  if (kind === "Whole number" || kind === "Number") return <NumberField {...shared} plain decimals={kind === "Number"} value={value === "" ? null : Number(value)} onChange={(v) => onChange(v === null ? "" : String(v))} />;
  if (kind === "Date") return <DateField {...shared} value={value} onChange={onChange} />;
  const help = kind.startsWith("List") ? <>{description} Separate values with commas.</> : description;
  return <TextField {...shared} missing="Enter a value." help={help} value={value} onChange={onChange} check={place === "path" ? checkPath : undefined} />;
}

const YES_NO: Record<string, string> = { true: "Yes", false: "No" };

function Choice({ choices, yesNo, value, onChange, ...shared }: { label: string; help?: string; required: boolean; choices: string[]; yesNo: boolean; value: string; onChange: (value: string) => void }) {
  const options = choices.map((c) => ({ value: c, label: (yesNo && YES_NO[c]) || c }));
  const all = shared.required ? options : [{ value: NOT_SENT, label: "Not sent" }, ...options];
  return <ListField {...shared} value={value || (shared.required ? null : NOT_SENT)} onChange={(v) => onChange(v === NOT_SENT ? "" : v)} options={all} />;
}

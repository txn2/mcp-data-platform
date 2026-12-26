import * as React from "react";
import { ChevronDown, ChevronRight } from "lucide-react";

import type { OperationAnswer, OperationBody, OperationDetail, OperationSource, Parameter } from "@/api/apis/operations";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { Part } from "./Part";
import { fieldsOf, kindOf } from "./shape";
import { Fields, ShapeView, type ShapeOwner } from "./ShapeView";
import { sayStatus } from "./status";

const PLACES: [Parameter["in"], string][] = [["path", "In the path"], ["query", "After the address"], ["argument", "Arguments"], ["header", "In the headers"], ["cookie", "In a cookie"]];

/** What has to be sent: the values, by where they go, and the body. */
export function WhatToSend({ op, source, vendor }: { op: OperationDetail; source: OperationSource; /** Somebody else wrote the description. */ vendor: boolean }) {
  const owner: ShapeOwner = { source, op, shapes: op.shapes };
  const nothing = op.parameters.length === 0 && !op.body;
  return (
    <Part title="What to send">
      {nothing && <p>{/\{/.test(op.path) && vendor ? "The vendor describes nothing that has to be sent." : "Nothing. The address is enough."}</p>}
      {PLACES.map(([place, title]) => <Place key={place} title={title} owner={owner} parameters={op.parameters.filter((p) => p.in === place)} />)}
      {op.body && <Body body={op.body} owner={owner} soap={op.kind === "soap"} vendor={vendor} />}
    </Part>
  );
}

const sub = "text-sm font-semibold";

function Place({ title, owner, parameters }: { title: string; owner: ShapeOwner; parameters: Parameter[] }) {
  if (parameters.length === 0) return null;
  const fields = [...parameters].sort((a, b) => Number(b.required ?? false) - Number(a.required ?? false))
    .map(({ name, schema = {}, required = false, description }) => ({ name, schema, needed: required, description }));
  return <div className="grid min-w-0 gap-1.5"><h4 className={sub}>{title}</h4><Fields owner={owner} fields={fields} label={title} /></div>;
}

const AS: Record<OperationBody["as"], string> = { json: "In the body, as JSON", form: "In the body, as a form", text: "In the body, as text", file: "In the body" };

function Body({ body, owner, soap, vendor }: { body: OperationBody; owner: ShapeOwner; soap: boolean; vendor: boolean }) {
  const title = soap ? "In the body, as XML" : AS[body.as];
  const fields = fieldsOf(body.schema, owner.shapes);
  return (
    <div className="grid min-w-0 gap-1.5">
      <h4 className={sub}>{title}{!body.required && <span className="font-normal text-muted-foreground">, optional</span>}</h4>
      {body.description && <p className="wrap-anywhere">{body.description}</p>}
      {fields.length > 0 && !fields.some((f) => f.needed) && <p className="text-muted-foreground">{vendor ? "The vendor" : "The description"} does not say which of these are needed.</p>}
      {fields.length > 0 ? <ShapeView owner={owner} schema={body.schema!} label={title} /> : <p>{body.as === "file" ? "The file itself." : `One value: ${kindOf(body.schema, owner.shapes).toLowerCase()}.`}</p>}
      {soap && <p className="text-muted-foreground">You send JSON. The portal turns it into the XML that this service expects.</p>}
    </div>
  );
}

/** What the service answers, by status. The first is open. */
export function WhatComesBack({ op, source, vendor }: { op: OperationDetail; source: OperationSource; vendor: boolean }) {
  const owner: ShapeOwner = { source, op, shapes: op.shapes };
  return (
    <Part title="What comes back">
      {op.responses.length === 0 && <p>{vendor ? "The vendor does not describe the answer." : "The answer is not described."}</p>}
      {op.responses.map((r, i) => <Answer key={r.status} answer={r} owner={owner} first={i === 0} vendor={vendor} />)}
    </Part>
  );
}

const isGood = (status: string) => /^2/.test(status);

/** What an answer means: the vendor's words, or ours for the portal's own operations. */
const says = ({ status, description }: OperationAnswer, vendor: boolean) => (vendor ? description || sayStatus(status) : sayStatus(status) || description);

function Status({ answer, vendor, kind }: { answer: OperationAnswer; vendor: boolean; kind: string }) {
  const { status } = answer;
  return <><span className={cn("font-semibold", isGood(status) ? "text-ok" : "text-destructive")}>{status === "default" ? "Any other" : status}</span> <span className="font-normal wrap-anywhere">{[says(answer, vendor), kind].filter(Boolean).join(". ")}</span></>;
}

interface AnswerProps {
  answer: OperationAnswer;
  owner: ShapeOwner;
  first: boolean;
  vendor: boolean;
}

function Answer({ answer, owner, first, vendor }: AnswerProps) {
  const { status, schema } = answer;
  // The shape of an error is the same for all of the portal's own operations, and "How to start" shows it.
  const holds = fieldsOf(schema, owner.shapes).length > 0 && (vendor || isGood(status));
  const kind = kindOf(schema, owner.shapes);
  if (status === "") return holds ? <ShapeView owner={owner} schema={schema!} label="The answer" /> : <p>{kind}</p>;
  if (holds) return <Opening answer={answer} owner={owner} first={first} vendor={vendor} />;
  return <h4><Status answer={answer} vendor={vendor} kind={schema && isGood(status) ? kind : ""} /></h4>;
}

function Opening({ answer, owner, first, vendor }: AnswerProps) {
  const [open, setOpen] = React.useState(first);
  const Arrow = open ? ChevronDown : ChevronRight;
  return (
    <section className="grid min-w-0 gap-1.5">
      <h4><Button type="button" variant="ghost" wrap aria-expanded={open} onClick={() => setOpen(!open)} className="-ml-2 justify-start text-left"><Arrow aria-hidden /><span><Status answer={answer} vendor={vendor} kind="" /></span></Button></h4>
      {open && <ShapeView owner={owner} schema={answer.schema!} label={`The answer ${answer.status}`} />}
    </section>
  );
}

import * as React from "react";
import { ChevronDown, ChevronRight } from "lucide-react";

import type { OperationAnswer, OperationBody, OperationDetail, OperationSource, Parameter } from "@/api/apis/operations";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { Part } from "./Part";
import { fieldsOf, kindOf } from "./shape";
import { Fields, ShapeView, type ShapeOwner } from "./ShapeView";
import { sayStatus } from "./status";

const PLACES: [Parameter["in"], string][] = [["path", "Path"], ["query", "Query parameters"], ["argument", "Arguments"], ["header", "Headers"], ["cookie", "Cookies"]];

/** What has to be sent: the values, by where they go, and the body. */
export function WhatToSend({ op, source, vendor }: { op: OperationDetail; source: OperationSource; /** Somebody else wrote the description. */ vendor: boolean }) {
  const owner: ShapeOwner = { source, op, shapes: op.shapes };
  const nothing = op.parameters.length === 0 && !op.body;
  return (
    <Part title="Request fields">
      {nothing && <p>{/\{/.test(op.path) && vendor ? "The API description contains no request parameters." : "No parameters."}</p>}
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

const AS: Record<OperationBody["as"], string> = { json: "Body (JSON)", form: "Body (form)", text: "Body (text)", file: "Body" };

function Body({ body, owner, soap, vendor }: { body: OperationBody; owner: ShapeOwner; soap: boolean; vendor: boolean }) {
  const title = soap ? "Body (XML)" : AS[body.as];
  const fields = fieldsOf(body.schema, owner.shapes);
  return (
    <div className="grid min-w-0 gap-1.5">
      <h4 className={sub}>{title}{!body.required && <span className="font-normal text-muted-foreground">, optional</span>}</h4>
      {body.description && <p className="wrap-anywhere">{body.description}</p>}
      {fields.length > 0 && !fields.some((f) => f.needed) && <p className="text-muted-foreground">{vendor ? "The provider" : "The description"} does not specify which of these are required.</p>}
      {fields.length > 0 ? <ShapeView owner={owner} schema={body.schema!} label={title} /> : <p>{body.as === "file" ? "The file." : `A single value: ${kindOf(body.schema, owner.shapes).toLowerCase()}.`}</p>}
      {soap && <p className="text-muted-foreground">Send JSON. The portal converts it to the XML format of this service.</p>}
    </div>
  );
}

/** What the service answers, by status. The first is open. */
export function WhatComesBack({ op, source, vendor }: { op: OperationDetail; source: OperationSource; vendor: boolean }) {
  const owner: ShapeOwner = { source, op, shapes: op.shapes };
  return (
    <Part title="Responses">
      {op.responses.length === 0 && <p>{vendor ? "The provider does not describe the response." : "The response is not described."}</p>}
      {op.responses.map((r, i) => <Answer key={r.status} answer={r} owner={owner} first={i === 0} vendor={vendor} />)}
    </Part>
  );
}

const isGood = (status: string) => /^2/.test(status);

/** What an answer means: the vendor's words, or ours for the portal's own operations. */
const says = ({ status, description }: OperationAnswer, vendor: boolean) => (vendor ? description || sayStatus(status) : sayStatus(status) || description);

function Status({ answer, vendor, kind }: { answer: OperationAnswer; vendor: boolean; kind: string }) {
  const { status } = answer;
  return <><span className={cn("font-semibold", isGood(status) ? "text-ok" : "text-destructive")}>{status === "default" ? "Other" : status}</span> <span className="font-normal wrap-anywhere">{[says(answer, vendor), kind].filter(Boolean).join(". ")}</span></>;
}

interface AnswerProps {
  answer: OperationAnswer;
  owner: ShapeOwner;
  first: boolean;
  vendor: boolean;
}

function Answer({ answer, owner, first, vendor }: AnswerProps) {
  const { status, schema } = answer;
  // The shape of an error is the same for all of the portal's own operations, and "Get started" shows it.
  const holds = fieldsOf(schema, owner.shapes).length > 0 && (vendor || isGood(status));
  const kind = kindOf(schema, owner.shapes);
  if (status === "") return holds ? <ShapeView owner={owner} schema={schema!} label="Response" /> : <p>{kind}</p>;
  if (holds) return <Opening answer={answer} owner={owner} first={first} vendor={vendor} />;
  return <h4><Status answer={answer} vendor={vendor} kind={schema && isGood(status) ? kind : ""} /></h4>;
}

function Opening({ answer, owner, first, vendor }: AnswerProps) {
  const [open, setOpen] = React.useState(first);
  const Arrow = open ? ChevronDown : ChevronRight;
  return (
    <section className="grid min-w-0 gap-1.5">
      <h4><Button type="button" variant="ghost" wrap aria-expanded={open} onClick={() => setOpen(!open)} className="-ml-2 justify-start text-left"><Arrow aria-hidden /><span><Status answer={answer} vendor={vendor} kind="" /></span></Button></h4>
      {open && <ShapeView owner={owner} schema={answer.schema!} label={`Response ${answer.status}`} />}
    </section>
  );
}

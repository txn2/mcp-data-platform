import * as React from "react";
import { Copy, Link, Play, Search } from "lucide-react";

import { useOperation, type OperationDetail, type OperationRef, type OperationSource } from "@/api/apis/operations";
import { MethodBadge } from "@/components/patterns/MethodBadge";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import { useElementWidth } from "@/hooks/useElementWidth";
import { ApiError } from "@/api/admin/client";
import { copyLink } from "@/lib/copyLink";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { AnswerCard, type Call } from "./AnswerCard";
import { nameOf } from "./OperationList";
import { Part } from "./Part";
import { RequestCard } from "./RequestCard";
import { WhatComesBack, WhatToSend } from "./SendAndBack";
import { TryIt } from "./TryIt";
import type { Given, OperationUse } from "./use";

export interface OperationPageProps {
  source: OperationSource;
  op: OperationRef;
  href: string;
  /** What can be done with it. A catalog has no connection to call. */
  use?: OperationUse;
  /** The description was written by somebody else, who may have left things out. */
  vendor: boolean;
  /** Said under the name: whom it is for. */
  about?: (op: OperationDetail) => React.ReactNode;
  /** In place of "Try it", for an operation that is called elsewhere. */
  instead?: (op: OperationDetail) => React.ReactNode;
  /** Says why it is not there, when the address names one that is gone. */
  gone: string;
  onAll: () => void;
  usedBy?: (op: OperationDetail) => React.ReactNode;
  /** The description has several parts, so it says which one this is in. */
  showsPart?: boolean;
  /** The calls that were saved with it are shown. */
  showsSaved?: boolean;
  onNavigate: (path: string) => void;
}

/** One operation: what it does, what to send, what comes back, and a request that works. */
export function OperationPage(props: OperationPageProps) {
  const { source, op, gone, onAll } = props;
  const { data, error, refetch } = useOperation(source, op);
  if (data) return <Loaded {...props} op={data} />;
  if (error instanceof ApiError && error.status === 404) return <Say icon={Search} title="This operation is not here any more" actions={<Button type="button" onClick={onAll}>Show all operations</Button>}>{gone}</Say>;
  if (error) return <NotLoaded what="The operation" onRetry={() => void refetch()} />;
  return <Loading label="Loading the operation"><div className="rounded-lg border bg-card p-3.5"><LoadingRows rows={8} /></div></Loading>;
}

/** From here on, the page has room for two columns. */
const TWO = 1020;

function Loaded(props: Omit<OperationPageProps, "op"> & { op: OperationDetail }) {
  const { source, op, use, vendor, usedBy, showsSaved, onNavigate } = props;
  const [given, setGiven] = React.useState<Given>();
  const [call, setCall] = React.useState<Call>();
  const [trying, setTrying] = React.useState(false);
  const button = React.useRef<HTMLButtonElement>(null);
  const page = React.useRef<HTMLDivElement>(null);
  const two = useElementWidth(page) >= TWO;
  const tryIt = use?.tryIt?.(op);
  const answer = call && <AnswerCard call={call} onNavigate={onNavigate} onClose={() => { setCall(undefined); button.current?.focus(); }} />;
  const send = <WhatToSend key="send" op={op} source={source} vendor={vendor} />;
  const back = <WhatComesBack key="back" op={op} source={source} vendor={vendor} />;
  const request = use && <RequestCard key="request" op={op} given={given} use={use} onNavigate={onNavigate} />;
  const saved = showsSaved && <Saved key="saved" op={op} onGive={setGiven} given={given} />;
  const used = usedBy?.(op);
  const column = "grid min-w-0 content-start gap-3";
  return (
    <div ref={page} className={column}>
      <Head {...props} actions={tryIt && <Button ref={button} type="button" variant="outline" onClick={() => setTrying(true)}><Play aria-hidden />Try it…</Button>} />
      {answer}
      <Parts two={two} left={[send, back]} right={[request, saved, used]} one={[send, request, used, back, saved]} />
      {trying && tryIt && <TryIt op={op} trying={tryIt} given={given} onClose={() => setTrying(false)} onSending={(now) => { setGiven(now); setCall("waits"); }} onAnswer={setCall} />}
    </div>
  );
}

/** Two columns where there is room, or one, in the order a person reads it. */
function Parts({ two, left, right, one }: { two: boolean; left: React.ReactNode[]; right: React.ReactNode[]; one: React.ReactNode[] }) {
  if (!two) return one;
  return <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)] gap-3">{[left, right].map((column, i) => <div key={i} className="grid min-w-0 content-start gap-3">{column}</div>)}</div>;
}

const LONG = 700;

/** The first paragraphs of a long description. */
function startOf(text: string): string {
  let start = "";
  for (const part of text.split("\n\n")) {
    if (start && start.length + part.length > LONG) break;
    start += (start ? "\n\n" : "") + part;
  }
  return start.length > LONG + 200 ? `${start.slice(0, LONG)}…` : start;
}

const copyAs = (text: string, done: string) => {
  const refused = () => toast({ text: `It could not be copied. It is ${text}` });
  if (!navigator.clipboard) refused();
  else navigator.clipboard.writeText(text).then(() => toast({ text: done }), refused);
};

const MONO = "font-mono text-code wrap-anywhere";

const About = ({ op, about, showsPart }: Pick<OperationPageProps, "about" | "showsPart"> & { op: OperationDetail }) => (
  <p className="flex flex-wrap gap-x-4 gap-y-1 text-muted-foreground">
    {about ? about(op) : <span>Name: <code className={MONO}>{op.id}</code></span>}
    {op.topics.length > 0 && <span className="wrap-anywhere">{op.topics.length === 1 ? "Topic" : "Topics"}: {op.topics.join(", ")}</span>}
    {showsPart && op.spec && <span>Part: <code className={MONO}>{op.spec}</code></span>}
  </p>
);

function Head({ op, href, about, instead, actions, vendor, showsPart }: Omit<OperationPageProps, "op"> & { op: OperationDetail; actions?: React.ReactNode }) {
  const title = React.useRef<HTMLHeadingElement>(null);
  const menu: Action[] = [
    { id: "link", label: "Copy the link", icon: Link, onSelect: () => copyLink(href) },
    // A page that says something else under the title has no use for the name.
    ...(about ? [] : [{ id: "name", label: "Copy the name", icon: Copy, onSelect: () => copyAs(op.id, "The name is copied") }]),
    { id: "path", label: "Copy the path", icon: Copy, onSelect: () => copyAs(op.path, "The path is copied") },
  ];
  return (
    <section className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2 rounded-lg border bg-card p-3.5">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0 flex-1 basis-60">
          <h2 ref={title} id="operation" tabIndex={-1} className="text-lg font-semibold wrap-anywhere outline-none">{nameOf(op)}</h2>
          <p className="flex min-w-0 items-start gap-2 pt-1"><MethodBadge method={op.method} /><code className={MONO}>{op.path}</code></p>
        </div>
        <div className="ml-auto flex items-center gap-2">{instead?.(op) ?? actions}<ActionMenu label="More for this operation" groups={[menu]} /></div>
      </div>
      <About op={op} about={about} showsPart={showsPart} />
      {op.deprecated && <Note tone="warn"><b>The vendor will remove this operation.</b> Look for another one before you build on it.</Note>}
      {op.description && op.description !== op.summary && <Description key={op.id} text={op.description} vendor={vendor} />}
    </section>
  );
}

function Description({ text, vendor }: { text: string; vendor: boolean }) {
  const [all, setAll] = React.useState(false);
  const long = text.length > LONG;
  return (
    <div className="min-w-0">
      <MarkdownRenderer bare vendor={vendor} content={long && !all ? startOf(text) : text} />
      {long && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show the whole description"}</Button>}
    </div>
  );
}

function Saved({ op, given, onGive }: { op: OperationDetail; given?: Given; onGive: (given?: Given) => void }) {
  const put = (values: Given) => {
    onGive(values);
    toast({ text: "The request has the values of this call", undo: () => onGive(given) });
  };
  return (
    <Part title="Calls that worked here">
      {op.saved.length === 0 && <p className="text-muted-foreground">No call of this operation was saved as an example yet.</p>}
      <ul className={cn("grid gap-3", op.saved.length === 0 && "hidden")}>
        {op.saved.map(({ name, description, values }) => (
          <li key={name} className="wrap-anywhere">
            <b>{name}</b>
            {description && <div className="text-muted-foreground">{description}</div>}
            {!values && <div className="text-muted-foreground">No values were published with it.</div>}
            {values && <div><Button type="button" variant="link" wrap className="px-0 text-left" aria-label={`Put its values into the request: ${name}`} onClick={() => put(values)}>Put its values into the request</Button></div>}
          </li>
        ))}
      </ul>
    </Part>
  );
}

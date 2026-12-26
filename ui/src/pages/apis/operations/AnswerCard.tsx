import * as React from "react";
import { X } from "lucide-react";

import type { CallAnswer } from "@/api/apis/operations";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { JsonBlock } from "@/components/ui/json";
import { openHere } from "@/components/ui/list-name";
import { Note } from "@/components/ui/say";
import { formatBytes } from "@/lib/format";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { Part } from "./Part";
import { isBlank } from "./request";
import { sayStatus } from "./status";

/** A call that was sent from the page: on its way, answered, or not sent. */
export type Call = "waits" | CallAnswer | Error;

/** How the service answered. What it sent is text, whatever is in it. */
export function AnswerCard({ call, onClose, onNavigate }: { call: Call; onClose: () => void; onNavigate: (path: string) => void }) {
  const title = React.useRef<HTMLHeadingElement>(null);
  React.useEffect(() => title.current?.focus(), [call]);
  return (
    <Part title="Response" titleRef={title}>
      {call === "waits" ? <p role="status" className="text-muted-foreground">Waiting for the response…</p> : (
        <>
          {call instanceof Error ? <Note tone="error" title="The request could not be sent.">{call.message}</Note> : <Ended answer={call} onNavigate={onNavigate} />}
          <div><Button type="button" variant="ghost" onClick={onClose}><X aria-hidden />Close</Button></div>
        </>
      )}
    </Part>
  );
}

const TITLES = { failed: "The service did not respond.", refused: "You do not have permission for this call.", held: "This call requires approval." };

function Ended({ answer, onNavigate }: { answer: CallAnswer; onNavigate: (path: string) => void }) {
  const { outcome, message, hint, approval_id } = answer;
  if (outcome === "answered") return <Answered answer={answer} />;
  const approval = `/approvals/${encodeURIComponent(approval_id ?? "")}`;
  return (
    <Note tone={outcome === "held" ? "warn" : "error"} title={TITLES[outcome]}>
      {outcome === "held" ? "It is sent after someone approves it." : message} {hint}
      {approval_id && <div><a className="text-link underline-offset-2 hover:underline" href={inBase(approval)} onClick={openHere(() => onNavigate(approval))}>View request</a></div>}
    </Note>
  );
}

const isGood = (status: number) => status >= 200 && status < 300;
const wordsFor = (status: number) => sayStatus(status) || (isGood(status) ? "Successful" : "The service returned an error");

function Answered({ answer }: { answer: CallAnswer }) {
  const { status = 0, took_ms, body, cut, bytes = 0, file, hidden } = answer;
  return (
    <>
      <p role="status">{status > 0 && <span className={cn("font-semibold", isGood(status) ? "text-ok" : "text-destructive")}>{status} </span>}{wordsFor(status)}, after {sayCount(took_ms)} ms</p>
      {file ? <p>File: {file}{bytes > 0 && `, ${formatBytes(bytes)}`}. Run the request to download it.</p> : <Content body={body} />}
      {hidden && <p className="text-muted-foreground">Keys and tokens in the response are hidden here. Your program receives them.</p>}
      {cut && <p className="text-muted-foreground">Only the beginning is shown. Full size: {formatBytes(bytes)}.</p>}
    </>
  );
}

function Content({ body }: { body: unknown }) {
  if (isBlank(body)) return <p>The response is empty.</p>;
  return typeof body === "string" ? <CodeBlock title="Response" text={body} /> : <JsonBlock title="Response" value={body} />;
}

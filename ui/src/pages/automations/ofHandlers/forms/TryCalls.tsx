import { useEffect, useState } from "react";
import { Play } from "lucide-react";

import type { CallHandlerKind } from "@/api/admin/hooks/connectionHandlers";
import { useCallTry, type Tried, type TriedCall, type TryAsked } from "@/api/automations/callTry";
import { useNames } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { JsonBlock } from "@/components/ui/json";
import { Note } from "@/components/ui/say";
import { StatusMark } from "@/components/ui/status";
import { TextAreaField } from "@/components/ui/text-field";
import type { Tone } from "@/lib/status";
import { sayCount, sayWhen } from "@/lib/values";
import { HANDLER_KINDS } from "@/pages/connections/handlers/words";
import type { One } from "../../page/useOne";
import { ToLine } from "../../parts/ToLine";
import { whyNot } from "../../words";

// Tries the code on calls that were made, or on an answer, before it is saved
// (#3414). The server sends nothing and keeps nothing.

const DOES: Record<TriedCall["does"], { text: string; tone: Tone }> = {
  sent: { text: "Would be sent.", tone: "ok" },
  waits: { text: "Would wait for approval.", tone: "warn" },
  refused: { text: "Would be refused.", tone: "bad" },
  starts: { text: "Would start one run.", tone: "ok" },
  nothing: { text: "Would not start.", tone: "off" },
};

/** What a mistake in the code would do to real calls. */
function sayBroken(kind: CallHandlerKind, onFailure = ""): string {
  if (kind === "watch") return "the run would fail and the call would not notice";
  if (kind === "transform") return onFailure === "original" ? "people would get the answer unchanged" : "the call would fail";
  return onFailure === "deny" ? "the call would be refused" : "the call would wait for an administrator";
}

function Broken({ one, error, asked }: { one: One; error: NonNullable<Tried["error"]>; asked: TryAsked }) {
  return (
    <Note tone="error" title="The code stopped with an error.">
      <span className="wrap-anywhere">{error.line ? `Line ${sayCount(error.line)}: ` : ""}{error.message}</span> For real calls, {sayBroken(asked.kind, asked.on_failure)}.
      {error.line !== undefined && <ToLine one={one} line={error.line} />}
    </Note>
  );
}

function Calls({ calls, one, asked }: { calls: TriedCall[]; one: One; asked: TryAsked }) {
  const names = useNames(calls.map((c) => c.person));
  const [broken] = calls.filter((c) => c.error);
  if (broken) return <Broken one={one} error={broken.error!} asked={asked} />;
  return (
    <>
      <ul>
        {calls.map((c) => (
          <li key={c.id} className="grid gap-x-4 gap-y-0.5 border-t py-1.5 md:grid-cols-2">
            <span className="min-w-0"><b className="font-semibold wrap-anywhere">{c.operation}</b>{c.line && <span className="block wrap-anywhere">{c.line}</span>}<span className="block text-xs text-muted-foreground">{names[c.person.toLowerCase()] ?? c.person}, {sayWhen(new Date(c.at))}</span></span>
            <span className="min-w-0 wrap-anywhere"><StatusMark tone={DOES[c.does].tone} className="mr-1.5" /><b className="font-semibold">{DOES[c.does].text}</b> {c.says && `“${c.says}”`}</span>
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">Nothing was sent, and no notifications were sent. The code did read data if it contains reads.</p>
    </>
  );
}

function Result({ one, asked, tried }: { one: One; asked: TryAsked; tried: Tried }) {
  const { one: kind, entry } = HANDLER_KINDS[asked.kind];
  if (tried.problem === "no_function") return <Note tone="error" title={`Version ${sayCount(tried.version)} cannot be used as a ${kind}.`}>The code has no function <code className="font-mono text-code">{entry}</code>.</Note>;
  if (tried.problem === "none_approved") return <Note tone="warn" title="No version of the automation is approved.">Until one is, {sayBroken(asked.kind, asked.on_failure)}.</Note>;
  if (tried.error) return <Broken one={one} error={tried.error} asked={asked} />;
  if (asked.kind === "transform") return <><JsonBlock title="What people get" value={tried.answer} /><p className="text-xs text-muted-foreground">No notifications were sent. The code did read data if it contains reads.</p></>;
  if (tried.calls?.length) return <Calls calls={tried.calls} one={one} asked={asked} />;
  return tried.not_kept > 0
    ? <Note title="The contents of past calls are not kept on this connection.">So there is nothing to try it on.</Note>
    : <p>No call of the last 7 days fits, so there is nothing to try it on.</p>;
}

function readAnswer(text: string): { answer?: unknown; problem: string } {
  if (!text.trim()) return { problem: "Paste an answer first." };
  try {
    return { answer: JSON.parse(text) as unknown, problem: "" };
  } catch {
    return { problem: "This is not JSON. Paste the whole answer." };
  }
}

export function TryCalls({ one, asked }: { one: One; asked: TryAsked }) {
  const work = useCallTry(one.id);
  const { reset } = work;
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const [problem, setProblem] = useState("");
  // What was tried is not true any more when the settings change.
  const settings = JSON.stringify(asked);
  useEffect(() => reset(), [settings, reset]);
  const isTransform = asked.kind === "transform";
  const send = (answer?: unknown) => work.mutate({ ...asked, ...(answer !== undefined && { answer }) });
  const start = () => (isTransform ? setOpen(!open) : send());
  const sendAnswer = () => {
    const read = readAnswer(text);
    setProblem(read.problem);
    if (!read.problem) send(read.answer);
  };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1"><Button type="button" variant="outline" aria-expanded={isTransform ? open : undefined} busy={!isTransform && work.isPending && "Trying it on the latest calls…"} onClick={start}><Play aria-hidden />{isTransform ? "Try it on an answer" : "Try it on past calls"}</Button><p className="min-w-0 flex-1 basis-60 text-xs text-muted-foreground">The code runs with your rights and can read what you can read. Nothing is sent.</p></div>
      {open && (
        <>
          <TextAreaField label="Answer to change" rows={6} code help="Paste an answer of this connection. It is not stored." value={text} onChange={(t) => { setText(t); setProblem(""); reset(); }} error={problem} />
          <div><Button type="button" variant="outline" busy={work.isPending && "Trying…"} onClick={sendAnswer}>Show what people get</Button></div>
        </>
      )}
      <div role="status" className="grid grid-cols-[minmax(0,1fr)] gap-2">
        {work.data && <Result one={one} asked={asked} tried={work.data} />}
      </div>
      {work.error && <Note tone="error" title="It could not be tried">{whyNot(work.error)}</Note>}
    </div>
  );
}

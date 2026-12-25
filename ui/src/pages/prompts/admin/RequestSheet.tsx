import { useState, type ComponentProps } from "react";
import { ArrowDown, ArrowUp, FileText } from "lucide-react";

import { useName } from "@/api/portal/hooks/names";
import { usePromptFiles } from "@/api/prompts/files";
import { usePrompt } from "@/api/prompts/prompts";
import type { PromptDetail, PromptRequest, PromptRow } from "@/api/prompts/types";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button, IconButton } from "@/components/ui/button";
import { IN_LINE } from "@/components/ui/in-text";
import { CompareText } from "@/components/ui/compare";
import { Loading, NotLoaded, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { CopyId, Fact, Facts, KindPicture, When } from "@/components/ui/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few } from "@/pages/connections/parts";
import { sayRuns } from "../list/promptRow";
import { Told } from "../page/TextCard";
import { quoted, titleOf, titlesIn, type Navigate } from "../parts/words";
import { ChangeNameSheet, RefuseSheet } from "./AnswerSheets";
import { NewerText, useRead } from "./NewerText";
import { Part, Values } from "./Reading";
import type { Deciding } from "./useDeciding";
import { personasOf, sayAfter } from "./words";

interface Props {
  row: PromptRow;
  personaOf: (name: string) => string;
  deciding: Deciding;
  /** "Request 1 of 3" */
  place: string;
  /** Goes to the request before or after this one. Left out where there is none. */
  onPrevious?: () => void;
  onNext?: () => void;
  onClose: () => void;
  onNavigate: Navigate;
}

/** One request with everything it takes to answer it: the text, its values and its files (#3451). */
export function RequestSheet(props: Props) {
  const { row, place, deciding, onClose } = props;
  const read = usePrompt(row.id, true);
  const { prompt, newer, goOn } = useRead(read.data);
  const [reason, setReason] = useState("");
  const same = { open: true, kind: "side" as const, wide: true, title: titleOf(row), about: place, onClose, dirty: reason.trim() !== "", busy: deciding.busy };
  if (!prompt) return <Sheet {...same} footer={<Steps {...props} />}><NotYet failed={read.isError} onRetry={() => void read.refetch()} /></Sheet>;
  if (newer) return <Sheet {...same} footer={<Steps {...props} />}><NewerText before={prompt} now={newer} since={deciding.since} onGoOn={() => { deciding.clear(); goOn(); }} /></Sheet>;
  return <ToAnswer {...props} same={same} prompt={prompt} reason={reason} onReason={setReason} />;
}

type Same = Omit<ComponentProps<typeof Sheet>, "children">;

/** The request with its answers. */
function ToAnswer({ same, prompt, reason, onReason, ...props }: Props & { same: Same; prompt: PromptDetail; reason: string; onReason: (reason: string) => void }) {
  const { personaOf, deciding, onNavigate } = props;
  const [asking, setAsking] = useState<"refuse" | "name" | null>(null);
  const { request } = prompt;
  return (
    <Sheet
      {...same}
      failure={deciding.failed && `Nothing was decided: ${deciding.failed}`}
      footer={<><Steps {...props} />{request && <Answers prompt={prompt} request={request} deciding={deciding} onRefuse={() => setAsking("refuse")} />}</>}
    >
      <Asks prompt={prompt} personaOf={titlesIn(prompt, personaOf)} onName={() => setAsking("name")} onNavigate={onNavigate} />
      {request && asking && <Asking what={asking} prompt={prompt} reason={reason} onReason={onReason} deciding={deciding} onClose={() => setAsking(null)} />}
    </Sheet>
  );
}

type AskingProps = Parameters<typeof RefuseSheet>[0] & { what: "refuse" | "name" };
const Asking = ({ what, ...rest }: AskingProps) => (what === "name" ? <ChangeNameSheet prompt={rest.prompt} onClose={rest.onClose} /> : <RefuseSheet {...rest} />);

const NotYet = ({ failed, onRetry }: { failed: boolean; onRetry: () => void }) => (failed ? <NotLoaded what="This request" onRetry={onRetry} /> : <Loading />);

function Steps({ onPrevious, onNext, deciding }: Props) {
  if (!onPrevious && !onNext) return null;
  return (
    <span className="mr-auto flex gap-1">
      <IconButton label="Previous request" disabled={!onPrevious || deciding.busy} onClick={onPrevious}><ArrowUp aria-hidden /></IconButton>
      <IconButton label="Next request" disabled={!onNext || deciding.busy} onClick={onNext}><ArrowDown aria-hidden /></IconButton>
    </span>
  );
}

const Answers = ({ prompt, request, deciding, onRefuse }: { prompt: PromptDetail; request: PromptRequest; deciding: Deciding; onRefuse: () => void }) => (
  <>
    <Button type="button" variant="outline" disabled={deciding.busy} onClick={onRefuse}>Refuse…</Button>
    <Button type="button" reason={whyNot(prompt, request)} busy={deciding.busy && "Approving…"} onClick={() => deciding.approve(prompt)}>Approve</Button>
  </>
);

/** What is asked, or that somebody answered it while the list was open. */
function Asks({ prompt, ...rest }: { prompt: PromptDetail; personaOf: Props["personaOf"]; onName: () => void; onNavigate: Navigate }) {
  if (!prompt.request) return <Note title="This request is answered.">Nothing waits for this prompt any more.</Note>;
  return <Whole prompt={prompt} request={prompt.request} {...rest} />;
}

function whyNot(p: PromptDetail, r: PromptRequest): string | undefined {
  if (r.name_taken) return "The prompt needs another name first.";
  return p.blocked_files?.length ? "Not everyone who would get it can open its files." : undefined;
}

function Whole({ prompt: p, request: r, personaOf, onName, onNavigate }: { prompt: PromptDetail; request: PromptRequest; personaOf: Props["personaOf"]; onName: () => void; onNavigate: Navigate }) {
  const values = p.waiting && r.kind === "text" ? (p.waiting.arguments ?? p.arguments) : p.arguments;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      {r.name_taken && <Note tone="warn" title="The library has a prompt with this name already.">It needs another name before it can be approved. <Button type="button" variant="link" size="text" onClick={onName}>Change the name…</Button></Note>}
      {p.blocked_files?.map((file) => <Note key={file} tone="warn" title={`Not everyone can open the file ${quoted(file)}.`}>It is attached to this prompt. The owner has to detach it or let more people open it.</Note>)}
      <Asked prompt={p} request={r} personaOf={personaOf} />
      <Text prompt={p} isNew={r.kind === "text"} />
      <Values values={values} />
      <Files id={p.id} onNavigate={onNavigate} />
      <Part title="About it">
        <Facts>
          <Fact label="Description">{p.description || "None"}</Fact>
          <Fact label="Runs">{sayRuns(p)}</Fact>
          <Fact label="Name for assistants"><CopyId id={p.name} what="the name for assistants" whole /></Fact>
        </Facts>
      </Part>
    </div>
  );
}

function Asked({ prompt: p, request: r, personaOf }: { prompt: PromptDetail; request: PromptRequest; personaOf: Props["personaOf"] }) {
  const name = useName(r.asked_by) ?? r.asked_by;
  const wants = r.kind === "text" ? "change the text" : `offer it to ${r.kind === "everyone" ? "everyone" : personasOf(r.personas ?? [], personaOf)}`;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <p><b className="font-semibold">{p.owner_left && r.asked_by === p.owner ? <><bdi>{name}</bdi> asked to {wants}, but is no longer here.</> : <><bdi>{name}</bdi> asks to {wants}.</>}</b> <span className="text-muted-foreground"><When at={r.asked_at} className={IN_LINE} /></span></p>
      {r.message ? <blockquote className="border-l-2 pl-3 wrap-anywhere whitespace-pre-line">{r.message}</blockquote> : <p className="text-muted-foreground">There is no message.</p>}
      <p>If you approve: {sayAfter(p, r, personaOf)}</p>
    </div>
  );
}

type Shown = "difference" | "text";

/** The text the request is about. For a new one, what it changes comes first. */
function Text({ prompt: p, isNew }: { prompt: PromptDetail; isNew: boolean }) {
  const [shown, setShown] = useState<Shown>("difference");
  const next = isNew ? p.waiting?.content : undefined;
  if (next === undefined) return <Part title="What the assistant is told"><Told text={p.content} values={p.arguments} /></Part>;
  return (
    <Part title="What changes in the text">
      <SegmentedControl label="What is shown" value={shown} onChange={setShown} className="justify-self-start" options={[{ value: "difference", label: "Difference", text: "Difference" }, { value: "text", label: "New text", text: "New text" }]} />
      {shown === "difference" ? <CompareText label="What changes in the text" before={p.content} after={next} /> : <Told text={next} values={p.waiting?.arguments ?? p.arguments} />}
    </Part>
  );
}

function Files({ id, onNavigate }: { id: string; onNavigate: Navigate }) {
  const read = usePromptFiles(id);
  const files = read.data?.data ?? [];
  if (read.isError) return <Part title="Files that go with it"><NotLoaded small what="The files" onRetry={() => void read.refetch()} /></Part>;
  if (files.length === 0) return null;
  return (
    <Part title="Files that go with it">
      <Few items={files} few={5} label="Files that go with it" idOf={(f) => f.resource_id}>
        {(f) => (
          <li className="flex items-center gap-2.5 py-1.5">
            <KindPicture icon={FileText} />
            {f.display_name ? <InnerLink to={`/resources/${encodeURIComponent(f.resource_id)}`} go={onNavigate}>{f.display_name}</InnerLink> : <span className="text-muted-foreground">{f.broken ? "A file that was deleted" : "A file that you cannot open"}</span>}
          </li>
        )}
      </Few>
    </Part>
  );
}

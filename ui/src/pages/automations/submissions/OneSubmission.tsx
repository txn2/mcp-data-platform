import { useState, type ReactNode } from "react";
import { ArrowLeft, ChevronDown, ChevronUp, File, Link, Lock, SearchX } from "lucide-react";

import { listQuery } from "@/api/list";
import { showAnswers, useSubmission, type FormFacts, type OneSubmission as Answer, type Question, type ShownAnswers, type Submission } from "@/api/automations/submissions";
import { Button, IconButton } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { formatBytes } from "@/lib/format";
import type { ListState } from "@/lib/list";
import { toast } from "@/lib/toast";
import type { OpenRow } from "@/lib/useListAddress";
import { plural, sayCount, sayMomentInFull } from "@/lib/values";
import type { One } from "../page/useOne";
import { usePeople } from "../parts/useYou";
import { linkTo } from "../routes";
import { inText, whyNot } from "../words";
import { filesOf, questionOf, sayAnswer, type SentFile } from "./answers";

const LONG = 1200;
const PER_PAGE = 50;

const Nothing = ({ children }: { children: ReactNode }) => <span className="text-muted-foreground">{children}</span>;

/** All of what was typed, with its line breaks, and a long one cut until it is asked for. */
function Words({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  const long = text.length > LONG;
  return (
    <>
      <span className="whitespace-pre-wrap wrap-anywhere">{long && !all ? `${text.slice(0, LONG)}…` : text}</span>
      {long && <Button type="button" variant="link" className="block px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : `Show all ${sayCount(text.length)} characters`}</Button>}
    </>
  );
}

function Sent({ files, go }: { files: SentFile[]; go: One["go"] }) {
  return (
    <ul className="grid gap-1">
      {files.map((f, i) => {
        const to = `/resources/${encodeURIComponent(f.resource_id ?? "")}`;
        const there = f.resource_id && !f.deleted;
        return (
          <li key={f.resource_id ?? i} className="flex flex-wrap items-center gap-x-2">
            {there ? <ItemLink icon={File} name={f.name} href={linkTo(to)} onOpen={() => go(to)} /> : <Nothing>{f.name} was deleted</Nothing>}
            {there && f.size !== undefined && <span className="text-xs text-muted-foreground">{formatBytes(f.size)}</span>}
          </li>
        );
      })}
    </ul>
  );
}

const WHY = {
  key_missing: "This answer cannot be read. The key that it was encrypted with is missing.",
  earlier_release: "This answer cannot be read any more. It was encrypted by an earlier release of the portal.",
};

interface Sealed {
  answer: ShownAnswers;
  busy: string | null;
  show: (name: string) => void;
  hide: (name: string) => void;
}

/** Encrypted answers, read one at a time and only when asked for. Each reading is recorded. */
function useSealed(id: string, submission: string): Sealed {
  const [answer, setAnswer] = useState<ShownAnswers>({ answers: {} });
  const [busy, setBusy] = useState<string | null>(null);
  const show = (name: string) => {
    setBusy(name);
    showAnswers(id, submission, [name])
      .then((got) => setAnswer((now) => ({ answers: { ...now.answers, ...got.answers }, unreadable: { ...now.unreadable, ...got.unreadable } })))
      .catch((err: unknown) => toast({ text: `The answer could not be shown. ${whyNot(err)}` }))
      .finally(() => setBusy(null));
  };
  const hide = (name: string) => setAnswer(({ answers, ...rest }) => ({ ...rest, answers: Object.fromEntries(Object.entries(answers).filter(([k]) => k !== name)) }));
  return { answer, busy, show, hide };
}

function Encrypted({ q, sealed: { answer, busy, show, hide }, admin }: { q: Question; sealed: Sealed; admin: boolean }) {
  const why = answer.unreadable?.[q.name];
  const label = questionOf(q);
  if (why) return <Nothing>{WHY[why]}{why === "key_missing" && !admin && " Ask an administrator."}</Nothing>;
  if (!(q.name in answer.answers)) return <span className="flex flex-wrap items-center gap-2"><Nothing>Encrypted</Nothing><Button type="button" variant="link" className="min-w-11 px-0" aria-label={`Show ${label}`} busy={busy === q.name && "Reading…"} onClick={() => show(q.name)}>Show</Button></span>;
  return <span className="flex flex-wrap items-center gap-2"><span className="whitespace-pre-wrap wrap-anywhere">{sayAnswer(answer.answers[q.name], q.type) || <Nothing>Empty</Nothing>}</span><Button type="button" variant="link" className="min-w-11 px-0" aria-label={`Hide ${label}`} onClick={() => hide(q.name)}>Hide</Button></span>;
}

function Answered({ q, item, go }: { q: Question; item: Submission; go: One["go"] }) {
  const value = item.answers[q.name];
  if (q.type === "file") {
    const files = filesOf(value);
    return files.length > 0 ? <Sent files={files} go={go} /> : <Nothing>No file</Nothing>;
  }
  const text = sayAnswer(value, q.type);
  return text ? <Words text={text} /> : <Nothing>Empty</Nothing>;
}

function Answers({ one, facts, item }: { one: One; facts: FormFacts; item: Submission }) {
  const [empty, setEmpty] = useState(false);
  const sealed = useSealed(one.id, item.id);
  const isSealed = (q: Question) => Boolean(item.encrypted?.includes(q.name));
  const asked = item.asked.map((name) => facts.questions.find((q) => q.name === name) ?? { name, type: "text", now: false });
  const given = asked.filter((q) => isSealed(q) || sayAnswer(item.answers[q.name], q.type) !== "");
  const none = asked.length - given.length;
  return (
    <>
      <dl className="grid gap-3">
        {(empty ? asked : given).map((q) => (
          <div key={q.name}>
            <dt className="flex items-start gap-1.5 text-xs text-muted-foreground"><span className="wrap-anywhere">{questionOf(q)}</span>{isSealed(q) && <Lock aria-hidden className="mt-0.5 size-3.5 shrink-0" />}</dt>
            <dd className="max-w-prose">{isSealed(q) ? <Encrypted q={q} sealed={sealed} admin={one.admin} /> : <Answered q={q} item={item} go={one.go} />}</dd>
          </div>
        ))}
      </dl>
      {none > 0 && <Button type="button" variant="link" className="mt-2 justify-self-start px-0" aria-expanded={empty} onClick={() => setEmpty(!empty)}>{empty ? "Hide the questions without an answer" : `Show ${plural(none, "question")} without an answer`}</Button>}
      {asked.some(isSealed) && <p className="mt-2 text-xs text-muted-foreground">Only the owner and administrators can show encrypted answers here. The portal records who did.</p>}
    </>
  );
}

interface Props {
  one: One;
  facts: FormFacts;
  state: ListState;
  open: OpenRow;
}

/** The two beside it in the list it was opened from. */
function useSteps({ open, state, place }: Pick<Props, "open" | "state"> & { place?: Answer["place"] }) {
  const step = (to: string | undefined, position: number) => (to ? () => open.onStep(to, { page: Math.max(1, Math.ceil(position / PER_PAGE)) }) : undefined);
  const at = place?.position ?? 0;
  const [back, on] = [step(place?.previous, at - 1), step(place?.next, at + 1)];
  const [up, down] = state.sort?.dir === "asc" ? ["Older submission", "Newer submission"] : ["Newer submission", "Older submission"];
  return { place: at > 0 && place ? `${sayCount(at)} of ${sayCount(place.total)}` : undefined, back, on, up, down };
}

function Way({ one, open, steps }: { one: One; open: OpenRow; steps: ReturnType<typeof useSteps> }) {
  const { place, back, on, up, down } = steps;
  const link = `${linkTo(one.currentPath.split(/[?#]/)[0]!)}?open=${encodeURIComponent(open.id!)}`;
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <Button type="button" variant="ghost" onClick={open.onClose}><ArrowLeft aria-hidden />All submissions</Button>
      <div className="flex flex-wrap items-center gap-1">
        {place && <span className="mr-1 text-muted-foreground">{place}</span>}
        <IconButton label={up!} disabled={!back} onClick={back}><ChevronUp aria-hidden /></IconButton>
        <IconButton label={down!} disabled={!on} onClick={on}><ChevronDown aria-hidden /></IconButton>
        <Button type="button" variant="outline" onClick={() => copyLink(link)}><Link aria-hidden />Copy the link</Button>
      </div>
    </div>
  );
}

const NONE = 404;

/** One submission in full: its questions and answers below each other. */
export function OneSubmission({ one, facts, state, open }: Props) {
  const search = listQuery({ ...state, page: 1 });
  const { data, error, refetch } = useSubmission(one.id, open.id!, search);
  const nameOf = usePeople([data?.item.by]);
  const steps = useSteps({ open, state, place: data?.place });
  const gone = (error as { status?: number } | null)?.status === NONE;
  const body = () => {
    if (gone) return <Say icon={SearchX} title="This submission does not exist" actions={<Button type="button" onClick={open.onClose}>All submissions</Button>}>{facts.kept_days ? `Submissions are deleted after ${plural(facts.kept_days, "day")}.` : "Check the link."}</Say>;
    if (error) return <NotLoaded what="The submission" still={whyNot(error)} onRetry={() => void refetch()} />;
    if (!data) return <Loading label="Loading the submission" />;
    const { item } = data;
    return (
      <DocumentCard title={sayMomentInFull(new Date(item.received_at))} sub={`${item.by ? `Sent by ${inText(nameOf(item.by))}, ${item.by}` : "Sent by someone who was not signed in"}${item.version ? `, with version ${item.version} of the form` : ""}`}>
        <Answers key={item.id} one={one} facts={facts} item={item} />
      </DocumentCard>
    );
  };
  return <div className="grid grid-cols-[minmax(0,1fr)] gap-3"><Way one={one} open={open} steps={steps} />{body()}</div>;
}

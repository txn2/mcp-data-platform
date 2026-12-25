import { useEffect, useState } from "react";
import { CircleCheck } from "lucide-react";

import type { TriedEvent, TriedRequest } from "@/api/admin/hooks/webhookEditor";
import { Button } from "@/components/ui/button";
import { Loading, Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { Fact, Facts } from "@/components/ui/values";
import { sameValue } from "@/lib/detail";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { useSourceEditor } from "./context";
import { senderOf, type DraftAuth } from "./draft";
import { guessSignature, withFit, type Example } from "./example";
import { beforeJudging, judge, type Verdict } from "./judge";
import { Card } from "./parts";
import { chooseSender, hasSignature } from "./sender";
import { useTry, type Tried } from "./useTry";

const LONGEST = 200_000;
const SHOWN = 3;

const Nothing = ({ children }: { children: string }) => <span className="text-muted-foreground">{children}</span>;

/** What the events of an example are. All of it is text by strangers. */
export function EventsSeen({ events, total, title, noId }: { events: TriedEvent[]; total: number; title: string; noId: string }) {
  const { draft: { config } } = useSourceEditor();
  const at = (path: unknown, found: string) => (path ? found ? <span className="wrap-anywhere">{found}</span> : <Nothing>Not in it</Nothing> : <Nothing>Not chosen</Nothing>);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <b className="font-semibold">{title}</b>
      <ul className="grid gap-2">
        {events.slice(0, SHOWN).map((e, i) => (
          <li key={i} className="rounded-md border p-2.5">
            <Facts>
              <Fact label="ID">{config.event_id_path ? at(config.event_id_path, e.event_id) : <Nothing>{noId}</Nothing>}</Fact>
              <Fact label="Kind">{at(config.event_type_path, e.event_type)}</Fact>
              <Fact label="About">{at(config.key_path, e.key)}</Fact>
            </Facts>
          </li>
        ))}
      </ul>
      {total > SHOWN && <span className="text-xs text-muted-foreground">and {sayCount(total - SHOWN)} more</span>}
    </div>
  );
}

function VerdictNote({ verdict: { tone, title, text, fix }, onFix }: { verdict: Verdict; onFix: (fix: NonNullable<Verdict["fix"]>) => void }) {
  if (tone === "ok") return <p className="flex gap-1.5"><CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-ok" /><span><b>{title}</b> {text}</span></p>;
  if (!title) return <p className="text-xs text-muted-foreground">{text}</p>;
  return (
    <Note tone={tone === "info" ? undefined : tone} title={title}>
      {text}
      {fix && <div><Button type="button" variant="link" className="px-0" onClick={() => onFix(fix)}>{fix.label}</Button></div>}
    </Note>
  );
}

/** What was filled in for an example, so that what a person changed by hand is left alone. */
interface Found {
  auth: DraftAuth;
  example: Example;
  /** The server has said that these fit. */
  sure: boolean;
}

/** The settings of the signature, filled in from the look of an example, and then from what the server found to fit. */
function useFound(example: Example | null, answer?: TriedRequest) {
  const { draft, set } = useSourceEditor();
  const [found, setFound] = useState<Found | null>(null);
  const { auth } = draft;
  const signs = hasSignature(draft);
  useEffect(() => {
    const untouched = auth.signature_header === undefined || (found !== null && found.example !== example && sameValue(found.auth, auth));
    const guess = example && signs && untouched ? guessSignature(example) : null;
    if (!guess || !example) return;
    const next: DraftAuth = { mode: auth.mode, tolerance_seconds: auth.tolerance_seconds, ...guess };
    setFound({ auth: next, example, sure: false });
    set({ auth: next });
  }, [example, signs, auth, found, set]);
  // What is signed cannot be seen, so that was only a guess. Nobody has to agree to a better one.
  const fits = answer?.state === "refused" && !answer.fits?.preset ? answer.fits : undefined;
  useEffect(() => {
    if (!fits || !found || found.sure || !sameValue(found.auth, auth)) return;
    const next = withFit(auth, fits);
    setFound({ ...found, auth: next, sure: true });
    set({ auth: next });
  }, [fits, found, auth, set]);
}

const NOT_JSON = "Copy it once more, from the first { to the last }.";
const AS_FORM = "If the sender posts it as a form, that is fine. The fields cannot be shown here then.";

function BodyTrouble({ example, text }: { example: Example; text: string }) {
  const { draft } = useSourceEditor();
  if (example.trouble === "none") return <p className="text-xs text-muted-foreground">There is no body. Paste it below the headers, after an empty line.</p>;
  if (example.trouble !== "json") return null;
  const form = senderOf(draft) === "mattermost" || draft.auth.mode === "body_token" || /(^|\n)[\w.%-]+=[^\n{]*$/.test(text.trim());
  return <Note tone="warn" title="The body is not JSON.">{form ? AS_FORM : NOT_JSON}</Note>;
}

const NotTried = ({ error, onRetry }: { error: Error; onRetry: () => void }) => (
  <Note tone="error" title="The example was not tried.">
    {error.name === "ApiError" ? error.message : "Your network connection dropped."}
    <div><Button type="button" variant="link" className="px-0" onClick={onRetry}>Try again</Button></div>
  </Note>
);

const FILL_IN = "Fill in the fields under Sender first, and the portal can tell whether it would accept this request.";

/** Whether the request would be accepted. */
function Judged({ example, tried: { answer, judged, running } }: { example: Example; tried: Tried }) {
  const { draft, start, set } = useSourceEditor();
  const verdict = beforeJudging(draft, example) ?? (answer && judged ? judge(draft, answer) : null);
  if (!verdict) return running ? <Loading label="Trying it" /> : <p className="text-xs text-muted-foreground">{FILL_IN}</p>;
  const fix = ({ preset, guess, fit }: NonNullable<Verdict["fix"]>) => {
    if (preset) set(chooseSender(start, draft, preset));
    if (fit) set({ auth: withFit(draft.auth, fit) });
    if (guess) set({ auth: { mode: draft.auth.mode, tolerance_seconds: draft.auth.tolerance_seconds, ...guess } });
    toast({ text: preset ? "The sender is chosen" : "The settings are used" });
  };
  return <VerdictNote verdict={verdict} onFix={fix} />;
}

/** The events that the request makes, or why there are none. */
function Events({ answer }: { answer: TriedRequest }) {
  const events = answer.events ?? [];
  if (events.length > 0) return <EventsSeen events={events} total={answer.total} title={`This request holds ${plural(answer.total, "event")}`} noId="Made from the content" />;
  return answer.events_error && answer.events_error !== answer.reason ? <Note tone="warn" title="No event could be made of it.">{answer.events_error}</Note> : null;
}

function Outcome({ example, tried, text }: { example: Example; tried: Tried; text: string }) {
  return (
    <div role="status" className="grid grid-cols-[minmax(0,1fr)] gap-3">
      {tried.error ? <NotTried error={tried.error} onRetry={tried.onRetry} /> : <Judged example={example} tried={tried} />}
      {example.trouble ? <BodyTrouble example={example} text={text} /> : tried.answer && <Events answer={tried.answer} />}
    </div>
  );
}

/** Tries the settings with a request that somebody pasted (#3491). It is not saved. */
export function ExampleCard({ request, onRequest, onRefused }: {
  request: string;
  onRequest: (text: string) => void;
  /** Told whether the example would be refused. */
  onRefused: (refused: boolean) => void;
}) {
  const { example } = useSourceEditor();
  const tried = useTry(request);
  useFound(example, tried.answer);
  const refused = tried.judged && tried.answer?.state === "refused";
  useEffect(() => onRefused(refused), [refused, onRefused]);
  const remove = () => {
    onRequest("");
    toast({ text: "The example is removed", undo: () => onRequest(request) });
  };
  return (
    <Card title="Try it with an example">
      <TextAreaField
        label="Example request" rows={8} max={LONGEST} code value={request} onChange={onRequest}
        help="Paste a request of the sender: the headers, an empty line, and the body. The body alone is enough for the events. It is not saved."
      />
      {example && <Outcome example={example} tried={tried} text={request} />}
      {example && <div><Button type="button" variant="outline" onClick={remove}>Remove the example</Button></div>}
    </Card>
  );
}

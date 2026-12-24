import { useEffect, useRef, useState } from "react";
import { Quote as QuoteIcon } from "lucide-react";
import { useCreateThread, type CreateThreadInput } from "@/api/portal/hooks";
import type { FeedbackTarget, TextQuoteAnchor, ThreadKind, ThreadVisibility } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { CheckField, ListField, RadioField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { whyNot } from "@/lib/discussion";
import { useDraft, useLeave } from "./draftGuard";
import { MentionTextarea } from "./MentionTextarea";
import { THREAD_KINDS } from "./meta";
import { choosePassage, passages } from "./passages";
import { Quote } from "./Quote";
import { StarsField } from "./Stars";
import { SEND_KEY } from "./thread/ReplyComposer";
import { ThreadHead, type PanelFrame } from "./ThreadHead";

interface Props extends PanelFrame {
  target: FeedbackTarget;
  /** The words the reader last selected in the item. */
  availableAnchor: TextQuoteAnchor | null;
  onCancel: () => void;
  onCreated: (threadId: string) => void;
}

/** What a thread can be about a passage of. The rest is about the whole thing. */
const HAS_PASSAGES: FeedbackTarget["type"][] = ["asset", "prompt", "knowledge_page"];

function targetFields(target: FeedbackTarget): Partial<CreateThreadInput> {
  switch (target.type) {
    case "asset":
      return { target_type: "asset", asset_id: target.id, target_version: target.version };
    case "collection":
      return { target_type: "collection", collection_id: target.id };
    case "prompt":
      return { target_type: "prompt", prompt_id: target.id };
    case "knowledge_page":
      return { target_type: "knowledge_page", knowledge_page_id: target.id };
    case "standalone":
      return { target_type: "standalone" };
  }
}

/** What each kind asks for. The others need a message, and are posted. */
const ASKS: Partial<Record<ThreadKind, { label: string; optional?: boolean; send?: string }>> = {
  rating: { label: "Message (optional)", optional: true },
  approval: { label: "Message (optional)", optional: true, send: "Approve" },
  rejection: { label: "Required changes", send: "Decline" },
};
const PLAIN = { label: "Message", optional: false, send: "Post" };

interface Draft {
  kind: ThreadKind;
  body: string;
  stars: number;
  quote: TextQuoteAnchor | null;
  visibility: ThreadVisibility;
  must: boolean;
}

const isReady = (d: Draft) => (d.kind === "rating" ? d.stars > 0 : Boolean(ASKS[d.kind]?.optional) || d.body.trim() !== "");
const NOT_POSTED = { title: "Discard your message?", text: "It has not been posted." };

/** The draft as the server takes it. An external person chooses nothing about who sees it (#2227). */
function toInput(d: Draft, target: FeedbackTarget, external: boolean): CreateThreadInput {
  return {
    kind: d.kind,
    body: d.body.trim(),
    // A decline stands until the owner has settled it.
    requires_resolution: d.must || d.kind === "rejection",
    ...(d.kind === "rating" ? { rating: d.stars } : {}),
    ...(d.quote ? { anchor: d.quote } : {}),
    ...(external ? {} : { visibility: d.visibility }),
    ...targetFields(target),
  } as CreateThreadInput;
}

/**
 * NewThreadForm is where feedback is started: a message, and little else in the
 * way. A thread is its messages (#2513): it takes no title.
 */
export function NewThreadForm({ target, availableAnchor, onCancel, onCreated, sheet, onClose }: Props) {
  const { external } = usePortalAccess();
  const create = useCreateThread();
  const about = HAS_PASSAGES.includes(target.type);
  const [draft, setDraft] = useState<Draft>({ kind: "comment", body: "", stars: 0, quote: about ? availableAnchor : null, visibility: "internal", must: false });
  const set = (next: Partial<Draft>) => setDraft((was) => ({ ...was, ...next }));
  const pointing = usePointing(about, availableAnchor, (quote) => set({ quote }), sheet);
  useDraft(!create.isSuccess && hasWork(draft, pointing) ? NOT_POSTED : null);
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!isReady(draft) || create.isPending) return;
    create.mutate(toInput(draft, target, external), { onSuccess: (thread) => onCreated(thread.id) });
  };

  return (
    <form onSubmit={submit} className="flex h-full min-h-0 flex-col">
      <ThreadHead title="Add feedback" onBack={onCancel} sheet={sheet} onClose={onClose} />
      {pointing.on && (
        <div className="p-3 md:p-4">
          <Note title="Press the passage your feedback is about."><Button type="button" variant="outline" className="mt-2" onClick={pointing.stop}>Cancel</Button></Note>
        </div>
      )}
      <div hidden={pointing.on} className="min-h-0 flex-1 overflow-auto">
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4 p-3 md:p-4">
          {create.isError && <Note tone="error">It could not be posted: {whyNot(create.error)} Your text is still here.</Note>}
          <Message target={target} draft={draft} external={external} onChange={set} />
          {about && <Passage quote={draft.quote} pointing={pointing} onRemove={() => set({ quote: null })} />}
          {external
            ? <p className="text-xs text-muted-foreground">The owner and anyone with this link can see it.</p>
            : <Choices draft={draft} onChange={set} />}
        </div>
      </div>
      <Send hidden={pointing.on} draft={draft} busy={create.isPending} again={create.isError} onCancel={onCancel} />
    </form>
  );
}

const hasWork = (d: Draft, pointing: Pointing) => d.body.trim() !== "" || d.stars > 0 || pointing.chose;
const asksFor = (d: Draft) => ({ ...PLAIN, ...ASKS[d.kind] });

/** What kind it is, and what is said. An external person approves nothing. */
function Message({ target, draft, external, onChange }: { target: FeedbackTarget; draft: Draft; external: boolean; onChange: (next: Partial<Draft>) => void }) {
  const kinds = THREAD_KINDS.filter((k) => !external || (k.value !== "approval" && k.value !== "rejection"));
  const { label } = asksFor(draft);
  return (
    <>
      <ListField label="Kind" required help={THREAD_KINDS.find((k) => k.value === draft.kind)?.about} value={draft.kind} options={kinds} onChange={(kind) => onChange({ kind, stars: kind === "rating" ? draft.stars : 0 })} />
      {draft.kind === "rating" && <div className="grid gap-1"><b className="font-semibold">Stars</b><StarsField value={draft.stars} onChange={(stars) => onChange({ stars })} /></div>}
      <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
        <b aria-hidden className="font-semibold">{label}</b>
        <MentionTextarea target={target} value={draft.body} onChange={(body) => onChange({ body })} rows={4} tools placeholder={draft.kind === "question" ? "What do you want to know?" : "Write your feedback"} aria-label={label} />
      </div>
    </>
  );
}

function Send({ hidden, draft, busy, again, onCancel }: { hidden: boolean; draft: Draft; busy: boolean; again: boolean; onCancel: () => void }) {
  const leave = useLeave();
  return (
    <div hidden={hidden} className="flex-none border-t px-3 py-2.5 md:px-4">
      <div className="flex items-center justify-end gap-2">
        <span className="mr-auto text-xs text-muted-foreground max-md:hidden">{SEND_KEY} posts</span>
        <Button type="button" variant="outline" disabled={busy} onClick={() => leave(onCancel)}>Cancel</Button>
        <Button type="submit" disabled={!isReady(draft)} busy={busy && "Posting…"}>{again ? "Try again" : asksFor(draft).send}</Button>
      </div>
    </div>
  );
}

interface Pointing {
  /** Whether the item has passages to press. */
  can: boolean;
  on: boolean;
  /** The reader pointed at one, which would be lost. */
  chose: boolean;
  start: () => void;
  stop: () => void;
}

/**
 * Pointing at a passage by pressing it in the item, or by selecting words in
 * it. On a narrow screen the panel makes room for the item meanwhile.
 */
function usePointing(about: boolean, selected: TextQuoteAnchor | null, onQuote: (quote: TextQuoteAnchor) => void, sheet: PanelFrame["sheet"]): Pointing {
  const [on, setOn] = useState(false);
  const [chose, setChose] = useState(false);
  const [can] = useState(() => about && passages().length > 0);
  const latest = useRef(onQuote);
  useEffect(() => {
    latest.current = onQuote;
  });
  const first = useRef(selected);
  useEffect(() => {
    if (!about || !selected || selected === first.current) return;
    setChose(true);
    latest.current(selected);
  }, [about, selected]);
  useEffect(() => {
    if (!on) return;
    return choosePassage((quote) => {
      setOn(false);
      setChose(true);
      latest.current(quote);
    }, () => setOn(false));
  }, [on]);
  // The item has to be in view, whatever size the panel is.
  const size = sheet?.size;
  const setSize = sheet?.setSize;
  const wasFull = useRef(false);
  const start = () => {
    wasFull.current = size === "full";
    if (wasFull.current) setSize?.("default");
    setOn(true);
  };
  useEffect(() => {
    if (on || !wasFull.current) return;
    wasFull.current = false;
    setSize?.("full");
  }, [on, setSize]);
  return { can, on, chose, start, stop: () => setOn(false) };
}

/** The passage the feedback is about, and choosing it. */
function Passage({ quote, pointing, onRemove }: { quote: TextQuoteAnchor | null; pointing: Pointing; onRemove: () => void }) {
  const button = useRef<HTMLButtonElement>(null);
  const was = useRef(pointing.on);
  useEffect(() => {
    if (was.current && !pointing.on) button.current?.focus();
    was.current = pointing.on;
  }, [pointing.on]);
  if (!quote) {
    if (!pointing.can) return null;
    return <Button ref={button} type="button" variant="outline" className="w-fit" onClick={pointing.start}><QuoteIcon aria-hidden />Point at a passage</Button>;
  }
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <b className="font-semibold">About this passage</b>
      <Quote text={quote.exact} whole />
      <div className="-ml-3 flex flex-wrap">
        {pointing.can && <Button ref={button} type="button" variant="ghost" className="text-link" onClick={pointing.start}>Choose another</Button>}
        <Button type="button" variant="ghost" className="text-link" onClick={onRemove}>Remove</Button>
      </div>
    </div>
  );
}

const SEEN_BY = [
  { value: "internal" as const, label: "People here with access to it" },
  { value: "shared" as const, label: "Also visitors with a link to it" },
];

/** Who can see it and what the owner is asked, out of the way until wanted. */
function Choices({ draft, onChange }: { draft: Draft; onChange: (next: Partial<Draft>) => void }) {
  const [more, setMore] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (more) box.current?.querySelector<HTMLElement>("input:checked")?.focus();
  }, [more]);
  if (!more) {
    return (
      <div className="flex flex-wrap items-center gap-x-1">
        <span className="text-xs text-muted-foreground">People here with access can see it.</span>
        <Button type="button" variant="ghost" className="text-link" onClick={() => setMore(true)}>More choices</Button>
      </div>
    );
  }
  return (
    <div ref={box} className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <RadioField label="Who can see it" required value={draft.visibility} options={SEEN_BY} onChange={(visibility) => onChange({ visibility })} />
      <CheckField label="The owner must close this" help="It stays in the owner’s Inbox until someone resolves it." value={draft.must} onChange={(must) => onChange({ must })} />
    </div>
  );
}

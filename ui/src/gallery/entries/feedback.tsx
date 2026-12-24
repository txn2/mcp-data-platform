import { useEffect, useState, type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { FeedbackTarget, Thread } from "@/api/portal/types";
import { FeedbackPanel } from "@/components/feedback/FeedbackPanel";
import { NewThreadForm } from "@/components/feedback/NewThreadForm";
import { DeleteThreadDialog } from "@/components/feedback/thread/DeleteThreadDialog";
import { ThreadKindBadge, ThreadStatusBadge } from "@/components/feedback/ThreadBadges";
import { STATUSES, THREAD_KINDS } from "@/components/feedback/meta";
import { Button } from "@/components/ui/button";
import { useAuthStore } from "@/stores/auth";
import { ME, QUOTES } from "../feedbackServer";
import type { GalleryEntry } from "../types";

/** Answers of the gallery's own, so that a thread can be answered and closed here. */
let served: Promise<unknown> | undefined;
const serve = () => (served ??= Promise.all([import("@/mocks/browser"), import("../feedbackServer")]).then(([{ worker }, { feedbackHandlers }]) => worker.use(...feedbackHandlers)));

function Served({ children }: { children: ReactNode }) {
  const [ready, setReady] = useState(false);
  const [client] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }));
  useEffect(() => {
    useAuthStore.setState({ user: { email: ME, is_admin: false, tools: ["apply_knowledge"] } as unknown as ReturnType<typeof useAuthStore.getState>["user"] });
    void serve().then(() => setReady(true));
  }, []);
  return ready ? <QueryClientProvider client={client}>{children}</QueryClientProvider> : null;
}

const asset = (id: string): FeedbackTarget => ({ type: "asset", id, version: 1 }) as FeedbackTarget;

function Panel({ id, threadId, readOnly, owner = true, name }: { id: string; threadId?: string; readOnly?: string; owner?: boolean; name: string }) {
  const [open, setOpen] = useState(true);
  if (!open) return <Button variant="outline" onClick={() => setOpen(true)}>Feedback</Button>;
  return (
    <div role="group" aria-label={name} className="h-160 w-full overflow-hidden rounded-md border md:w-96">
      <Served><FeedbackPanel target={asset(id)} canModerate={owner} initialThreadId={threadId} readOnly={readOnly} onClose={() => setOpen(false)} /></Served>
    </div>
  );
}

/** The item beside the panel, whose passages can be pressed. */
function Item() {
  return (
    <article data-feedback-anchorable className="grid min-w-0 flex-1 basis-64 content-start gap-2.5 rounded-md border bg-background p-4">
      <h4 className="text-base font-semibold">Weekly sales by store</h4>
      {QUOTES.map((q) => <p key={q}>{q}</p>)}
      <p>The comparison uses the same week last year.</p>
    </article>
  );
}

function AskDelete() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>Delete this feedback</Button>
      {open && <DeleteThreadDialog thread={{ id: "x", first_message: "Which product line is this?", kind: "question" } as unknown as Thread} events={[]} deleting={false} failed={false} onClose={() => setOpen(false)} onConfirm={() => setOpen(false)} />}
    </>
  );
}

export const feedback: GalleryEntry = {
  id: "feedback",
  title: "Feedback panel",
  covers: [],
  use: "for what people say about one item: a question, a correction, a rating or an approval, read and answered beside it.",
  avoid: "what was changed on an item, which is its history, and work to be done, which is a Work Item.",
  specimens: [
    { name: "Beside the item", show: () => <><Item /><Panel name="Feedback on the weekly report" id="g-full" /></> },
    { name: "One conversation", show: () => <><Panel name="A correction" id="g-one" threadId="g2" /><Panel name="Is it fixed" id="g-one" threadId="g5" /></> },
    { name: "Rated, and sent to Knowledge", show: () => <><Panel name="A rating" id="g-one" threadId="g6" /><Panel name="Sent to Knowledge" id="g-one" threadId="g7" /></> },
    { name: "Many, and a long conversation", show: () => <><Panel name="Many threads" id="g-long" /><Panel name="A long conversation" id="g-long" threadId="g8" /></> },
    { name: "Nothing yet: for the owner, and for anyone else", show: () => <><Panel name="Nothing yet, owner" id="g-empty" /><Panel name="Nothing yet, reader" id="g-empty" owner={false} /></> },
    { name: "Writing", show: () => <div role="group" aria-label="A new one" className="h-140 w-full overflow-hidden rounded-md border md:w-96"><Served><NewThreadForm target={asset("g-form")} availableAnchor={{ type: "text_quote", exact: QUOTES[1]! }} onCancel={() => {}} onCreated={() => {}} /></Served></div> },
    { name: "Only read", show: () => <Panel name="Only read" id="g-one" threadId="g1" readOnly="This version is archived. Its feedback can be read, and not changed." /> },
    { name: "Loading, and not loaded", show: () => <><Panel name="Loading" id="g-loads" /><Panel name="Not loaded" id="g-fails" /><Panel name="Gone" id="g-one" threadId="g-gone" /></> },
    {
      name: "Kinds and statuses",
      show: () => (
        <>
          <div className="grid gap-1">{THREAD_KINDS.map((k) => <ThreadKindBadge key={k.value} kind={k.value} />)}</div>
          <div className="grid gap-1">{STATUSES.map((s) => <ThreadStatusBadge key={s} status={s} />)}</div>
        </>
      ),
    },
    { name: "Asked before it is deleted", show: () => <AskDelete /> },
  ],
};

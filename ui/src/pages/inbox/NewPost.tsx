import { useRef, useState } from "react";

import { toastWithUndo } from "@/api/changes";
import { ApiError } from "@/api/portal/client";
import { deleteConversation, MESSAGE_MOST, useAlike, useConversationsChanged, usePost, useReachesSomeone, type Conversation } from "@/api/portal/hooks/conversations";
import { useNames } from "@/api/portal/hooks/names";
import type { ThreadKind } from "@/api/portal/types";
import { MentionTextarea } from "@/components/feedback/MentionTextarea";
import { Button } from "@/components/ui/button";
import { CheckField, RadioField } from "@/components/ui/choice-field";
import { DialogClose } from "@/components/ui/dialog";
import { Sheet } from "@/components/ui/sheet";
import { whyNot } from "@/lib/discussion";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { useDebounced } from "@/lib/useDebounced";
import { sayCount, sayWhen } from "@/lib/values";

const KINDS: { value: ThreadKind; label: string; help: string }[] = [
  { value: "question", label: "Question", help: "You want an answer" },
  { value: "suggestion", label: "Suggestion", help: "An idea to make something better" },
  { value: "correction", label: "Correction", help: "Something is wrong" },
  { value: "comment", label: "Comment", help: "Anything else" },
];

const failed = (e: unknown) =>
  e instanceof ApiError && e.status === 401
    ? "Your sign-in has ended. Sign in again in another tab, then press Try again. Your text is still here."
    : `It was not posted. ${whyNot(e)} Your text is still here.`;

/** Writing something that everyone who works here can read. */
export function NewPost({ onClose, onPosted, hrefOf }: { onClose: () => void; onPosted: (id: string) => void; /** The address of a post that says the same. */ hrefOf: (id: string) => string }) {
  const [kind, setKind] = useState<ThreadKind>("question");
  const [text, setText] = useState("");
  const [must, setMust] = useState(false);
  const [empty, setEmpty] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const post = usePost();
  const changed = useConversationsChanged();
  const reaches = useReachesSomeone().data;
  const typed = text.trim() !== "";
  const sent = useUnsavedChangesGuard(typed);
  const send = () => {
    setEmpty(!typed);
    if (!typed) box.current?.querySelector("textarea")?.focus();
    if (!typed || post.isPending) return;
    post.mutate({ kind, body: text.trim(), requires_resolution: must }, {
      onSuccess: ({ id }) => {
        sent();
        onPosted(id);
        toastWithUndo("Posted", () => deleteConversation(id), changed, "The post was taken back");
      },
    });
  };
  return (
    <Sheet
      open
      kind="side"
      modal
      title="New post"
      dirty={typed}
      busy={post.isPending}
      question={{ title: "Leave what you typed?", text: "Your post is not sent yet.", leave: "Leave it", stay: "Keep writing" }}
      onClose={onClose}
      onSubmit={send}
      failure={post.isError && failed(post.error)}
      footer={<><DialogClose asChild><Button type="button" variant="outline" disabled={post.isPending}>Cancel</Button></DialogClose><Button type="submit" busy={post.isPending && "Posting…"}>{post.isError ? "Try again" : "Post"}</Button></>}
    >
      <RadioField label="What is it?" options={KINDS} value={kind} onChange={setKind} />
      <div ref={box} className="grid grid-cols-[minmax(0,1fr)] gap-1">
        <b aria-hidden className="font-semibold">Your message</b>
        <span className="text-xs text-muted-foreground">Up to {sayCount(MESSAGE_MOST)} characters. Type @ to mention someone.</span>
        <MentionTextarea target={{ type: "standalone" }} value={text} onChange={(t) => { setText(t); setEmpty(false); }} rows={6} aria-label="Your message" />
        {empty && <p role="alert" className="text-destructive">Write something first.</p>}
      </div>
      <Alike text={text} hrefOf={hrefOf} />
      <CheckField label="Needs to be closed" help="A reply does not close it. It stays open until a feedback manager closes it." value={must} onChange={setMust} />
      <p className="text-soft-foreground">{reaches === false ? "Nobody is told about new posts yet. Mention someone with @, so that they see it." : "Everyone who works here can read it. The people who handle feedback are told."}</p>
    </Sheet>
  );
}

/** Posts that may say the same already. */
function Alike({ text, hrefOf }: { text: string; hrefOf: (id: string) => string }) {
  const found = useAlike(useDebounced(text, 600)).data ?? [];
  const names = useNames(found.map((c) => c.author_email));
  if (found.length === 0) return null;
  const about = (c: Conversation) => `${names[c.author_email.toLowerCase()] ?? c.author_email}, ${sayWhen(new Date(c.created_at))}`;
  return (
    <section aria-label="Someone may have written this already" className="grid gap-1 rounded-md bg-muted p-3">
      <h3 className="font-semibold">Someone may have written this already</h3>
      <ul className="grid gap-1.5">
        {found.map((c) => (
          <li key={c.id} className="grid justify-items-start">
            <Button asChild variant="link" className="h-auto justify-start px-0 text-left whitespace-normal max-md:min-h-11"><a href={hrefOf(c.id)} target="_blank" rel="noopener">{c.excerpt}<span className="sr-only"> (opens in a new tab)</span></a></Button>
            <span className="text-xs text-muted-foreground">{about(c)}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}

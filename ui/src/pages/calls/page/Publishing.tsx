import { useEffect, useRef, useState, type ReactNode } from "react";

import type { CallPage, FirstReview } from "@/api/portal/hooks/calls";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { SideCard } from "@/components/ui/detail-parts";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { ReviewSheet, useReview, type Asking } from "../ReviewSheet";
import { BLOCKED, listedOn } from "../words";

interface Props {
  all: boolean;
  page: CallPage;
  /** The next call that waits, after this one is decided. */
  onward?: ReactNode;
  onDecided: () => void;
}

/** Whether everyone should find the call, and what was decided about that. */
export function Publishing({ all, page, onward, onDecided }: Props) {
  const [asking, setAsking] = useState<Asking | null>(null);
  const [note, setNote] = useState("");
  const [first, setFirst] = useState<FirstReview | null>(null);
  const title = useRef<HTMLHeadingElement>(null);
  const [decided, setDecided] = useState(false);
  const { review } = page;
  // The button that was pressed is gone: the cursor goes to what became of it.
  useEffect(() => {
    if (decided) title.current?.focus();
  }, [decided, review]);
  const done = () => {
    setDecided(true);
    onDecided();
  };
  const part = { all, page, onAsk: setAsking, onBack: done };
  return (
    <SideCard>
      <h2 ref={title} tabIndex={-1} className="font-semibold outline-none">{titleOf(page)}</h2>
      {first && <Faster first={first} />}
      <Standing {...part} />
      {decided && review !== "waiting" && onward}
      {asking && <ReviewSheet all={all} asking={asking} call={page} note={note} onNote={setNote} onClose={() => setAsking(null)} onDone={done} onFirst={(f) => { setFirst(f); done(); }} />}
    </SideCard>
  );
}

const TITLES: Partial<Record<string, string>> = { waiting: "Publish this call?", published: "Published", declined: "Declined" };
const titleOf = ({ review, blocked }: CallPage) => (review === "waiting" && blocked ? "Publishing" : (TITLES[review ?? ""] ?? "Publishing"));

interface PartProps {
  all: boolean;
  page: CallPage;
  onAsk: (what: Asking) => void;
  onBack: () => void;
}

function Standing(props: PartProps) {
  const { page, onAsk } = props;
  if (page.review === "waiting") return page.blocked ? <Blocked {...props} /> : <Waits page={page} onAsk={onAsk} />;
  if (page.review === "published") return <Published page={page} onAsk={onAsk} />;
  if (page.review === "declined") return <Declined {...props} />;
  return <p>{notYet(page)}</p>;
}

function notYet({ review, outcome }: CallPage): string {
  if (review === "never") return "GraphQL queries cannot be published.";
  if (outcome === "failed") return "Failed calls cannot be published.";
  return "A call can be published after its result was saved as an asset or export, or after the assistant reported that it answered a question.";
}

const Waits = ({ page, onAsk }: Pick<PartProps, "page" | "onAsk">) => (
  <>
    <p>The call and its reason will be listed {listedOn(page)}, where people and assistants can find it. Results are not published.</p>
    <div className="flex flex-wrap gap-2">
      <Button type="button" onClick={() => onAsk("promote")}>Publish…</Button>
      <Button type="button" variant="outline" onClick={() => onAsk("reject")}>Decline…</Button>
    </div>
  </>
);

/** It cannot be published, so all that can be done is to take it off the list of what waits. */
const Blocked = ({ all, page, onAsk }: PartProps) => (
  <>
    <p>{BLOCKED[page.blocked!]}</p>
    {all && <Button type="button" variant="outline" className="justify-self-start" onClick={() => onAsk("reject")}>Decline…</Button>}
  </>
);

function By({ who, at }: { who?: string; at?: string }) {
  const name = useName(who) ?? who;
  return <p>By {name || "someone"}{at && <>, <When at={at} /></>}.</p>;
}

/** Somebody else decided, and the reader is no administrator. */
const Theirs = () => <p className="text-muted-foreground">Only an administrator can unpublish this call.</p>;

const Published = ({ page, onAsk }: Pick<PartProps, "page" | "onAsk">) => (
  <>
    <By who={page.promoted_by} at={page.promoted_at} />
    <p>This call is listed {listedOn(page)}.</p>
    {page.can_take_back ? <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => onAsk("unpublish")}>Unpublish…</Button> : <Theirs />}
  </>
);

function Declined({ all, page, onBack }: PartProps) {
  const { run, busy } = useReview(all);
  const putBack = () => void run(page.id, "put-back").then(onBack, (e: Error) => toast({ text: `The call could not be returned to the review list. ${e.message}` }));
  return (
    <>
      <By who={page.rejected_by} at={page.rejected_at} />
      {page.rejection_note ? <blockquote className="border-l-3 pl-3 whitespace-pre-wrap wrap-anywhere text-soft-foreground">{page.rejection_note}</blockquote> : <p className="text-muted-foreground">No reason given.</p>}
      {page.can_take_back ? <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" busy={busy && "Returning…"} onClick={putBack}>Return to review</Button> : <Theirs />}
    </>
  );
}

function Faster({ first: { review, by } }: { first: FirstReview }) {
  const name = useName(by) ?? by;
  return <Note><b>Your decision was not saved.</b> {name || "someone else"} {review} this call first.</Note>;
}

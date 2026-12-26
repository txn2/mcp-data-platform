import { useState } from "react";

import { reviewedBefore, useCall, useReviewCall, type CallRow, type FirstReview, type ReviewAct, type ReviewGiven } from "@/api/portal/hooks/calls";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { DialogClose } from "@/components/ui/dialog";
import { Loading, LoadingRows, NotLoaded, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { toast } from "@/lib/toast";
import { publishedText } from "./page/requestText";
import { listedOn, nameOf, whatRan } from "./words";

const NOTE_MAX = 1000;
const DONE: Record<ReviewAct, string> = { promote: "Published", reject: "Declined", unpublish: "No longer published", "put-back": "Returned to the review list" };
const BACK: Partial<Record<ReviewAct, ReviewAct>> = { promote: "unpublish", reject: "put-back" };

/** The four things that can be done about publishing a call. Publishing and declining can be taken back from the message about them. */
export function useReview(all: boolean) {
  const review = useReviewCall(all);
  const run = async (id: string, act: ReviewAct, given?: ReviewGiven) => {
    await review.mutateAsync({ id, act, given });
    const back = BACK[act];
    const refused = (e: Error) => toast({ text: `The call could not be unpublished. ${e.message}` });
    toast({ text: DONE[act], undo: back && (() => review.mutate({ id, act: back }, { onSuccess: () => toast({ text: DONE[back] }), onError: refused })) });
  };
  return { run, busy: review.isPending };
}

export type Asking = "promote" | "reject" | "unpublish";

interface Props {
  all: boolean;
  call: CallRow;
  /** What is typed for declining. It is kept when the question is closed. */
  note: string;
  onNote: (note: string) => void;
  onClose: () => void;
  onDone?: () => void;
  /** Somebody else was faster. */
  onFirst: (first: FirstReview) => void;
}

/** Asks before a call is published, declined or taken back. */
export function ReviewSheet({ asking, ...props }: Props & { asking: Asking }) {
  if (asking === "promote") return <Publish {...props} />;
  return asking === "reject" ? <Decline {...props} /> : <TakeBack {...props} />;
}

/** Does it, and says what stood in the way. */
function useDoing({ all, call, onClose, onDone, onFirst }: Props, act: ReviewAct) {
  const { run, busy } = useReview(all);
  const [failure, setFailure] = useState("");
  const go = async (given?: ReviewGiven) => {
    setFailure("");
    try {
      await run(call.id, act, given);
      onClose();
      onDone?.();
    } catch (error) {
      const first = reviewedBefore(error);
      if (first) {
        onClose();
        onFirst(first);
      } else setFailure(error instanceof Error ? error.message : "The connection dropped.");
    }
  };
  return { go, busy, failure };
}

const NOT = (what: string, why: string) => why && <Note tone="error"><b>{what}</b> {why}</Note>;

const TEXT = "max-h-55 overflow-auto rounded-md border bg-background px-2.5 py-2 font-mono text-code whitespace-pre-wrap wrap-anywhere focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring";
const Shown = ({ label, text }: { label: string; text: string }) => <pre tabIndex={0} role="region" aria-label={label} className={TEXT}>{text}</pre>;

/** What a request sent, which its page knows and the list does not, and whether it is published too. */
function useSent({ all, call }: Props) {
  const request = call.kind === "api";
  const read = useCall(all, call.id, request);
  const [out, setOut] = useState(false);
  const text = read.data?.values ? publishedText(read.data.values) : "";
  const waits = request && read.isPending;
  return { text, waits, out, setOut, failed: request && read.isError && !read.data, onRetry: () => void read.refetch(), given: { with_values: text !== "" && !out } };
}

function Sent({ text, waits, failed, onRetry, out, setOut }: ReturnType<typeof useSent>) {
  if (waits) return <Loading label="Loading the request values"><LoadingRows rows={2} /></Loading>;
  if (failed) return <NotLoaded what="The request values" still="If you publish now, the values are left out." onRetry={onRetry} />;
  if (!text) return null;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <p>{out ? "These values are not published." : "Everyone who can use this API will see these values."}</p>
      <Shown label="Request values" text={text} />
      <CheckField label="Do not publish these values" help="Only the name, the reason, the method and the operation are published." value={out} onChange={setOut} />
    </div>
  );
}

function Publish(props: Props) {
  const { call, onClose } = props;
  const sent = useSent(props);
  const { go, busy, failure } = useDoing(props, "promote");
  return (
    <Sheet
      open kind="small" title="Publish this call?" about={nameOf(call)} dirty={false} startAt="title" busy={busy} onClose={onClose} onSubmit={() => void go(sent.given)}
      failure={NOT("The call could not be published.", failure)}
      footer={<><DialogClose asChild><Button type="button" variant="outline" disabled={busy}>Cancel</Button></DialogClose><Button type="submit" disabled={sent.waits} busy={busy && "Publishing…"}>Publish</Button></>}
    >
      <Shown label="Query or request" text={whatRan(call)} />
      <Sent {...sent} />
      <p>The call and its reason are listed {listedOn(call)}, so that people and assistants can reuse it. Results are not published. You can unpublish it at any time.</p>
    </Sheet>
  );
}

const KEPT = { title: "Close without declining?", text: "Your text is kept until you leave the page.", leave: "Close", stay: "Keep writing" };

function Decline(props: Props) {
  const { call, note, onNote, onClose } = props;
  const { go, busy, failure } = useDoing(props, "reject");
  return (
    <Sheet
      open kind="small" title="Decline this call?" about={nameOf(call)} dirty={note.trim() !== ""} question={KEPT} busy={busy} onClose={onClose} onSubmit={() => void go({ note: note.trim() })}
      failure={NOT("The call could not be declined.", failure)}
      footer={<><DialogClose asChild><Button type="button" variant="outline" disabled={busy}>Cancel</Button></DialogClose><Button type="submit" busy={busy && "Declining…"}>Decline</Button></>}
    >
      <p>The call is removed from the review list. It is not deleted, and you can return it to the list at any time.</p>
      <TextAreaField label="Reason" rows={3} max={NOTE_MAX} value={note} onChange={onNote} help="Shown on the page of the call." />
    </Sheet>
  );
}

function TakeBack(props: Props) {
  const { go, busy, failure } = useDoing(props, "unpublish");
  return (
    <ConfirmDialog
      open title="Unpublish this call?" confirmLabel="Unpublish" busyLabel="Unpublishing…" cancelLabel="Cancel" loading={busy} onOpenChange={(open) => !open && props.onClose()} onConfirm={() => go()}
      description="Other people can no longer find this call. Items that were created from it are not affected." error={failure && `The call is still published. ${failure}`}
    />
  );
}

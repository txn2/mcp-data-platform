import { useEffect, useId, useRef, useState } from "react";
import { useCaptureThreadInsight } from "@/api/portal/hooks";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { whyNot } from "@/lib/discussion";
import { cn } from "@/lib/utils";
import { useDraft, useLeave } from "../draftGuard";
import { checkInsightText } from "./captureContent";

interface Props {
  threadId: string;
  /** What the box starts with. */
  text: string;
  /** It was sent, or given up. */
  onClose: () => void;
}

const NOT_SENT = { title: "Throw away your changes?", text: "It has not been sent to Knowledge." };

/**
 * CaptureInsightPanel sends what was learned in a thread to the Knowledge
 * review queue (#662). A text over the server's limit is never cut (#2546): a
 * cut one could read as complete to the reviewer, so the writer shortens it.
 */
export function CaptureInsightPanel({ threadId, text: start, onClose }: Props) {
  const capture = useCaptureThreadInsight();
  const [text, setText] = useState(start);
  useDraft(text !== start && !capture.isSuccess ? NOT_SENT : null);
  const leave = useLeave();
  const check = checkInsightText(text);
  const ids = useId();
  const box = useRef<HTMLTextAreaElement>(null);
  // After the menu it was opened from has closed, which puts the cursor on its button.
  useEffect(() => {
    const t = setTimeout(() => box.current?.focus(), 50);
    return () => clearTimeout(t);
  }, []);
  return (
    <form
      className="grid grid-cols-[minmax(0,1fr)] gap-2 rounded-md border p-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (check.ok && !capture.isPending) capture.mutate({ threadId, content: text }, { onSuccess: onClose });
      }}
    >
      <label htmlFor={ids} className="font-semibold">What was learned?</label>
      <p className="text-xs text-muted-foreground">A reviewer checks it before assistants can use it. This thread is set to Resolved, and links to it once it is accepted.</p>
      <Textarea ref={box} id={ids} rows={4} disabled={capture.isPending} aria-invalid={!check.ok || undefined} aria-describedby={`${ids}-said`} className="max-h-80 resize-y" value={text} onChange={(e) => setText(e.target.value)} />
      <div id={`${ids}-said`} className="flex flex-wrap justify-between gap-x-3 text-xs text-muted-foreground">
        <span className={cn(!check.ok && "text-destructive")}>{check.hint}</span>
        <span className="tabular-nums">{check.count}</span>
      </div>
      {capture.isError && <p role="alert" className="text-destructive">It was not sent: {whyNot(capture.error)} Your text is still here.</p>}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={!check.ok} busy={capture.isPending && "Sending…"}>Send to Knowledge</Button>
        <Button type="button" variant="outline" disabled={capture.isPending} onClick={() => leave(onClose)}>Cancel</Button>
      </div>
    </form>
  );
}

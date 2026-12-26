import type { InsightDetail } from "@/api/portal/hooks/insights";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Part } from "../parts/ThingPage";

/** Why a decision was not saved. */
export interface Failure {
  why: string;
  /** Another text is shown now, so it is a new decision and not the same one again. */
  newer: boolean;
}

export interface DecisionProps {
  insight: InsightDetail;
  mine: boolean;
  /** Why the last try was not saved. */
  failure: Failure | null;
  approving: boolean;
  onApprove: () => void;
  onDecline: () => void;
  onOutdate: () => void;
}

/** Approve and Decline. On a phone they stay at the foot of the screen. */
export function DecisionButtons({ failure, approving, onApprove, onDecline }: DecisionProps) {
  return (
    <>
      {failure && <Note tone="error" className="w-full"><b>It was not saved.</b> {failure.why} Nothing is decided yet.</Note>}
      <div className="flex flex-1 flex-wrap gap-2 max-md:*:flex-1">
        <Button type="button" aria-keyshortcuts="a" busy={approving && "Approving…"} onClick={onApprove}>{failure && !failure.newer ? "Try again" : "Approve"}</Button>
        <Button type="button" variant="outline" aria-keyshortcuts="d" disabled={approving} onClick={onDecline}>Decline…</Button>
      </div>
    </>
  );
}

/** What a reviewer is asked about an insight, by how it stands. */
export function InsightDecision(props: DecisionProps & { /** The buttons stand at the foot of the screen. */ narrow: boolean }) {
  const { insight, mine, narrow, approving, onDecline, onOutdate } = props;
  const name = useName(insight.found_by) ?? insight.found_by;
  const { approve, decline, outdate } = insight.may;
  if (approve) {
    return (
      <Part title={narrow ? "What your decision does" : "Is it true?"}>
        <p>{mine ? "You found it yourself. The record says that you also reviewed it." : <><bdi>{name}</bdi> will be notified of your decision and will see your name.</>}</p>
        {!narrow && <DecisionButtons {...props} />}
        <p className="text-muted-foreground">Approving confirms the insight is true. No page or table changes until you ask your assistant to apply the approved insights.</p>
        {outdate && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" disabled={approving} onClick={onOutdate}>Something else says it already…</Button>}
        {!narrow && <p className="text-xs text-muted-foreground">Keys: A approves, D declines, J and K go to the next one and the one before.</p>}
      </Part>
    );
  }
  if (decline) {
    return (
      <Part title="Changed your mind?">
        <p>You can still decline it until it is added to a page or the catalog.</p>
        <div><Button type="button" variant="outline" onClick={onDecline}>Decline after all…</Button></div>
      </Part>
    );
  }
  if (!outdate) return null;
  return (
    <Part title="Is it still true?">
      <p>If a newer insight replaces this one, select it here. It then no longer appears in search.</p>
      <div><Button type="button" variant="outline" onClick={onOutdate}>It is out of date…</Button></div>
    </Part>
  );
}

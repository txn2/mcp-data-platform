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
      {failure && <Note tone="error" className="w-full"><b>Your decision could not be saved.</b> {failure.why} Try again.</Note>}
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
      <Part title={narrow ? "Your decision" : "Review"}>
        <p>{mine ? "You reported this insight yourself. The history shows that you also reviewed it." : <><bdi>{name}</bdi> will be notified of your decision and will see your name.</>}</p>
        {!narrow && <DecisionButtons {...props} />}
        <p className="text-muted-foreground">Approving confirms that the insight is correct. Pages and tables are not changed until you ask your assistant to apply approved insights.</p>
        {outdate && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" disabled={approving} onClick={onOutdate}>Already documented…</Button>}
        {!narrow && <p className="text-xs text-muted-foreground">Keyboard shortcuts: A approve, D decline, J next, K previous.</p>}
      </Part>
    );
  }
  if (decline) {
    return (
      <Part title="Change decision">
        <p>You can still decline it until it is added to a page or the catalog.</p>
        <div><Button type="button" variant="outline" onClick={onDecline}>Decline…</Button></div>
      </Part>
    );
  }
  if (!outdate) return null;
  return (
    <Part title="Outdated?">
      <p>If this insight is no longer correct, mark it as outdated. It is then removed from search.</p>
      <div><Button type="button" variant="outline" onClick={onOutdate}>Mark as outdated…</Button></div>
    </Part>
  );
}

import type { InsightDetail } from "@/api/portal/hooks/insights";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Note } from "@/components/ui/say";
import { plural } from "@/lib/values";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { orSay } from "../parts/sending";

const Text = ({ insight }: { insight: InsightDetail }) => <div className="rounded-md border px-3 py-2 text-foreground"><MarkdownRenderer content={insight.text} bare /></div>;

/** In a form about one insight: it was corrected while the form was open. */
export function NewerNote({ insight }: { insight: InsightDetail }) {
  return <Note tone="warn" title="It was corrected since you read it. This is the new text:"><MarkdownRenderer content={insight.text} bare /></Note>;
}

/** Insights that were corrected before a decision about them arrived. They are read, and then decided or left. */
export function NewerQuestion({ insights, declining, onDecide, onClose }: { insights: InsightDetail[]; declining: boolean; onDecide: () => Promise<void>; onClose: () => void }) {
  const one = insights.length === 1;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`${one ? "This insight was" : `${plural(insights.length, "insight")} were`} corrected since you read ${one ? "it" : "them"}`}
      description={
        <div className="grid gap-2">
          <p>{one ? "It still waits. This is the new text:" : "They still wait. These are the new texts:"}</p>
          {insights.map((i) => <Text key={i.id} insight={i} />)}
        </div>
      }
      confirmLabel={declining ? "Decline" : "Approve"}
      cancelLabel="Decide later"
      onConfirm={() => orSay(declining ? "Nothing was declined" : "Nothing was approved", onDecide)}
    />
  );
}

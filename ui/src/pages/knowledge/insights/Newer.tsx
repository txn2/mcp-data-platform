import type { InsightDetail } from "@/api/portal/hooks/insights";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Note } from "@/components/ui/say";
import { plural } from "@/lib/values";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { orSay } from "../parts/sending";

const Text = ({ insight }: { insight: InsightDetail }) => <div className="rounded-md border px-3 py-2 text-foreground"><MarkdownRenderer content={insight.text} bare /></div>;

/** In a form about one insight: it was corrected while the form was open. */
export function NewerNote({ insight }: { insight: InsightDetail }) {
  return <Note tone="warn" title="This insight was edited. Latest text:"><MarkdownRenderer content={insight.text} bare /></Note>;
}

/** Insights that were corrected before a decision about them arrived. They are read, and then decided or left. */
export function NewerQuestion({ insights, declining, onDecide, onClose }: { insights: InsightDetail[]; declining: boolean; onDecide: () => Promise<void>; onClose: () => void }) {
  const one = insights.length === 1;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`${one ? "This insight was" : `${plural(insights.length, "insight")} were`} edited since you opened ${one ? "it" : "them"}`}
      description={
        <div className="grid gap-2">
          <p>{one ? "It is still waiting for review. Latest text:" : "They are still waiting for review. Latest texts:"}</p>
          {insights.map((i) => <Text key={i.id} insight={i} />)}
        </div>
      }
      confirmLabel={declining ? "Decline" : "Approve"}
      cancelLabel="Cancel"
      onConfirm={() => orSay(declining ? "The insights could not be declined" : "The insights could not be approved", onDecide)}
    />
  );
}

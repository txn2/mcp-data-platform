import { CheckCircle2 } from "lucide-react";
import { useSignoff } from "@/api/portal/hooks";
import { Badge } from "@/components/ui/badge";
import { Note } from "@/components/ui/say";

/** signoffNote says who the count is out of: the owner and the people the item is shared with. */
export function signoffNote(stakeholders: number): string {
  const shared = stakeholders - 1;
  const people = shared === 1 ? "the person" : `the ${shared} people`;
  return `The owner and ${people} it is shared with. An Approval counts once per person.`;
}

// SignoffBadge reads "Signed off by N of M" for an asset or collection (#603,
// #2908), where its threads are listed: M is its owner and the people it is
// shared with, N the ones among them who left an Approval. An item shared with
// nobody has no badge: its owner alone is not a sign-off.
export function SignoffBadge({
  targetType,
  id,
  enabled = true,
}: {
  targetType: "assets" | "collections";
  id: string;
  enabled?: boolean;
}) {
  const { data } = useSignoff(targetType, id, enabled);
  if (!data || data.stakeholders <= 1) return null;
  const complete = data.signed_off >= data.stakeholders;
  const note = signoffNote(data.stakeholders);
  return (
    <Badge variant={complete ? "success" : "muted"} className="font-normal" title={note}>
      <CheckCircle2 /> Signed off by {data.signed_off} of {data.stakeholders}
    </Badge>
  );
}

/** Who has approved an item, over its threads; or who is against it, while that thread is open. */
export function SignoffNote({ targetType, id, against }: { targetType: "assets" | "collections"; id: string; against?: string }) {
  const { data } = useSignoff(targetType, id);
  if (!data || data.stakeholders <= 1) return null;
  const { signed_off: yes, stakeholders: all } = data;
  const count = `${yes} of ${all} people have approved this.`;
  if (against) return <Note tone="warn" title={`${against} declined this.`}>{count}</Note>;
  if (yes >= all) return <Note title={`All ${all} people have approved this.`} />;
  return <Note title={count}>{signoffNote(all)}</Note>;
}

/** signoffTargetOf is the sign-off route an item's threads take, or null for one with no sign-off. */
export function signoffTargetOf(type: string, id: string | undefined): { targetType: "assets" | "collections"; id: string } | null {
  if (!id) return null;
  if (type === "asset") return { targetType: "assets", id };
  if (type === "collection") return { targetType: "collections", id };
  return null;
}

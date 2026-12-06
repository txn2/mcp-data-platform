import { CheckCircle2 } from "lucide-react";
import { useSignoff } from "@/api/portal/hooks";
import { Badge } from "@/components/ui/badge";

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
  withNote = false,
}: {
  targetType: "assets" | "collections";
  id: string;
  enabled?: boolean;
  /** Says under the badge who the count is out of, where an item's threads are listed. */
  withNote?: boolean;
}) {
  const { data } = useSignoff(targetType, id, enabled);
  if (!data || data.stakeholders <= 1) return null;
  const complete = data.signed_off >= data.stakeholders;
  const note = signoffNote(data.stakeholders);
  const badge = (
    <Badge variant={complete ? "success" : "muted"} className="font-normal" title={note}>
      <CheckCircle2 /> Signed off by {data.signed_off} of {data.stakeholders}
    </Badge>
  );
  if (!withNote) return badge;
  return (
    <div className="space-y-0.5">
      {badge}
      <p className="text-xs text-muted-foreground">{note}</p>
    </div>
  );
}

/** signoffTargetOf is the sign-off route an item's threads take, or null for one with no sign-off. */
export function signoffTargetOf(type: string, id: string | undefined): { targetType: "assets" | "collections"; id: string } | null {
  if (!id) return null;
  if (type === "asset") return { targetType: "assets", id };
  if (type === "collection") return { targetType: "collections", id };
  return null;
}

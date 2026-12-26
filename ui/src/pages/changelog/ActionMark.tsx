import { Plus, RotateCcw, Trash2 } from "lucide-react";

import type { ChangeAction } from "@/api/admin/hooks/changes";
import { cn } from "@/lib/utils";

const MARKS = {
  created: { word: "Created", icon: Plus },
  deleted: { word: "Deleted", icon: Trash2 },
  original: { word: "Back to the original", icon: RotateCcw },
};

/** What was done, with a sign beside what is more than a change. */
export function ActionMark({ action }: { action: ChangeAction }) {
  if (action === "changed") return <>Changed</>;
  const { word, icon: Icon } = MARKS[action];
  return <span className={cn("inline-flex items-center gap-1 align-bottom", action === "deleted" && "text-destructive")}><Icon aria-hidden className="size-3.5 shrink-0" />{word}</span>;
}

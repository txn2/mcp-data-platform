import type { WorkState } from "@/api/portal/hooks/work";
import { cn } from "@/lib/utils";
import { stateOf } from "./workWords";

/** Where a work item stands, as a picture and a word. */
export function StateMark({ state, className }: { state: WorkState; className?: string }) {
  const { title, icon: Icon, look } = stateOf(state);
  return <span className={cn("inline-flex items-center gap-1.5 font-medium", look, className)}><Icon aria-hidden className="size-4 shrink-0" />{title}</span>;
}

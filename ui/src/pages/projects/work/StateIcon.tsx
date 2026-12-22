import { Circle, CircleCheck, CircleDashed, CircleDot, CircleSlash } from "lucide-react";
import type { WorkState } from "@/api/portal/hooks/work";

const ICON = {
  backlog: { Icon: CircleDashed, tone: "text-muted-foreground" },
  todo: { Icon: Circle, tone: "text-foreground/70" },
  doing: { Icon: CircleDot, tone: "text-primary" },
  blocked: { Icon: CircleSlash, tone: "text-destructive" },
  closed: { Icon: CircleCheck, tone: "text-green-600 dark:text-green-400" },
} as const;

/** StateIcon is a work item state's mark, the same on the board, the list and the pages. */
export function StateIcon({ state, className = "size-3.5" }: { state: WorkState; className?: string }) {
  const { Icon, tone } = ICON[state] ?? ICON.backlog;
  return <Icon className={`${className} flex-none ${tone}`} aria-hidden="true" />;
}

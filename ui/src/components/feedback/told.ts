import type { StatusTold } from "@/api/portal/types";
import { sayHour } from "@/lib/values";

/**
 * Who a change of status reaches, and when (#2908): whoever wrote it and the
 * others in the conversation who can still open it, once it can no longer be
 * undone.
 */
export function sayTold(n: StatusTold | undefined, author: string): string {
  if (!n || (!n.author && n.others === 0)) return "No one else is notified.";
  const at = sayHour(new Date(n.at));
  const others = n.others === 1 ? "1 other person" : `${n.others} other people`;
  if (n.author && n.others > 0) return `${author} and ${others} will be notified at ${at} unless you undo it.`;
  if (n.author) return `${author} will be notified at ${at} unless you undo it.`;
  return n.others === 1 ? `1 person will be notified at ${at} unless you undo it.` : `${n.others} people will be notified at ${at} unless you undo it.`;
}

import type { One } from "../page/useOne";
import { toAutomation } from "../routes";

export interface Shown {
  version: number;
  /** Compared with this one. Left out: with the one before it. */
  against?: number;
  code?: boolean;
}

/** The address of one version. It keeps what was searched for in the list. */
export function toShown({ id, base, currentPath }: Pick<One, "id" | "base" | "currentPath">, shown: Shown | null): string {
  const q = new URLSearchParams(/\?([^#]*)/.exec(currentPath)?.[1]);
  ["version", "with", "show", "line"].forEach((k) => q.delete(k));
  if (shown) {
    q.set("version", String(shown.version));
    if (shown.against) q.set("with", String(shown.against));
    if (shown.code) q.set("show", "code");
  }
  const text = q.toString();
  return `${toAutomation(id, "versions", base)}${text ? `?${text}` : ""}`;
}

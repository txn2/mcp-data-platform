import type { ReactNode } from "react";
import { CircleCheck, TriangleAlert } from "lucide-react";

/** How a try went, beside the button that started it. */
export function Said({ ok, children }: { ok?: boolean; children: ReactNode }) {
  const Sign = ok ? CircleCheck : TriangleAlert;
  return <span className={ok ? "text-ok" : "text-destructive"}><Sign aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />{children}</span>;
}

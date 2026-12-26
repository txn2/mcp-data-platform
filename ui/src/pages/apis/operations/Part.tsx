import type { ReactNode, Ref } from "react";

import { cn } from "@/lib/utils";

/** One part of the page of an operation, under its own title. */
export function Part({ title, titleRef, className, children }: { title: string; titleRef?: Ref<HTMLHeadingElement>; className?: string; children: ReactNode }) {
  return (
    <section aria-label={title} className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-3 rounded-lg border bg-card p-3.5", className)}>
      <h3 ref={titleRef} tabIndex={-1} className="text-base font-semibold outline-none">{title}</h3>
      {children}
    </section>
  );
}

import type { ReactNode } from "react";

import { inBase } from "@/lib/inApp";

/** Another page of the portal, read beside the one that is being written. */
export function NewTabLink({ to, children }: { to: string; children: ReactNode }) {
  return <a href={inBase(to)} target="_blank" rel="noopener" className="text-link wrap-anywhere hover:underline max-md:inline-flex max-md:min-h-11 max-md:min-w-11 max-md:items-center">{children}<span className="sr-only"> (opens a new tab)</span></a>;
}

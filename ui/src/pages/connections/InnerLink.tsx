import type { ReactNode } from "react";

import { IN_TEXT } from "@/components/ui/in-text";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";

/** A link in a list or a text to another page of the portal. `inText` is for one inside a sentence. */
export function InnerLink({ to, go, inText = false, className, children }: { to: string; go: (path: string) => void; inText?: boolean; className?: string; children: ReactNode }) {
  return <a href={inBase(to)} onClick={openHere(() => go(to))} className={cn("inline-block rounded-sm text-link outline-none wrap-anywhere hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring", inText ? IN_TEXT : "max-md:min-h-11 max-md:min-w-11 max-md:content-center", className)}>{children}</a>;
}

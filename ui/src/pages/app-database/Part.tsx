import type { ComponentProps } from "react";

import { SectionCard } from "@/components/patterns/SectionCard";

/** One card of a database's page. What is in it stands below each other with room between. */
export function Part({ children, ...card }: ComponentProps<typeof SectionCard>) {
  return <SectionCard {...card}><div className="grid min-w-0 grid-cols-[minmax(0,1fr)] justify-items-stretch gap-3">{children}</div></SectionCard>;
}

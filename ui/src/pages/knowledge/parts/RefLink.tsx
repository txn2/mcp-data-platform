import type { ReactNode } from "react";

import { ItemLink } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import type { Navigate } from "./KnowledgeFrame";
import { iconOf, pathOf } from "./targets";

/** A page, table, term or insight by its name, which opens it where it can be opened. */
export function RefLink({ reference, to, name, kind, onNavigate }: { reference?: string; /** A place on its page. */ to?: string; name: string; kind: string; onNavigate: Navigate }) {
  const path = to ?? pathOf(reference);
  if (!path) return <bdi className="wrap-anywhere">{name}</bdi>;
  return <ItemLink icon={kind ? iconOf(kind) : undefined} name={name} href={inBase(path)} onOpen={() => onNavigate(path)} />;
}

/** Things of one kind, each on a line of its own. */
export function Lines({ children, label }: { children: ReactNode; label?: string }) {
  return <ul aria-label={label} className="grid *:border-b *:py-1.5 *:last:border-b-0">{children}</ul>;
}

import type { ReactNode } from "react";

import { AttributeChips } from "@/components/attributes/AttributeChips";
import { AttributeFilter } from "@/components/attributes/AttributeFilter";
import { byAttributes } from "@/components/attributes/termList";
import { withAttributeParam } from "@/components/attributes/attributeTerms";
import type { Navigate } from "../words";

const cut = (path: string) => path.split(/\?|#/);

/** The attributes a list is narrowed by. They stand in the address. */
export function useAttributes(currentPath: string, onNavigate: Navigate): { terms: string[]; narrowedBy: ReturnType<typeof byAttributes>; tools: (total: number) => ReactNode; chips: ReactNode } {
  const [path, search = ""] = cut(currentPath);
  const terms = new URLSearchParams(search).getAll("attr");
  const set = (next: string[]) => onNavigate(`${path}${withAttributeParam(search, next)}`, { replace: true });
  return { terms, narrowedBy: byAttributes(terms, set), tools: (total) => <AttributeFilter kind="automation" terms={terms} onChange={set} total={total} />, chips: <AttributeChips kind="automation" terms={terms} onChange={set} /> };
}

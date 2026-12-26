import { BookA, BookOpen, Boxes, Folder, Layers, Lightbulb, Package, ScrollText, Table2, Tag, type LucideIcon } from "lucide-react";

import type { ChangeKind } from "@/api/portal/hooks/knowledgeChanges";
import { pathOfRef } from "@/lib/entityRefs";

/** What insights and changes are written into. */
export const TARGETS: Record<ChangeKind, { word: string; icon: LucideIcon }> = {
  page: { word: "Knowledge page", icon: BookOpen },
  table: { word: "Table", icon: Table2 },
  term: { word: "Term", icon: BookA },
  tag: { word: "Tag", icon: Tag },
  domain: { word: "Domain", icon: Layers },
  data_product: { word: "Data product", icon: Package },
  instructions: { word: "Instructions for assistants", icon: ScrollText },
  other: { word: "Something else", icon: Boxes },
};

const REFERENCES: Record<string, ChangeKind> = { knowledge_page: "page", dataset: "table", column: "table", glossary_term: "term" };

/** The picture of what a reference names. The server calls some kinds by the name in the reference. */
export function iconOf(kind: string): LucideIcon {
  if (kind === "insight") return Lightbulb;
  if (kind === "glossary_node") return Folder;
  return TARGETS[(REFERENCES[kind] ?? kind) as ChangeKind]?.icon ?? Boxes;
}

const INSIGHT = "mcp:insight:";

/** Where a reference opens in the portal, or null when it has no page. */
export const pathOf = (reference: string | undefined): string | null => {
  if (!reference) return null;
  if (reference.startsWith(INSIGHT)) return `/knowledge/insights/${encodeURIComponent(reference.slice(INSIGHT.length))}`;
  return pathOfRef(reference);
};

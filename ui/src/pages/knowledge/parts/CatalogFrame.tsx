import type { ReactNode } from "react";

import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useIsMobile } from "@/hooks/useIsMobile";
import { CATALOG_PARTS, partPath, type CatalogPart } from "./catalogPlaces";
import { KnowledgeFrame, type Navigate } from "./KnowledgeFrame";

const PARTS = CATALOG_PARTS.map(({ id, label }) => ({ value: id, label, text: label }));
const LABEL = "Part of the catalog";

/** The catalog's lists stand under one tab, with one control that goes between them. */
export function CatalogFrame({ part, onNavigate, children }: { part: CatalogPart; onNavigate: Navigate; children: ReactNode }) {
  const phone = useIsMobile();
  const go = (to: string) => onNavigate(partPath(to as CatalogPart));
  return (
    <KnowledgeFrame tab="catalog" about={CATALOG_PARTS.find((p) => p.id === part)!.about} onNavigate={onNavigate}>
      {phone
        ? <Select value={part} onValueChange={go}><SelectTrigger aria-label={LABEL}><SelectValue /></SelectTrigger><SelectContent>{PARTS.map((p) => <SelectItem key={p.value} value={p.value}>{p.label}</SelectItem>)}</SelectContent></Select>
        : <SegmentedControl label={LABEL} value={part} onChange={go} options={PARTS} />}
      {children}
    </KnowledgeFrame>
  );
}

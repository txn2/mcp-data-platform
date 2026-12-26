import type { ReactNode } from "react";

import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useIsMobile } from "@/hooks/useIsMobile";
import { CATALOG_PARTS, partPath, type CatalogPart } from "./catalogPlaces";
import { KnowledgeFrame, type Navigate } from "./KnowledgeFrame";

const PARTS = CATALOG_PARTS.map(({ id, label }) => ({ value: id, label, text: label }));
const LABEL = "Catalog list";

/** Goes between the lists of the catalog. */
export function CatalogParts({ part, onNavigate }: { part: CatalogPart; onNavigate: Navigate }) {
  const phone = useIsMobile();
  const go = (to: string) => onNavigate(partPath(to as CatalogPart));
  if (!phone) return <SegmentedControl label={LABEL} value={part} onChange={go} options={PARTS} />;
  return <Select value={part} onValueChange={go}><SelectTrigger aria-label={LABEL}><SelectValue /></SelectTrigger><SelectContent>{PARTS.map((p) => <SelectItem key={p.value} value={p.value}>{p.label}</SelectItem>)}</SelectContent></Select>;
}

/** The lists of the catalog under their one tab. */
export function CatalogFrame({ part, onNavigate, children }: { part: CatalogPart; onNavigate: Navigate; children: ReactNode }) {
  return (
    <KnowledgeFrame tab="catalog" about={CATALOG_PARTS.find((p) => p.id === part)!.about} bar={<CatalogParts part={part} onNavigate={onNavigate} />} onNavigate={onNavigate}>
      {children}
    </KnowledgeFrame>
  );
}

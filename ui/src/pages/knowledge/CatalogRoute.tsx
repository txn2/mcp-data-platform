import { catalogHref, catalogKind } from "@/lib/entityRefs";
import type { DefinitionKind } from "@/api/portal/catalog";
import { DefinitionPage } from "./definitions/DefinitionPage";
import type { KnowledgePageProps } from "./parts/KnowledgeFrame";
import { PART_OF } from "./parts/catalogPlaces";
import { TablePage } from "./tables/TablePage";
import { TablesPage } from "./tables/TablesPage";

const referenceIn = (path: string) => new URLSearchParams(/\?[^#]*/.exec(path)?.[0]).get("ref");

/** The catalog's address: all tables, or the one thing that `ref` names. */
export function CatalogRoute(props: KnowledgePageProps) {
  const reference = referenceIn(props.currentPath);
  if (!reference) return <TablesPage {...props} />;
  // A column opens at its place in its table.
  if (catalogKind(reference) === "column") return <CatalogRoute {...props} currentPath={catalogHref(reference)!} />;
  const kind = catalogKind(reference) as DefinitionKind;
  if (kind in PART_OF) return <DefinitionPage key={reference} {...props} reference={reference} kind={kind} />;
  return <TablePage {...props} reference={reference} />;
}

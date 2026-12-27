import type { ComponentType } from "react";

import { lazyPage } from "@/components/layout/lazyPage";
import { newIn } from "./definitions/address";
import { CatalogParts } from "./parts/CatalogFrame";
import { CATALOG_PARTS, partPath } from "./parts/catalogPlaces";
import { KnowledgeFrame, type KnowledgePageProps } from "./parts/KnowledgeFrame";
import { KNOWLEDGE_TRASH, type KnowledgeTab } from "./parts/knowledgeParts";

// The pages of the Knowledge section by their addresses, each loaded when it
// is opened. lib/portalRoutes knows the same addresses.

const SearchAllPage = lazyPage(() => import("./search/SearchAllPage").then((m) => ({ default: m.SearchAllPage })));
const PagesPage = lazyPage(() => import("./pages/PagesPage").then((m) => ({ default: m.PagesPage })));
const TrashPage = lazyPage(() => import("./pages/TrashPage").then((m) => ({ default: m.TrashPage })));
const NewPage = lazyPage(() => import("./pages/NewPage").then((m) => ({ default: m.NewPage })));
const ReadPage = lazyPage(() => import("./pages/ReadPage").then((m) => ({ default: m.ReadPage })));
const EditPage = lazyPage(() => import("./pages/EditPage").then((m) => ({ default: m.EditPage })));
const GraphPage = lazyPage(() => import("./graph/GraphPage").then((m) => ({ default: m.GraphPage })));
const InsightsPage = lazyPage(() => import("./insights/InsightsPage").then((m) => ({ default: m.InsightsPage })));
const InsightPage = lazyPage(() => import("./insights/InsightPage").then((m) => ({ default: m.InsightPage })));
const ChangesPage = lazyPage(() => import("./changes/ChangesPage").then((m) => ({ default: m.ChangesPage })));
const ChangePage = lazyPage(() => import("./changes/ChangePage").then((m) => ({ default: m.ChangePage })));
const MemoriesPage = lazyPage(() => import("./memory/MemoriesPage").then((m) => ({ default: m.MemoriesPage })));
const MemoryPage = lazyPage(() => import("./memory/MemoryPage").then((m) => ({ default: m.MemoryPage })));
const CatalogRoute = lazyPage(() => import("./CatalogRoute").then((m) => ({ default: m.CatalogRoute })));
const GlossaryPage = lazyPage(() => import("./definitions/DefinitionsPage").then((m) => ({ default: m.GlossaryPage })));
const TagsPage = lazyPage(() => import("./definitions/DefinitionsPage").then((m) => ({ default: m.TagsPage })));
const DomainsPage = lazyPage(() => import("./definitions/DefinitionsPage").then((m) => ({ default: m.DomainsPage })));
const DataProductsPage = lazyPage(() => import("./definitions/DefinitionsPage").then((m) => ({ default: m.DataProductsPage })));

type Page = ComponentType<KnowledgePageProps>;

/** The lists of the section, which stand under its title and tabs. */
const LISTS: Record<string, [tab: KnowledgeTab, page: Page, about?: string]> = {
  "/knowledge": ["search", SearchAllPage],
  "/knowledge/pages": ["pages", PagesPage],
  [KNOWLEDGE_TRASH.path]: ["pages", TrashPage, KNOWLEDGE_TRASH.about],
  "/knowledge/graph": ["graph", GraphPage],
  "/knowledge/catalog": ["catalog", CatalogRoute],
  "/knowledge/catalog/glossary": ["catalog", GlossaryPage],
  "/knowledge/catalog/tags": ["catalog", TagsPage],
  "/knowledge/catalog/domains": ["catalog", DomainsPage],
  "/knowledge/catalog/data-products": ["catalog", DataProductsPage],
  "/knowledge/insights": ["insights", InsightsPage],
  "/knowledge/changes": ["changes", ChangesPage],
  "/knowledge/memory": ["memory", MemoriesPage],
};

/** One thing of the catalog, or a new one being written, has the page to itself at the address of its list. */
const isOneThing = (path: string) => {
  const asked = new URLSearchParams(/\?[^#]*/.exec(path)?.[0]);
  return asked.has("ref") || newIn(path) !== null;
};

const ONE: [RegExp, ComponentType<KnowledgePageProps & { id: string }>][] = [
  [/^\/knowledge\/pages\/([^/]+)\/edit$/, EditPage],
  [/^\/knowledge\/pages\/([^/]+)$/, ReadPage],
  [/^\/knowledge\/insights\/([^/]+)$/, InsightPage],
  [/^\/knowledge\/changes\/([^/]+)$/, ChangePage],
  [/^\/knowledge\/memory\/([^/]+)$/, MemoryPage],
];

/** One list under the title and the tabs, or one thing of it alone. */
function ListIn({ route, list: [tab, Page, about], ...props }: KnowledgePageProps & { route: string; list: (typeof LISTS)[string] }) {
  const part = tab === "catalog" ? CATALOG_PARTS.find((p) => partPath(p.id) === route) : undefined;
  if (part && isOneThing(props.currentPath)) return <Page {...props} />;
  return (
    <KnowledgeFrame tab={tab} about={part?.about ?? about} bar={part && <CatalogParts part={part.id} onNavigate={props.onNavigate} />} onNavigate={props.onNavigate}>
      <Page key={route} {...props} />
    </KnowledgeFrame>
  );
}

/** The title and the tabs are drawn in one place, so that they stay when another list is opened. */
export function KnowledgeRoutes({ route, ...props }: KnowledgePageProps & { route: string }) {
  if (route === "/knowledge/new") return <NewPage {...props} />;
  const list = LISTS[route];
  if (list) return <ListIn route={route} list={list} {...props} />;
  for (const [pattern, One] of ONE) {
    const id = pattern.exec(route)?.[1];
    if (id) return <One id={decodeURIComponent(id)} {...props} />;
  }
  return null;
}

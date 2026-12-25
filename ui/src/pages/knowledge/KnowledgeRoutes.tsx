import type { ComponentType } from "react";

import { lazyPage } from "@/components/layout/lazyPage";
import type { KnowledgePageProps } from "./parts/KnowledgeFrame";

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

const PAGES: Record<string, ComponentType<KnowledgePageProps>> = {
  "/knowledge": SearchAllPage,
  "/knowledge/pages": PagesPage,
  "/knowledge/trash": TrashPage,
  "/knowledge/new": NewPage,
  "/knowledge/graph": GraphPage,
  "/knowledge/catalog": CatalogRoute,
  "/knowledge/catalog/glossary": GlossaryPage,
  "/knowledge/catalog/tags": TagsPage,
  "/knowledge/catalog/domains": DomainsPage,
  "/knowledge/catalog/data-products": DataProductsPage,
  "/knowledge/insights": InsightsPage,
  "/knowledge/changes": ChangesPage,
  "/knowledge/memory": MemoriesPage,
};

const ONE: [RegExp, ComponentType<KnowledgePageProps & { id: string }>][] = [
  [/^\/knowledge\/pages\/([^/]+)\/edit$/, EditPage],
  [/^\/knowledge\/pages\/([^/]+)$/, ReadPage],
  [/^\/knowledge\/insights\/([^/]+)$/, InsightPage],
  [/^\/knowledge\/changes\/([^/]+)$/, ChangePage],
  [/^\/knowledge\/memory\/([^/]+)$/, MemoryPage],
];

export function KnowledgeRoutes({ route, ...props }: KnowledgePageProps & { route: string }) {
  const Page = PAGES[route];
  if (Page) return <Page {...props} />;
  for (const [pattern, One] of ONE) {
    const id = pattern.exec(route)?.[1];
    if (id) return <One id={decodeURIComponent(id)} {...props} />;
  }
  return null;
}

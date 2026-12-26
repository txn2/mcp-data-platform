export type CatalogTab = "scans" | "settings" | "descriptions" | "import";

export const CATALOG = "/admin/catalog";

/** The parts of the page, as their tabs name them. */
export const TABS: { id: CatalogTab; label: string; path: string }[] = [
  { id: "scans", label: "Scans", path: CATALOG },
  { id: "settings", label: "Settings", path: `${CATALOG}/settings` },
  { id: "descriptions", label: "API descriptions", path: `${CATALOG}/descriptions` },
  { id: "import", label: "Import", path: `${CATALOG}/import` },
];

export const tabPath = (tab: CatalogTab) => TABS.find((t) => t.id === tab)!.path;
export const connectionPath = (kind: string, name: string) => `/admin/connections/${encodeURIComponent(kind)}/${encodeURIComponent(name)}`;
export const apiCatalogPath = (id: string) => `/admin/api-catalogs/${encodeURIComponent(id)}`;
/** What the catalog has of a connection, as readers see it. */
export const tablesPath = (kind: string, name: string) => `/knowledge/catalog?${new URLSearchParams({ "f.connection": `${kind}/${name}` })}`;

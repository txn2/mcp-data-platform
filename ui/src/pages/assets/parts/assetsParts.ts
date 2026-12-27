// The lists of Assets, which its tabs and the search of the portal are made from.

export type AssetsTab = "assets" | "collections" | "views" | "unused" | "duplicates" | "trash";

export interface AssetsPart {
  id: AssetsTab;
  label: string;
  path: string;
  about: string;
}

export const ASSETS_PARTS: AssetsPart[] = [
  { id: "assets", label: "Assets", path: "/assets", about: "Reports, pages, tables and images created by assistants and automations. Shows your assets and those shared with you." },
  { id: "collections", label: "Collections", path: "/collections", about: "Groups of related assets that you can share together." },
  { id: "views", label: "Views", path: "/views", about: "Saved searches. A view always shows the assets that currently match its filters." },
  { id: "unused", label: "Unused", path: "/unused", about: "Assets that have not been opened recently." },
  { id: "duplicates", label: "Possible duplicates", path: "/duplicates", about: "Assets with similar names, descriptions and tags. Their content is not compared." },
  { id: "trash", label: "Trash", path: "/trash", about: "Deleted assets, collections, views and files are kept for 30 days." },
];

const ALL = "Assets and collections of all users.";
export const ADMIN_ASSETS_PARTS: AssetsPart[] = [
  { id: "assets", label: "Assets", path: "/admin/assets", about: ALL },
  { id: "collections", label: "Collections", path: "/admin/collections", about: ALL },
];

/** The tab an address of the section opens, outside administration and in it. */
export const assetsTabOf = (route: string, admin = false) => (admin ? ADMIN_ASSETS_PARTS : ASSETS_PARTS).find((p) => p.path === route)?.id;

import type { ReactNode } from "react";

import { SectionFrame } from "@/components/patterns/SectionFrame";

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** What every page of the section is given. */
export interface PageProps {
  currentPath: string;
  onNavigate: Navigate;
}

export type AssetsTab = "assets" | "collections" | "views" | "unused" | "duplicates" | "trash";

interface Part {
  id: AssetsTab;
  label: string;
  path: string;
  about: string;
}

const PARTS: Part[] = [
  { id: "assets", label: "Assets", path: "/assets", about: "Reports, pages, tables and images created by assistants and automations. Shows your assets and those shared with you." },
  { id: "collections", label: "Collections", path: "/collections", about: "Groups of related assets that you can share together." },
  { id: "views", label: "Views", path: "/views", about: "Saved searches. A view always shows the assets that currently match its filters." },
  { id: "unused", label: "Unused", path: "/unused", about: "Assets that have not been opened recently." },
  { id: "duplicates", label: "Possible duplicates", path: "/duplicates", about: "Assets with similar names, descriptions and tags. Their content is not compared." },
  { id: "trash", label: "Trash", path: "/trash", about: "Deleted assets, collections, views and files are kept for 30 days." },
];

const ALL = "Assets and collections of all users.";
const ADMIN_PARTS: Part[] = [
  { id: "assets", label: "Assets", path: "/admin/assets", about: ALL },
  { id: "collections", label: "Collections", path: "/admin/collections", about: ALL },
];

/** The title and the one row of tabs of every list of the section. */
export function AssetsFrame({ tab, admin = false, ...rest }: {
  tab: AssetsTab;
  /** The lists of everybody's assets and collections. */
  admin?: boolean;
  /** What the tab is for, where that depends on what it shows. */
  about?: string;
  onNavigate: Navigate;
  children: ReactNode;
}) {
  return <SectionFrame title="Assets" parts={admin ? ADMIN_PARTS : PARTS} open={tab} {...rest} />;
}

/** The tab an address of the section opens, outside administration and in it. */
export const assetsTabOf = (route: string, admin = false) => (admin ? ADMIN_PARTS : PARTS).find((p) => p.path === route)?.id;

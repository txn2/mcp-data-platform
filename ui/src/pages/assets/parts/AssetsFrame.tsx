import type { ReactNode } from "react";

import { PageHeader } from "@/components/patterns/PageHeader";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";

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
  { id: "assets", label: "Assets", path: "/assets", about: "Reports, pages, tables and pictures made by assistants and automations, for you or shared with you." },
  { id: "collections", label: "Collections", path: "/collections", about: "Group related assets, put them in order, and share them together." },
  { id: "views", label: "Views", path: "/views", about: "Saved sets of filters for Assets. A view always shows the assets that match now." },
  { id: "unused", label: "Unused", path: "/unused", about: "Assets that nobody has opened recently. Some may still be useful but hard to find." },
  { id: "duplicates", label: "Possible duplicates", path: "/duplicates", about: "Assets with nearly the same name, description and tags. The content is not compared." },
  { id: "trash", label: "Trash", path: "/trash", about: "Deleted assets, collections, views and files are kept for 30 days, then permanently deleted." },
];

const ALL = "The assets and collections of all people on this platform.";
const ADMIN_PARTS: Part[] = [
  { id: "assets", label: "Assets", path: "/admin/assets", about: ALL },
  { id: "collections", label: "Collections", path: "/admin/collections", about: ALL },
];

/** The title and the one row of tabs that every list of the section stands under. */
export function AssetsFrame({ tab, admin = false, about, onNavigate, children }: {
  tab: AssetsTab;
  /** The lists of everybody's assets and collections. */
  admin?: boolean;
  /** What the tab is for, where that depends on what it shows. */
  about?: ReactNode;
  onNavigate: Navigate;
  children: ReactNode;
}) {
  const parts = admin ? ADMIN_PARTS : PARTS;
  const now = parts.find((p) => p.id === tab)!;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">
      <PageHeader title="Assets" subtitle={<p className="max-w-[78ch]">{about ?? now.about}</p>} />
      <Tabs value={tab} onValueChange={(id) => onNavigate(parts.find((p) => p.id === id)!.path)}>
        <TabsList aria-label="Parts of Assets">{parts.map((p) => <TabsTrigger key={p.id} value={p.id}>{p.label}</TabsTrigger>)}</TabsList>
      </Tabs>
      {children}
    </div>
  );
}

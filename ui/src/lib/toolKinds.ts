import { AppWindow, BookOpen, Database, Folder, LayoutGrid, Plug, Search, Server, Wrench, type LucideIcon } from "lucide-react";

const ICONS: Record<string, LucideIcon> = {
  search: Search, trino: Database, s3: Folder, knowledge: BookOpen, memory: BookOpen, portal: LayoutGrid,
  api: Plug, graphql: Plug, postgres: AppWindow, platform: Wrench, mcp: Server,
};

/** The picture of a group of tools (internal/toolkind). */
export const toolIcon = (kind: string | undefined): LucideIcon => ICONS[kind ?? ""] ?? Wrench;

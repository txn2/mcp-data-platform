import { BookOpen, Boxes, Cable, FileCode2, FileUp, Globe, KeySquare, LayoutGrid, Library, MessageSquare, Webhook, type LucideIcon } from "lucide-react";
import type { ProjectKind } from "@/api/portal/hooks/projects";

/**
 * KIND_ICON is the icon the portal's left navigation shows for each kind's
 * section (components/layout/sidebar/navItems.ts), so a section on a
 * project's Overview reads as the same thing as its page (#3000).
 */
export const KIND_ICON: Record<ProjectKind, LucideIcon> = {
  site: Globe,
  application: Boxes,
  automation: FileCode2,
  asset: LayoutGrid,
  collection: LayoutGrid,
  knowledge_page: BookOpen,
  resource: FileUp,
  resource_folder: FileUp,
  webhook_source: Webhook,
  dataset: Library,
  connection: Cable,
  prompt: MessageSquare,
  secret: KeySquare,
};

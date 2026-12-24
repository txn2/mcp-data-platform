import { FileText, FolderOpen, LayoutGrid, MessageSquare } from "lucide-react";

import type { AccessTargetType } from "@/api/portal/hooks";
import { NotHere, type NotHereProps } from "./NotHere";
import { useWhatWasMeant } from "./useWhatWasMeant";

const BASE = import.meta.env.BASE_URL.replace(/\/+$/, "");

const THINGS: Record<AccessTargetType, NonNullable<NotHereProps["thing"]>> = {
  asset: { noun: "asset", section: { path: "/assets", name: "Assets", icon: LayoutGrid }, trash: "/trash" },
  collection: { noun: "collection", section: { path: "/collections", name: "Collections", icon: FolderOpen }, trash: "/trash" },
  prompt: { noun: "prompt", section: { path: "/prompts", name: "Prompts", icon: MessageSquare } },
  resource: { noun: "resource", section: { path: "/resources", name: "Resources", icon: FileText } },
};

/** What the address of one thing shows when that thing does not exist (#3294). */
export function ItemGone({ type, id, onNavigate }: { type: AccessTargetType; id: string; onNavigate: (path: string) => void }) {
  const meant = useWhatWasMeant(`/${type}s/${id}`);
  return <NotHere address={window.location.pathname + window.location.search} thing={THINGS[type]} onOpen={onNavigate} href={(path) => `${BASE}${path}`} {...meant} />;
}

import { BookOpen, Database, FileText, FolderKanban, FolderOpen, Globe, LayoutGrid, MessageSquareText, Workflow, type LucideIcon } from "lucide-react";

import type { UseItem, UseList } from "@/api/portal/hooks/whoCanOpen";
import { NotLoaded, LoadingRows } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { plural } from "@/lib/values";
import { FactCard } from "./FactCard";
import { Few } from "./Few";

/** What each kind of user is called, in the order they are listed. */
const KINDS: Record<string, { many: string; icon: LucideIcon; path: string }> = {
  collection: { many: "Collections", icon: FolderOpen, path: "/collections" },
  site: { many: "Sites", icon: Globe, path: "/sites" },
  automation: { many: "Automations", icon: Workflow, path: "/automations" },
  prompt: { many: "Prompts", icon: MessageSquareText, path: "/prompts" },
  asset: { many: "Assets", icon: LayoutGrid, path: "/assets" },
  knowledge_page: { many: "Knowledge pages", icon: BookOpen, path: "/knowledge" },
  project: { many: "Projects", icon: FolderKanban, path: "/projects" },
  resource: { many: "Files", icon: FileText, path: "/resources" },
  connection: { many: "Connections", icon: Database, path: "/connections" },
};

const PORTAL = "/portal";

/** The server names the whole address of a page, and the pages go by the part after the portal's own. */
export const placeOf = ({ kind, id, href }: UseItem): string => {
  if (href?.startsWith(`${PORTAL}/`)) return href.slice(PORTAL.length);
  return href ?? `${KINDS[kind]?.path ?? ""}/${encodeURIComponent(id)}`;
};

interface Props {
  /** "asset", "file" */
  noun: string;
  read: { data?: { used_by: UseList }; isError: boolean; refetch: () => unknown };
  /** What a new version does to those who use it. */
  about?: string;
  onNavigate: (path: string) => void;
}

/** Everything that would lose something with this one, a kind at a time. */
export function UsedByCard({ noun, read, about, onNavigate }: Props) {
  if (read.isError) {
    return <FactCard title="Used by"><NotLoaded small what="This list" still={`Check it before you delete the ${noun}.`} onRetry={() => void read.refetch()} /></FactCard>;
  }
  if (!read.data) return <FactCard title="Used by"><LoadingRows rows={3} /></FactCard>;
  const { data, total, hidden } = read.data.used_by;
  const kinds = [...Object.keys(KINDS), ...new Set(data.map((d) => d.kind).filter((k) => !(k in KINDS)))].filter((k) => data.some((d) => d.kind === k));
  return (
    <FactCard title="Used by" count={total}>
      {data.length === 0 && <p className="text-muted-foreground">{hidden > 0 ? "Nothing that you can open uses it." : `This ${noun} is not used anywhere.`}</p>}
      {data.length > 0 && about && <p className="text-muted-foreground">{about}</p>}
      {kinds.map((kind) => (
        <div key={kind} className="grid gap-0.5">
          <h3 className="text-xs font-semibold text-muted-foreground">{KINDS[kind]?.many ?? "Others"}</h3>
          <Few of={data.filter((d) => d.kind === kind)} keyOf={(d) => d.id} label={KINDS[kind]?.many ?? "Others"}>
            {(item) => <span className="flex min-h-control items-center"><ItemLink icon={KINDS[kind]?.icon} name={item.name} href={inBase(placeOf(item))} onOpen={() => onNavigate(placeOf(item))} /></span>}
          </Few>
        </div>
      ))}
      {hidden > 0 && <p className="text-muted-foreground">{plural(hidden, "more item", "more items")} that you cannot open {hidden === 1 ? "uses" : "use"} it. {hidden === 1 ? "Its owner is" : "Their owners are"} told when it is deleted.</p>}
    </FactCard>
  );
}

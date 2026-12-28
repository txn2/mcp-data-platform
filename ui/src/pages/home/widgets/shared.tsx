import { FileText, Folder, LayoutGrid, MessageSquareText, type LucideIcon } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import { useSharedItems, type SharedItem, type SharedKind } from "@/api/portal/hooks/sharedItems";
import { Badge } from "@/components/ui/badge";
import { Row, Rows } from "../Part";
import type { Widget } from "./contract";

const KINDS: Record<SharedKind, { one: string; icon: LucideIcon; at: string }> = {
  asset: { one: "Asset", icon: LayoutGrid, at: "/assets/" },
  collection: { one: "Collection", icon: Folder, at: "/collections/" },
  file: { one: "File", icon: FileText, at: "/resources/" },
  prompt: { one: "Prompt", icon: MessageSquareText, at: "/prompts/" },
};
const ALL = Object.keys(KINDS).length;

/** What other people shared with the reader, of every kind, the newest first (#3661). */
export const shared: Widget<SharedItem[]> = {
  useRead: ({ kinds, unopened, n }, on) => {
    const chosen = kinds as SharedKind[];
    return useSharedItems({ kinds: chosen.length === ALL ? [] : chosen, unopened: unopened === true, limit: Number(n) }, on);
  },
  count: (items) => items.length,
  link: { label: "All shared assets", to: "/assets?f.scope=shared" },
  none: "Nothing has been shared with you yet.",
  Show: ({ data, onNavigate }) => {
    const names = useNames(data.map((it) => it.shared_by));
    return (
      <Rows>
        {data.map((it) => {
          const { one, icon, at } = KINDS[it.kind];
          const who = names[it.shared_by.toLowerCase()] ?? it.shared_by;
          return (
            <Row
              key={`${it.kind}-${it.id}`}
              icon={icon}
              name={it.name}
              line={`${one} · ${who} · you can ${it.permission === "editor" ? "edit" : "view"}`}
              end={it.new ? <Badge>New</Badge> : undefined}
              at={it.shared_at}
              to={at + encodeURIComponent(it.id)}
              onNavigate={onNavigate}
            />
          );
        })}
      </Rows>
    );
  },
};

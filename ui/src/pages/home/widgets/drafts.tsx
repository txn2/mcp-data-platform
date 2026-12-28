import { LayoutGrid } from "lucide-react";

import type { ServerList } from "@/api/list";
import { ASSET_LISTS, type AssetRow } from "@/api/portal/hooks/assetList";
import { useHomeList } from "@/api/portal/hooks/homeList";
import { Row, Rows } from "../Part";
import { sayChanged } from "../words";
import type { Widget } from "./contract";

const ORDERS: Record<string, string> = { updated: "-updated", oldest: "updated", name: "name" };

/** The reader's assets that are still a draft (#3660). */
export const drafts: Widget<ServerList<AssetRow>> = {
  useRead: ({ sort, n }, on) =>
    useHomeList<AssetRow>({ section: ASSET_LISTS, path: "/assets/list", query: [["only", "rows"], ["f.scope", "mine"], ["f.status", "draft"], ["sort", ORDERS[String(sort)]!], ["per_page", Number(n)]], on }),
  count: ({ items }) => items.length,
  link: { label: "All drafts", to: "/assets?f.scope=mine&f.status=draft" },
  none: "No drafts. Assets you mark as a draft appear here.",
  Show: ({ data: { items }, onNavigate }) => (
    <Rows>
      {items.map((a) => <Row key={a.id} icon={LayoutGrid} name={a.name} line={sayChanged(a.updated_at).replace("changed", "Changed")} to={`/assets/${encodeURIComponent(a.id)}`} onNavigate={onNavigate} />)}
    </Rows>
  ),
};

import { LayoutGrid } from "lucide-react";

import type { ServerList } from "@/api/list";
import { ASSET_LISTS, type AssetRow } from "@/api/portal/hooks/assetList";
import { useHomeList } from "@/api/portal/hooks/homeList";
import { useNames } from "@/api/portal/hooks/names";
import { plural } from "@/lib/values";
import { AssetThumb } from "@/pages/assets/parts/AssetThumb";
import { statusWord } from "@/pages/assets/parts/words";
import { At, Row, Rows } from "../Part";
import { Pictures } from "./Pictures";
import type { Settings, Widget } from "./contract";

const ORDERS: Record<string, string> = { updated: "-updated", created: "-created", opens: "-opens", name: "name" };

/** Opens are counted for the reader's own assets alone, so the order by them is for those. */
const byOpens = ({ show, sort }: Settings) => show === "mine" && sort === "opens";

function queryOf(settings: Settings): [string, string | number][] {
  const { show, status, project, sort, n } = settings;
  const order = sort === "opens" && !byOpens(settings) ? "updated" : String(sort);
  const chosen: [string, string][] = [["f.scope", show === "all" ? "" : String(show)], ["f.status", String(status)], ["f.project", String(project)]];
  return [["only", "rows"], ...chosen.filter(([, value]) => value), ["sort", ORDERS[order]!], ["per_page", Number(n)]];
}

/** Whose it is, its status where that is not the usual one, and how often it was opened in the order by that. */
function lineOf(a: AssetRow, owner: string, settings: Settings): string {
  const status = a.status?.value === "published" ? "" : statusWord(a.status?.value);
  return [a.mine ? "Yours" : owner, status, byOpens(settings) && `opened ${plural(a.opens ?? 0, "time")}`].filter(Boolean).join(" · ");
}

/** Reports, charts and pages, as a list or as pictures (#3664). */
export const assets: Widget<ServerList<AssetRow>> = {
  useRead: (settings, on) => useHomeList<AssetRow>({ section: ASSET_LISTS, path: "/assets/list", query: queryOf(settings), on }),
  count: ({ items }) => items.length,
  link: { label: "All assets", to: "/assets" },
  none: ({ show, status, project }) => (show !== "mine" || status || project ? "No asset matches these settings." : "You have no assets yet. What your assistant makes for you appears here."),
  offers: (setting, choice, { show }) => setting !== "sort" || choice !== "opens" || show === "mine",
  Show: ({ data: { items }, settings, onNavigate }) => {
    const names = useNames(items.filter((a) => !a.mine).map((a) => a.owner_email));
    const rows = items.map((asset) => ({
      asset, key: asset.id, name: asset.name, to: `/assets/${encodeURIComponent(asset.id)}`,
      line: lineOf(asset, names[asset.owner_email.toLowerCase()] ?? asset.owner_email, settings),
    }));
    if (settings.look === "pics") {
      return <Pictures onNavigate={onNavigate} items={rows.map(({ asset, line, ...row }) => ({ ...row, line: <>{line} · <At at={asset.updated_at} /></>, picture: <AssetThumb asset={asset} className="aspect-auto size-full" /> }))} />;
    }
    return <Rows>{rows.map(({ asset, key, ...row }) => <Row key={key} icon={LayoutGrid} {...row} at={asset.updated_at} onNavigate={onNavigate} />)}</Rows>;
  },
};

import { Globe } from "lucide-react";

import type { ServerList } from "@/api/list";
import { useHomeList } from "@/api/portal/hooks/homeList";
import { SITES } from "@/api/sites/base";
import type { SiteRow } from "@/api/sites/siteList";
import { plural } from "@/lib/values";
import { firstNote, Noted, saidOf, sayAddress, UP_TO_DATE } from "@/pages/sites/list/siteStatus";
import { SiteTile } from "@/pages/sites/list/SiteTile";
import { toSite } from "@/pages/sites/words";
import { useAuthStore } from "@/stores/auth";
import { Row, Rows } from "../Part";
import { Pictures } from "./Pictures";
import type { Settings, Widget } from "./contract";

// Where requests are not counted, this order is the one by name.
const ORDERS: Record<string, string> = { requests: "-requests", name: "name" };

function queryOf({ show, sort, n }: Settings, me: string): [string, string | number][] {
  const only: [string, string][] = show === "mine" ? [["f.owner", me]] : show === "attention" ? [["f.attention", "yes"]] : [];
  return [...only, ["sort", ORDERS[String(sort)]!], ["per_page", Number(n)]];
}

/** Whether the platform counts requests: a site says nothing about them where it does not. */
const counted = (data: ServerList<SiteRow> | undefined) => !data?.items.length || data.items.some((s) => s.requests_24h !== undefined);

function State({ site }: { site: SiteRow }) {
  const first = firstNote(saidOf(site));
  return first ? <Noted said={first} className={first.bad ? undefined : "text-muted-foreground"} /> : <>{UP_TO_DATE}</>;
}

const requestsOf = (s: SiteRow, { requests }: Settings) => (requests && s.requests_24h !== undefined ? plural(s.requests_24h, "request") : undefined);

/** A person's websites with their address, state and requests (#3668). */
export const sites: Widget<ServerList<SiteRow>> = {
  useRead: (settings, on) => {
    const me = useAuthStore((s) => s.user?.email?.toLowerCase() ?? "");
    return useHomeList<SiteRow>({ section: [...SITES, "list"], path: "/sites/list", query: queryOf(settings, me), on });
  },
  count: ({ items }) => items.length,
  link: { label: "All sites", to: "/sites" },
  none: ({ show }) => (show === "attention" ? "No site needs attention." : "You have no sites yet."),
  offers: (setting, choice, _, data) => counted(data) || !(setting === "requests" || (setting === "sort" && choice === "requests")),
  Show: ({ data: { items }, settings, onNavigate }) => {
    if (settings.look === "pics") {
      return (
        <Pictures
          onNavigate={onNavigate}
          items={items.map((s) => {
            const requests = requestsOf(s, settings);
            return { key: s.id, name: s.name, to: toSite(s.name), line: <><State site={s} />{requests && ` · ${requests}`}</>, picture: <SiteTile site={s} className="size-full" /> };
          })}
        />
      );
    }
    return (
      <Rows>
        {items.map((s) => (
          <Row key={s.id} icon={Globe} name={s.name} line={<>{sayAddress(s)} · <State site={s} /></>} end={requestsOf(s, settings)} to={toSite(s.name)} onNavigate={onNavigate} />
        ))}
      </Rows>
    );
  },
};

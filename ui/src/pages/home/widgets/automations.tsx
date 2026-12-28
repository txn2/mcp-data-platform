import { useState } from "react";
import { CircleAlert, CircleCheck, EyeOff, LoaderCircle, Play, Zap, type LucideIcon } from "lucide-react";

import type { ServerList } from "@/api/list";
import { LIST } from "@/api/automations/keys";
import { LIVE, moving } from "@/api/automations/list";
import type { ListedAutomation } from "@/api/automations/types";
import { useHomeList } from "@/api/portal/hooks/homeList";
import { useNames } from "@/api/portal/hooks/names";
import { IconButton } from "@/components/ui/button";
import { lookedAt, sayLast, sayStarts } from "@/pages/automations/list/listWords";
import { RunNow } from "@/pages/automations/list/RunNow";
import { toAutomation } from "@/pages/automations/routes";
import { titleOf } from "@/pages/automations/words";
import { useAuthStore } from "@/stores/auth";
import { Row, Rows } from "../Part";
import type { Go, Settings, Widget } from "./contract";

const SHOWN: Record<string, string> = { mine: "yours", attention: "attention" };
const ORDERS: Record<string, string> = { next: "next_run", last: "-last_run", name: "name" };

function queryOf({ show, sort, failed, n }: Settings): [string, string | number][] {
  const only = SHOWN[String(show)];
  return [...(only ? [["f.show", only] as [string, string]] : []), ["sort", ORDERS[String(sort)]!], ...(failed ? [["first", "attention"] as [string, string]] : []), ["per_page", Number(n)]];
}

const isBad = (a: ListedAutomation) => sayLast(a).tone === "bad" && !lookedAt(a);

/** How it stands, as a picture. */
function signOf(a: ListedAutomation): { icon: LucideIcon; tone?: "ok" | "bad" } {
  if (a.state === "off" || a.state === "paused") return { icon: EyeOff };
  if (isBad(a)) return { icon: CircleAlert, tone: "bad" };
  if (a.state === "running") return { icon: LoaderCircle };
  return sayLast(a).tone === "ok" ? { icon: CircleCheck, tone: "ok" } : { icon: Zap };
}

/** How the last run went, with the reason where it failed, and whose it is when it is not the reader's. */
function Line({ a, owner }: { a: ListedAutomation; owner?: string }) {
  const { text, more } = sayLast(a);
  return (
    <>
      <span className={isBad(a) ? "text-destructive" : undefined}>{more ? `${text}: ${more}` : text}</span>
      {owner && ` · ${owner}`}
    </>
  );
}

/** When it runs next, or what starts it. */
const sayWhat = (a: ListedAutomation) => sayStarts(a).more || sayStarts(a).text;

function List({ data: { items }, settings, onNavigate }: { data: ServerList<ListedAutomation>; settings: Settings; onNavigate: Go }) {
  const me = useAuthStore((s) => s.user?.email?.toLowerCase());
  const names = useNames(items.map((a) => a.owner));
  const [asked, setAsked] = useState<ListedAutomation>();
  const ownerOf = (a: ListedAutomation) => (a.owner && a.owner.toLowerCase() !== me ? (names[a.owner.toLowerCase()] ?? a.owner) : undefined);
  // An automation is run by its owner and by administrators; a library never runs.
  const mayRun = (a: ListedAutomation) => Boolean(settings.run) && a.can_change && !a.library;
  return (
    <>
      <Rows>
        {items.map((a) => (
          <Row
            key={a.id}
            {...signOf(a)}
            name={titleOf(a)}
            line={<Line a={a} owner={ownerOf(a)} />}
            end={sayWhat(a)}
            action={mayRun(a) && <IconButton size="icon-sm" label={`Run ${titleOf(a)} now`} onClick={() => setAsked(a)}><Play /></IconButton>}
            to={toAutomation(a.id)}
            onNavigate={onNavigate}
          />
        ))}
      </Rows>
      {asked && <RunNow automation={asked} onClose={() => setAsked(undefined)} onOpen={() => onNavigate(`${toAutomation(asked.id)}?run=new`)} />}
    </>
  );
}

/** How the last run of each automation went, and when the next one is (#3666). */
export const automations: Widget<ServerList<ListedAutomation>> = {
  useRead: (settings, on) =>
    useHomeList<ListedAutomation>({ section: LIST, path: "/scripts/list", query: queryOf(settings), on, again: ({ items }) => (items.some(moving) ? LIVE : false) }),
  count: ({ items }) => items.length,
  link: { label: "All automations", to: "/automations" },
  none: ({ show }) => (show === "attention" ? "No automation needs attention." : "You have no automations yet. Create one for a report that you make regularly."),
  Show: List,
};

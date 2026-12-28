import { BookOpen } from "lucide-react";

import type { ServerList } from "@/api/list";
import { useHomeList } from "@/api/portal/hooks/homeList";
import { useNames } from "@/api/portal/hooks/names";
import type { KnowledgePageRow } from "@/api/portal/hooks/pages";
import { pagePath, PAGES_PATH } from "@/pages/knowledge/pages/address";
import { authorOf, PORTAL, sayFrom } from "@/pages/knowledge/pages/words";
import { useAuthStore } from "@/stores/auth";
import { Row, Rows } from "../Part";
import type { Settings, Widget } from "./contract";

const ORDERS: Record<string, string> = { updated: "-updated", created: "-created", name: "title" };
/** Where the pages come from that people here write, which leaves out those of the portal and of vendors. */
const WRITTEN: [string, string][] = [["f.from", "here"], ["f.from", "project"]];

function queryOf({ show, project, builtin, sort, n }: Settings, me: string): [string, string | number][] {
  const mine: [string, string][] = show === "mine" ? [["f.changed_by", me]] : [];
  const inProject: [string, string][] = project ? [["f.project", String(project)]] : [];
  return [["only", "rows"], ...(builtin ? [] : WRITTEN), ...mine, ...inProject, ["sort", ORDERS[String(sort)]!], ["per_page", Number(n)]];
}

function sayAuthor(page: KnowledgePageRow, me: string, name?: string): string {
  if (page.updated_by && page.updated_by.toLowerCase() === me.toLowerCase()) return "changed by you";
  const by = authorOf(page, name);
  return `changed by ${by === PORTAL ? "the portal" : by}`;
}

function lineOf(page: KnowledgePageRow, me: string, name?: string): string {
  if (page.from === "builtin") return "Built in";
  if (page.from.startsWith("vendor:")) return sayFrom(page.from, page.vendor);
  return [page.tags[0], sayAuthor(page, me, name)].filter(Boolean).join(" · ");
}

/** The pages that are new or were changed (#3669). */
export const knowledge: Widget<ServerList<KnowledgePageRow>> = {
  useRead: (settings, on) => {
    const me = useAuthStore((s) => s.user?.email ?? "");
    return useHomeList<KnowledgePageRow>({ section: ["knowledge-pages", "list"], path: "/knowledge-pages/list", query: queryOf(settings, me), on });
  },
  count: ({ items }) => items.length,
  link: { label: "All pages", to: PAGES_PATH },
  none: ({ show, project }) => (show !== "all" || project ? "No page matches these settings." : "No knowledge pages yet."),
  Show: ({ data: { items }, onNavigate }) => {
    const me = useAuthStore((s) => s.user?.email ?? "");
    const names = useNames(items.map((p) => p.updated_by));
    return (
      <Rows>
        {items.map((p) => <Row key={p.id} icon={BookOpen} name={p.title} line={lineOf(p, me, names[p.updated_by.toLowerCase()])} at={p.updated_at} to={pagePath(p.id)} onNavigate={onNavigate} />)}
      </Rows>
    );
  },
};

import { MessageSquareText } from "lucide-react";

import type { ServerList } from "@/api/list";
import { useHomeList } from "@/api/portal/hooks/homeList";
import { useNames } from "@/api/portal/hooks/names";
import { PROMPTS } from "@/api/prompts/prompts";
import type { PromptRow } from "@/api/prompts/types";
import { plural } from "@/lib/values";
import { sayFor, titleOf, toPrompt } from "@/pages/prompts/parts/words";
import { Row, Rows } from "../Part";
import type { Settings, Widget } from "./contract";

interface Known {
  /** False where runs are not recorded: the order by them is then that of the last change. */
  use_known: boolean;
}

const ORDERS: Record<string, string> = { runs: "-runs", updated: "-changed", name: "name" };

const queryOf = ({ show, sort, n }: Settings): [string, string | number][] =>
  [["usable", "true"], ...(show === "both" ? [] : [["show", String(show)] as [string, string]]), ["sort", ORDERS[String(sort)]!], ["per_page", Number(n)]];

const itself = (name: string) => name;

/** Saved instructions, the most used first (#3665). */
export const prompts: Widget<ServerList<PromptRow> & Known> = {
  useRead: (settings, on) => useHomeList<PromptRow, Known>({ section: [...PROMPTS, "mine"], path: "/prompts/list", query: queryOf(settings), on }),
  count: ({ items }) => items.length,
  link: { label: "All prompts", to: ({ show }) => (show === "library" ? "/prompts?tab=library" : "/prompts") },
  none: "No prompts yet. Create one to use it with your assistant.",
  offers: (setting, choice, _, data) => setting !== "sort" || choice !== "runs" || data?.use_known !== false,
  Show: ({ data: { items, use_known }, settings: { text, sort }, onNavigate }) => {
    const names = useNames(items.map((p) => p.shared_by));
    const has = (p: PromptRow) => (p.shared_by && !p.library ? `Shared by ${names[p.shared_by.toLowerCase()] ?? p.shared_by}` : sayFor(p, itself));
    const dated = sort === "updated" || !use_known;
    return (
      <Rows>
        {items.map((p) => (
          <Row
            key={p.id}
            icon={MessageSquareText}
            name={titleOf(p)}
            line={text && p.description ? p.description : has(p)}
            note={text && p.description ? <span className="text-sm text-muted-foreground wrap-anywhere">{has(p)}</span> : undefined}
            {...(dated ? { at: p.updated_at } : { end: plural(p.runs ?? 0, "run") })}
            to={toPrompt(p.id)}
            onNavigate={onNavigate}
          />
        ))}
      </Rows>
    );
  },
};

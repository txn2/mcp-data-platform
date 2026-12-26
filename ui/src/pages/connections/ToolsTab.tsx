import { useState } from "react";
import { RefreshCw } from "lucide-react";

import { useTools, useToolSchemas } from "@/api/admin/hooks";
import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { useReadTools } from "@/api/admin/hooks/connectionPage";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { InnerLink } from "./InnerLink";
import { Beside, Few, Loaded, withCount } from "./parts";
import { pageOf } from "./words";

const FEW = 12;

/** "The server offers 9 tools. New: send. Gone: post." */
function sayRead(prefix: string, tools: string[], added: string[] = [], removed: string[] = []): string {
  const bare = (names: string[]) => names.map((n) => n.replace(prefix, "")).join(", ");
  const changes = [added.length ? `New: ${bare(added)}.` : "", removed.length ? `Removed: ${bare(removed)}.` : ""].filter(Boolean).join(" ");
  return `The server provides ${plural(tools.length, "tool")}. ${changes || "No changes."}`;
}

interface Tool { name: string; text: string }

function ToolList({ tools, prefix, go }: { tools: Tool[]; prefix: string; go: (path: string) => void }) {
  const [text, setText] = useState("");
  const found = tools.filter((t) => `${t.name} ${t.text}`.toLowerCase().includes(text.trim().toLowerCase()));
  if (tools.length === 0) return <p>The server provides no tools.</p>;
  return (
    <div className="grid gap-2">
      {tools.length > FEW && <SearchInput value={text} onChange={(e) => setText(e.target.value)} placeholder="Search tools" aria-label="Search tools" />}
      {found.length === 0 && <p>No results.</p>}
      <Few items={found} few={FEW} label="Tools" idOf={(t) => t.name}>
        {(t) => (
          <li className="border-b py-1.5 last:border-b-0">
            <InnerLink to={`/admin/tools/${encodeURIComponent(t.name)}`} go={go} className="font-medium">{t.name.replace(prefix, "")}</InnerLink>
            {t.text && <span className="line-clamp-2 wrap-anywhere text-muted-foreground">{t.text}</span>}
          </li>
        )}
      </Few>
    </div>
  );
}

function useToolsOf(connection: ListedConnection) {
  const list = useTools();
  const schemas = useToolSchemas().data?.schemas;
  const own = list.data?.tools.filter((t) => t.kind === "mcp" && t.connection === connection.name);
  return { isError: list.isError, refetch: list.refetch, data: own?.map((t): Tool => ({ name: t.name, text: schemas?.[t.name]?.description ?? "" })) };
}

/** What another MCP server offers, and reading it again. */
export function ToolsTab({ connection, go }: { connection: ListedConnection; go: (path: string) => void }) {
  const tools = useToolsOf(connection);
  const read = useReadTools(connection.name);
  const prefix = `${connection.name}__`;
  const waits = connection.state === "sign_in" || connection.state === "waiting";
  const again = () => read.mutate(undefined, {
    onSuccess: ({ tools: now = [], added, removed }) => toast({ text: sayRead(prefix, now, added, removed) }),
    onError: () => toast({ text: "The server did not respond. The list of tools was not changed." }),
  });
  const side = (
    <>
      <SectionCard title="Tool names"><p>For assistants, the connection name is added in front of each tool name, such as <code className="font-mono text-code wrap-anywhere">{tools.data?.[0]?.name ?? `${prefix}list_events`}</code>.</p></SectionCard>
      <SectionCard title="Enrichment"><p>Rules can add information to the results of these tools. <InnerLink inText to={pageOf(connection, "enrichment")} go={go}>View rules</InnerLink></p></SectionCard>
    </>
  );
  return (
    <Beside side={side}>
      <SectionCard
        title={withCount("Tools", tools.data?.length)}
        action={<Button type="button" variant="outline" busy={read.isPending && "Loading…"} reason={waits ? "Tools can be loaded when the connection works." : undefined} onClick={again}><RefreshCw aria-hidden />Refresh</Button>}
      >
        <Loaded from={tools} what="The tools">{(all) => <ToolList tools={all} prefix={prefix} go={go} />}</Loaded>
      </SectionCard>
    </Beside>
  );
}

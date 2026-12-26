import { useState } from "react";
import { Plus } from "lucide-react";

import { usePromptGroups } from "@/api/prompts/collections";
import { usePromptList } from "@/api/prompts/prompts";
import type { PromptGroup } from "@/api/prompts/types";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { EMPTY_LIST } from "@/lib/list";
import { sayCount } from "@/lib/values";
import type { Navigate } from "../parts/words";
import { useOwnAddress, type Tab } from "./address";
import { CollectionsTab } from "./CollectionsTab";
import { GroupSheet } from "./GroupSheet";
import { PromptList } from "./PromptList";

interface Counts {
  mine?: number;
  library?: number;
}

/** The three parts of Prompts, each with how many it has. None is chosen while the list holds more than one of them. */
function Parts({ tab, counts, onTab }: { tab: Tab | ""; counts: Counts; onTab: (tab: string) => void }) {
  const groups = usePromptGroups().data?.total;
  const parts: [Tab, string, number | undefined][] = [["mine", "My prompts", counts.mine], ["library", "Library", counts.library], ["collections", "Collections", groups]];
  return (
    <Tabs value={tab} onValueChange={onTab} className="min-w-0">
      <TabsList aria-label="Parts of Prompts">
        {parts.map(([id, label, n]) => <TabsTrigger key={id} value={id}>{label}{n !== undefined && <span className="font-normal text-muted-foreground">{sayCount(n)}</span>}</TabsTrigger>)}
      </TabsList>
    </Tabs>
  );
}

const NOTHING = { state: EMPTY_LIST, attributes: [], perPage: 1 };

/** The tab Collections, with the counts of the other two. */
function Collections({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const own = useOwnAddress(currentPath, onNavigate);
  const { shows } = usePromptList({ ...NOTHING, show: "mine" });
  const [form, setForm] = useState<{ group?: PromptGroup } | null>(null);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader title="Prompts" actions={<Button type="button" onClick={() => setForm({})}><Plus aria-hidden />New collection</Button>} />
      <p className="max-w-[70ch] text-soft-foreground">A collection holds prompts that belong together. Each prompt can be in one collection.</p>
      <Parts tab="collections" counts={shows} onTab={own.onTab} />
      <CollectionsTab onNew={() => setForm({})} onEdit={(group) => setForm({ group })} onNavigate={onNavigate} />
      {form && <GroupSheet group={form.group} onClose={() => setForm(null)} />}
    </div>
  );
}

/** Prompts: my own and those shared with me, the library, and the collections (#3426, #3427). */
export function PromptsPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const own = useOwnAddress(currentPath, onNavigate);
  if (own.tab === "collections") return <Collections currentPath={currentPath} onNavigate={onNavigate} />;
  return (
    <PromptList
      own={own}
      currentPath={currentPath}
      onNavigate={onNavigate}
      tabs={(shows, both) => <Parts tab={both ? "" : own.tab} counts={shows} onTab={own.onTab} />}
      action={<Button type="button" onClick={() => onNavigate("/prompts/new")}><Plus aria-hidden />New prompt</Button>}
    />
  );
}

import { File, FileText, Files, LayoutGrid, Trash2, type LucideIcon } from "lucide-react";

import { useFilesOf, type AutomationFile } from "@/api/automations/files";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { cn } from "@/lib/utils";
import { useListAddress } from "@/lib/useListAddress";
import { sayCount, sayWhen } from "@/lib/values";
import type { One } from "../page/useOne";
import { usePeople } from "../parts/useYou";
import { linkTo } from "../routes";
import { fileAddress } from "../words";
import { keepsMemory, MemoryCard } from "./MemoryCard";

const KIND: Record<AutomationFile["kind"], { name: string; icon: LucideIcon }> = {
  asset: { name: "Asset", icon: File },
  resource: { name: "Resource", icon: Files },
  collection: { name: "Collection", icon: LayoutGrid },
};
const KINDS: Record<string, string> = { asset: "Assets", resource: "Resources", collection: "Collections", others: "Of other people", deleted: "Deleted" };

// On a phone the memory stands below the files, and has to be within reach.
const FEW = 10;
const MANY = 50;

const times = (f: AutomationFile) => (f.times === 1 ? "Once" : `${sayCount(f.times)} times`);

const COLUMNS: ListColumn<AutomationFile>[] = [
  { id: "kind", label: "Kind", text: (f) => KIND[f.kind].name, width: 100 },
  { id: "times", label: "Written", text: times, width: 110, order: "amount", number: true },
  { id: "written", label: "Last written", text: (f) => sayWhen(new Date(f.written_at)), cell: (f) => <When at={f.written_at} />, width: 130, order: "time" },
];

/** What a reader can do about files that are somebody else's. */
function Others({ one: { row, admin, nameOf }, count }: { one: One; count: number }) {
  if (count === 0) return null;
  const [it, them] = count === 1 ? ["it", "it"] : ["them", "them"];
  const owner = nameOf(row.owner);
  const what = admin ? (owner === "You" || !row.owner ? "" : `${owner} can open ${it} only after ${them === "it" ? "it is" : "they are"} shared.`) : `To open ${it}, ask its owner to share ${them} with you.`;
  return <Note tone="warn" title={`${count === 1 ? "One file belongs" : `${sayCount(count)} files belong`} to other people`}>Each run still writes new versions into {it}. {what}</Note>;
}

const signOf = (f: AutomationFile): LucideIcon => (f.deleted ? Trash2 : f.content_type?.startsWith("text/") ? FileText : KIND[f.kind].icon);
const sayName = (f: AutomationFile) => (f.deleted ? [`Deleted ${KIND[f.kind].name.toLowerCase()}`, f.name].filter(Boolean).join(", ") : f.name);

function rowOf(f: AutomationFile, { admin, go }: One, owner: string): ListRow {
  const Sign = signOf(f);
  const to = fileAddress(f);
  const made = f.created ? "Created by this automation" : "Changed by this automation, not created by it";
  const whose = f.others && `belongs to ${owner}`;
  return {
    id: `${f.kind}-${f.id}`,
    name: sayName(f),
    mark: <Sign aria-hidden className="size-4 shrink-0 text-muted-foreground" />,
    ...(!f.deleted && (admin || !f.others) && { href: linkTo(to), onOpen: () => go(to) }),
    under: [made, whose].filter(Boolean).join(", "),
    line: [KIND[f.kind].name, times(f).toLowerCase(), `last ${sayWhen(new Date(f.written_at))}`, whose].filter(Boolean),
  };
}

function FilesList({ one }: { one: One }) {
  const { id, currentPath, go } = one;
  const [state, onState] = useListAddress(currentPath, go);
  const list = useFilesOf(id, state, useIsMobile() ? FEW : MANY);
  const nameOf = usePeople(list.rows.map((f) => f.owner));
  const kinds = list.choices("kind").map((c) => ({ ...c, label: KINDS[c.value] ?? c.label }));
  const others = kinds.find((k) => k.value === "others")?.count ?? 0;
  return (
    <ListPage
      {...list}
      within
      title="Files"
      nouns={["file", "files"]}
      icon={FileText}
      state={state}
      onState={onState}
      startSort={{ key: "written", dir: "desc" }}
      nameLabel="File"
      columns={COLUMNS}
      rowOf={(f) => rowOf(f, one, nameOf(f.owner))}
      searchLabel="Search files"
      filters={[{ id: "kind", label: "Kind", kind: "one", options: kinds }]}
      notes={<Others one={one} count={others} />}
      emptyTitle="It has not written a file yet"
      empty="Assets, collections and resources that its runs create or change appear here."
    />
  );
}

/** What the runs wrote, and what the automation remembers between them (#3420). */
export function FilesPart({ one }: { one: One }) {
  const memory = keepsMemory(one);
  return (
    <div className={cn("grid grid-cols-[minmax(0,1fr)] items-start gap-4", memory && "xl:grid-cols-[minmax(0,1fr)_24rem]")}>
      <div className="min-w-0"><FilesList one={one} /></div>
      {memory && <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3"><MemoryCard one={one} /></div>}
    </div>
  );
}

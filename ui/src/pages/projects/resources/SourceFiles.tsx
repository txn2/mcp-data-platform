import { Webhook, X } from "lucide-react";

import { useLinkedHere, type ItemKind, type ListedItem } from "@/api/portal/hooks/projectItems";
import { ActionMenu } from "@/components/ui/action-menu";
import { When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { plural } from "@/lib/values";
import { LinkTo, PartCard } from "../parts";
import type { Navigate } from "../words";
import { folderAddress } from "./keptAt";

const KINDS: ItemKind[] = ["webhook_source"];

interface Kept {
  files: number;
  size_bytes: number;
  updated_at?: string;
}

/** The files that the project's webhook sources save, for whoever can open the library they are in. */
export function SourceFiles({ project, onTakeOut, onNavigate }: { project: string; onTakeOut: (item: ListedItem) => void; onNavigate: Navigate }) {
  const list = useLinkedHere(project, KINDS);
  const sources = list.data?.pages.flatMap((p) => p.items).filter((i) => i.facts.kept) ?? [];
  if (sources.length === 0) return null;
  return (
    <PartCard title="Files saved by webhooks">
      <p className="-mt-1.5 text-muted-foreground">These files are added automatically.</p>
      <ul>{sources.map((i) => <Source key={i.id} item={i} onTakeOut={onTakeOut} onNavigate={onNavigate} />)}</ul>
    </PartCard>
  );
}

function Source({ item: i, onTakeOut, onNavigate }: { item: ListedItem; onTakeOut: (item: ListedItem) => void; onNavigate: Navigate }) {
  const { files, size_bytes: size, updated_at: at } = i.facts.kept as unknown as Kept;
  const keeps = typeof i.facts.keeps === "string" && i.facts.keeps ? `Keeps ${i.facts.keeps}. ` : "";
  const folder = typeof i.facts.files_folder === "string" ? folderAddress(i.facts.files_folder) : "";
  const name = <span className="wrap-anywhere">{i.name}</span>;
  return (
    <li className="flex min-w-0 items-center gap-2.5 border-t py-1 first:border-t-0">
      <Webhook aria-hidden className="size-4 shrink-0 text-muted-foreground" />
      <div className="min-w-0 flex-1 py-0.5">
        {folder ? <LinkTo to={folder} onNavigate={onNavigate} className="font-medium">{name}</LinkTo> : <span className="font-medium">{name}</span>}
        <p className="text-xs text-muted-foreground">{keeps}{files > 0 ? <>{plural(files, "file")}, {formatBytes(size)}.{at && <> The last one <When at={at} /></>}</> : "No files yet"}</p>
      </div>
      {i.can_take_out && <ActionMenu label={`More for ${i.name.slice(0, 80)}`} groups={[[{ id: "out", label: "Take it out of the project…", hint: "The source goes on working", icon: X, onSelect: () => onTakeOut(i) }]]} />}
    </li>
  );
}

import { useState } from "react";
import { Code, Copy, RefreshCw, TableProperties, Trash2 } from "lucide-react";

import { useScratchDetail, type ScratchDetail } from "@/api/tables/scratch";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { DetailPage, type DetailPageProps } from "@/components/ui/detail";
import { copyText } from "@/lib/copyLink";
import { usePlaceName } from "@/lib/goBack";
import { copyName } from "../list";
import { useKeeping, type Keeping } from "../useKeeping";
import { isNotMade, LIST, STATES, whyNot, type Navigate } from "../words";
import { AboutTable, UsedBy } from "./AboutTable";
import { ColumnsCard } from "./ColumnsCard";
import { ColumnsSheet } from "./ColumnsSheet";
import { FollowSheet } from "./FollowSheet";
import { Notices } from "./Notices";
import { QueryCard } from "./QueryCard";
import { RowsCard } from "./RowsCard";

const NOT_FOUND = 404;

/** One table that was made from a file (#3432). */
export function TablePage({ id, onNavigate }: { id: string; onNavigate: Navigate }) {
  const { data, error, refetch } = useScratchDetail(id);
  usePlaceName(data?.name);
  const frame = { crumbs: [{ label: "Scratch tables", onOpen: () => onNavigate(LIST) }], name: data?.name ?? "Scratch table", word: "table" };
  if (!data && (error as { status?: number } | null)?.status === NOT_FOUND) {
    return <DetailPage {...frame} gone={{ kind: "unknown", why: <>It was removed, the link is wrong, or you do not have its connection.</> }} />;
  }
  if (!data) return <DetailPage {...frame} load={error ? "failed" : "loading"} onAgain={() => void refetch()} />;
  return <Whole table={data} frame={frame} onNavigate={onNavigate} />;
}

type Doing = "columns" | "follow" | null;

function Whole({ table: t, frame, onNavigate }: { table: ScratchDetail; frame: Pick<DetailPageProps, "crumbs" | "name" | "word">; onNavigate: Navigate }) {
  const [doing, setDoing] = useState<Doing>(null);
  const keep = useKeeping({ onRemoved: () => onNavigate(LIST) });
  const { word, tone } = STATES[t.state];
  const made = !isNotMade(t);
  const facts = <><AboutTable table={t} onFollow={() => setDoing("follow")} onNavigate={onNavigate} /><UsedBy table={t} onNavigate={onNavigate} /></>;
  return (
    <>
      <DetailPage
        {...frame}
        status={{ word, tone }}
        line={made && <span className="font-mono text-code wrap-anywhere">{t.full_name}</span>}
        actions={
          <>
            {made && <Button type="button" onClick={() => copyName(t)}><Copy aria-hidden />Copy the name</Button>}
            <ActionMenu label="More for this table" groups={[menuOf(t, keep, () => setDoing("columns"))]} destructive={[{ id: "remove", label: "Remove the table…", icon: Trash2, reason: whyNot(t), onSelect: () => keep.remove(t) }]} />
          </>
        }
        about={<Notices table={t} keep={keep} onNavigate={onNavigate} />}
        // Before it is made there is nothing for them to stand beside.
        facts={made && facts}
        mainFact={t.source.name}
      >
        {made ? <><RowsCard table={t} /><QueryCard table={t} /><ColumnsCard table={t} keep={keep} /></> : facts}
      </DetailPage>
      {keep.question}
      {doing === "columns" && <ColumnsSheet table={t} onClose={() => setDoing(null)} />}
      {doing === "follow" && <FollowSheet table={t} onClose={() => setDoing(null)} />}
    </>
  );
}

/** Why the table cannot be made again now, or undefined. */
function whyNotAgain(t: ScratchDetail): string | undefined {
  if (t.state === "file_gone") return "The file was deleted";
  return t.state === "ok" || t.state === "pinned" ? undefined : "Not while the table is not up to date";
}

function menuOf(t: ScratchDetail, keep: Keeping, onColumns: () => void): Action[] {
  const query = { id: "query", label: "Copy the query", icon: Code, reason: t.sql ? undefined : "The table does not exist yet", onSelect: () => copyText(t.sql ?? "", "The query") };
  if (t.source.kind === "webhook") return [query];
  const closed = whyNot(t);
  const typed = t.format === "csv" || t.source.missing ? undefined : "The types come from the file";
  return [
    { id: "columns", label: "Change the columns…", icon: TableProperties, reason: closed ?? typed ?? whyNotAgain(t), onSelect: onColumns },
    { id: "again", label: "Make it again from the file", icon: RefreshCw, reason: closed ?? whyNotAgain(t), onSelect: () => keep.update(t) },
    query,
  ];
}

import { useState } from "react";
import { MessageSquareText, Workflow } from "lucide-react";

import type { ScratchDetail } from "@/api/tables/scratch";
import { Person } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { SideFact } from "@/components/ui/detail-fact";
import { SideCard } from "@/components/ui/detail-parts";
import { KindPicture, When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { inApp } from "@/lib/inApp";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few, withCount } from "@/pages/connections/parts";
import { isNotMade, noFile, sayHidden, sourcePage, type Navigate } from "../words";

const FORMATS = { csv: "CSV", jsonl: "JSON lines", parquet: "Parquet" };
const LONG = 200;

interface Props {
  table: ScratchDetail;
  onNavigate: Navigate;
}

export function AboutTable(props: Props & { onFollow: () => void }) {
  const { table: t } = props;
  return (
    <SideCard>
      <h2 className="font-semibold">About this table</h2>
      <Source {...props} />
      {t.source.kind === "webhook" ? <SideFact label="When it changes">A row is added for each event.</SideFact> : <File {...props} />}
      <SideFact label="Connection">{t.connection}<div className="text-muted-foreground">Everyone with access to this connection can read the table.</div></SideFact>
      <SideFact label="Created by"><span className="flex flex-wrap items-center gap-x-1.5"><Person email={t.made_by} /><When at={t.made_at} className="text-muted-foreground" /></span></SideFact>
    </SideCard>
  );
}

function Source({ table: t, onNavigate }: Props) {
  const page = sourcePage(t);
  const why = t.source.kind === "webhook" ? undefined : noFile(t);
  return (
    <SideFact label={t.source.kind === "webhook" ? "Webhook" : "File"}>
      {page ? <InnerLink to={page} go={onNavigate}>{t.source.name}</InnerLink> : t.source.name}
      {why && <div className="text-muted-foreground">{why}</div>}
      {t.description && <Description text={t.description} />}
    </SideFact>
  );
}

function Description({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  const cut = text.length >= LONG;
  return (
    <div className="text-muted-foreground">
      {all || !cut ? text : `${text.slice(0, LONG - 3)}…`}
      {cut && <div><Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</Button></div>}
    </div>
  );
}

/** Which version of the file it shows, and whether it moves with the file. */
function File({ table: t, onFollow }: { table: ScratchDetail; onFollow: () => void }) {
  if (t.source.missing) return null;
  return (
    <>
      {t.format && <SideFact label="File type">{FORMATS[t.format]}</SideFact>}
      {t.version > 0 && !isNotMade(t) && <SideFact label="Version">{sayCount(t.version)}{t.version === t.newest_version ? " (latest)" : ` of ${sayCount(t.newest_version)}`}</SideFact>}
      <SideFact label="When the file changes" button={t.may_change && <Button type="button" variant="link" className="px-1" aria-label="Change what happens when the file changes" onClick={onFollow}>Change…</Button>}>
        {sayFollows(t)}{t.follows && t.corrects_file && ". If a version cannot be read, it is corrected and saved as a new version of the file"}
      </SideFact>
    </>
  );
}

function sayFollows({ follows, version }: ScratchDetail): string {
  if (follows) return "The table is updated to the latest version";
  return version > 0 ? `The table stays on version ${sayCount(version)}` : "The table stays on its version";
}

const FEW = 5;

/** What stops working without the table. */
export function UsedBy({ table: { used_by: used }, onNavigate }: Props) {
  if (used.data.length + used.hidden === 0) return null;
  return (
    <SideCard>
      <h2 className="font-semibold">{withCount("Used by", used.data.length + used.hidden)}</h2>
      <Few items={used.data} few={FEW} label="Used by" idOf={(u) => `${u.kind}:${u.id}`}>
        {(u) => (
          <li className="flex items-center gap-2 py-1">
            <KindPicture icon={u.kind === "automation" ? Workflow : MessageSquareText} />
            <span className="min-w-0 flex-1"><InnerLink to={inApp(u.href)} go={onNavigate}>{u.name}</InnerLink><span className="block text-xs text-muted-foreground">{u.kind === "prompt" ? "Prompt" : `Automation. ${u.schedules?.join(". ") ?? "No schedule"}`}</span></span>
          </li>
        )}
      </Few>
      {used.hidden > 0 && <p className="text-muted-foreground">{sayHidden(used)} you do not have access to</p>}
    </SideCard>
  );
}

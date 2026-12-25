import type { ReactNode } from "react";

import type { ScratchDetail, TableState } from "@/api/tables/scratch";
import { PersonName } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { ProgressBar } from "@/components/ui/job";
import { Note } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import type { Keeping } from "../useKeeping";
import { sourcePage, type Navigate } from "../words";

interface Props {
  table: ScratchDetail;
  keep: Keeping;
  onNavigate: Navigate;
}

const Buttons = ({ children }: { children: ReactNode }) => <div className="mt-1.5 flex flex-wrap gap-2">{children}</div>;

/** Who can update it, where the reader cannot. */
const Else = ({ table: t, children = "update it" }: { table: ScratchDetail; children?: string }) => (t.may_change ? null : <> <PersonName email={t.made_by} /> or an administrator can {children}.</>);

function Update({ table: t, keep, children, busy }: Pick<Props, "table" | "keep"> & { children: string; busy: string }) {
  return t.may_change ? <Button type="button" variant="outline" busy={keep.busy === t.id && busy} onClick={() => keep.update(t)}>{children}</Button> : null;
}

const Older = ({ table: t, keep }: Props) => (
  <Note tone="warn" title="The file has a newer version.">
    The table shows version {sayCount(t.version)} of {sayCount(t.newest_version)}.{t.follows && " It follows the file, so it is updated soon."}<Else table={t} />
    {t.may_change && !t.follows && <Buttons><Update table={t} keep={keep} busy="Updating…">{`Update to version ${sayCount(t.newest_version)}`}</Update></Buttons>}
  </Note>
);

function Stuck({ table: t, keep, onNavigate }: Props) {
  const file = sourcePage(t, false);
  return (
    <Note tone="error" title={`The table could not be updated to version ${sayCount(t.newest_version)}.`}>
      {t.reason} The table still shows version {sayCount(t.version)}.<Else table={t} />
      <Buttons>
        {t.may_change && t.may_correct && <Button type="button" variant="outline" onClick={() => keep.correct(t)}>Correct the file and update…</Button>}
        {!t.may_correct && <Update table={t} keep={keep} busy="Updating…">Try again</Update>}
        {file && <Button type="button" variant="link" onClick={() => onNavigate(file)}>Open the file</Button>}
      </Buttons>
    </Note>
  );
}

const Gone = ({ table: t }: Props) => (
  <Note tone="error" title="The file of this table was deleted.">Queries on the table fail or return nothing.{t.may_change && " Remove the table, or make a new one from another file."}</Note>
);

const Failed = ({ table: t, keep }: Props) => (
  <Note tone="error" title="The table could not be made.">
    {t.reason} The file is not changed.<Else table={t}>try again</Else>
    {t.may_change && <Buttons><Update table={t} keep={keep} busy="Starting…">Try again</Update></Buttons>}
  </Note>
);

const Making = ({ table: t }: Props) => <Working table={t} title="The table is being made">You can close this page. The table can be used when it is ready.</Working>;

function Updating({ table: t }: Props) {
  if (t.version === t.newest_version) return <Working table={t} title="The table is being made again">Until it is ready, it stays as it was.</Working>;
  return <Working table={t} title={`The table is being updated to version ${sayCount(t.newest_version)}`}>Until it is ready, it shows version {sayCount(t.version)}.</Working>;
}

function Working({ table: { percent }, title, children }: { table: ScratchDetail; title: string; children: ReactNode }) {
  return (
    <Note title={percent === undefined ? `${title}.` : `${title}: ${percent}%.`}>
      {children}
      <ProgressBar share={percent ?? null} label={title} className="mt-2 max-w-96 bg-card" />
    </Note>
  );
}

const FOR: Partial<Record<TableState, (props: Props) => ReactNode>> = { older: Older, stuck: Stuck, file_gone: Gone, failed: Failed, making: Making, updating: Updating };

/** What stands in the way of using the table, and what helps. */
export function Notices(props: Props) {
  const { table: t, keep } = props;
  const State = FOR[t.state];
  return (
    <div className="grid gap-3 empty:hidden">
      {State && <State {...props} />}
      {t.copy_reason && t.state !== "making" && t.state !== "failed" && <p className="text-muted-foreground">The table reads a converted copy of the file, because {t.copy_reason}. The file is not changed.</p>}
      {t.all_text && t.format === "jsonl" && (
        <Note title="Every column is text.">
          This table was made before the portal could read types from JSON lines. {t.may_change ? "Make it again to get them." : <Else table={t}>make it again to get them</Else>} Queries that convert the text may have to change.
          {t.may_change && <Buttons><Update table={t} keep={keep} busy="Making it again…">Make it again</Update></Buttons>}
        </Note>
      )}
    </div>
  );
}

import { useId, useState } from "react";
import { Columns2, Trash2, TriangleAlert } from "lucide-react";

import type { AssetGroup, GroupMember } from "@/api/portal/hooks/duplicateGroups";
import { Person } from "@/components/patterns/Person";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { RowRadio } from "@/components/ui/choice-field";
import { Status } from "@/components/ui/status";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { cn } from "@/lib/utils";
import { sayCount, plural, sayDate } from "@/lib/values";
import { quoted, statusWord } from "../parts/words";
import { inOrder, signsOf, theOthers } from "./groups";
import { MemberPicture } from "./MemberPicture";

const FEW = 6;

interface MembersProps {
  /** Names the choice, which is one of its group. */
  name: string;
  shown: GroupMember[];
  keep: string;
  disabled: boolean;
  owner: boolean;
  signs: ReturnType<typeof signsOf>;
  onKeep: (id: string) => void;
  onLook: (id: string) => void;
}

const Choice = ({ m, name, keep, disabled, onKeep }: Pick<MembersProps, "name" | "keep" | "disabled" | "onKeep"> & { m: GroupMember }) => (
  <RowRadio name={name} label={`Keep ${quoted(m.name)}, changed ${sayDate(new Date(m.updated_at))}`} checked={m.id === keep} disabled={disabled} onChoose={() => onKeep(m.id)} />
);

/** Its name, which opens a quick look at it, and what tells it from the others. */
function Named({ m, signs, onLook }: Pick<MembersProps, "signs" | "onLook"> & { m: GroupMember }) {
  const word = statusWord(m.status);
  return (
    <>
      <Button type="button" variant="link" wrap className="justify-self-start px-0 text-left font-semibold max-md:min-h-11 max-md:px-0" onClick={() => onLook(m.id)}>{m.name}</Button>
      <span className="flex flex-wrap items-center gap-x-3 gap-y-1 empty:hidden">
        {word && <Status word={word} />}
        {m.verified && <span className="text-muted-foreground">Verified</span>}
        {signs.openedMost === m.id && <Badge variant="outline">Opened most</Badge>}
        {signs.changedLast === m.id && <Badge variant="outline">Changed last</Badge>}
      </span>
    </>
  );
}

const HEAD = "h-8 text-xs text-muted-foreground";

function AsTable({ shown, owner, ...all }: MembersProps) {
  return (
    <div className="-mx-4 border-t">
      <Table scrolls={false} aria-label="Which one to keep" className="table-fixed">
        <TableHeader>
          <TableRow>
            <TableHead className={cn(HEAD, "w-14 pl-4")}>Keep</TableHead>
            <TableHead className={cn(HEAD, "w-20")}><span className="sr-only">Picture</span></TableHead>
            <TableHead className={HEAD}>Name</TableHead>
            {owner && <TableHead className={cn(HEAD, "w-40")}>Owner</TableHead>}
            <TableHead className={cn(HEAD, "w-30")}>Changed</TableHead>
            <TableHead className={cn(HEAD, "w-20 text-right")}>Version</TableHead>
            <TableHead className={cn(HEAD, "w-20 pr-4 text-right")}>Opens</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {shown.map((m) => (
            <TableRow key={m.id} data-kept={m.id === all.keep} className="data-[kept=true]:bg-selected">
              <TableCell className="pl-2"><Choice m={m} {...all} /></TableCell>
              <TableCell><MemberPicture member={m} /></TableCell>
              <TableCell className="whitespace-normal"><Named m={m} {...all} /></TableCell>
              {owner && <TableCell className="truncate"><Person email={m.owner_email ?? ""} /></TableCell>}
              <TableCell><When at={m.updated_at} /></TableCell>
              <TableCell className="text-right tabular-nums">{sayCount(m.version)}</TableCell>
              <TableCell className="pr-4 text-right tabular-nums">{sayCount(m.opens)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

/** On a phone each asset is a row of its own, with its facts under the name. */
function AsRows({ shown, owner, ...all }: MembersProps) {
  return (
    <ul className="-mx-4" aria-label="Which one to keep">
      {shown.map((m) => (
        <li key={m.id} data-kept={m.id === all.keep} className="flex items-start gap-2 border-t py-2 pr-3 pl-1.5 data-[kept=true]:bg-selected">
          <Choice m={m} {...all} />
          <MemberPicture member={m} />
          <div className="grid min-w-0 flex-1 gap-1">
            <Named m={m} {...all} />
            <p className="text-muted-foreground">Changed <When at={m.updated_at} /> · version {m.version} · <span className="whitespace-nowrap">{plural(m.opens, "open")}</span></p>
            {owner && <Person email={m.owner_email ?? ""} />}
          </div>
        </li>
      ))}
    </ul>
  );
}

export interface GroupProps {
  group: AssetGroup;
  keep: string;
  /** Everybody's assets: whose each is. */
  owner: boolean;
  /** What is being done to the others now: "Marking…". */
  running?: { outdated?: string; trash?: string };
  /** What the last try did not do. */
  note?: React.ReactNode;
  onKeep: (id: string) => void;
  onLook: (id: string) => void;
  onCompare: () => void;
  onNot: () => void;
  onOutdated: () => void;
  onTrash: () => void;
}

/** Assets that look alike: which one stays, and what happens to the others. */
export function DuplicateGroup({ group, keep, owner, running, note, onKeep, onLook, onCompare, onNot, onOutdated, onTrash }: GroupProps) {
  const name = useId();
  const [all, setAll] = useState(false);
  const members = inOrder(group);
  const shown = all || members.length <= FEW ? members : members.slice(0, FEW - 1);
  const signs = signsOf(members);
  const others = members.length - 1;
  const busy = Boolean(running);
  const Members = useIsMobile() ? AsRows : AsTable;
  return (
    <SectionCard
      className="gap-2 pb-0"
      title={`${members.length} similar assets, ${Math.round(group.similarity)}% match`}
      action={<div className="flex flex-wrap gap-2"><Button type="button" variant="outline" disabled={busy} onClick={onCompare}><Columns2 aria-hidden />Compare</Button><Button type="button" variant="outline" disabled={busy} onClick={onNot}>Not duplicates</Button></div>}
    >
      {note}
      <p className="pb-1 text-muted-foreground">Choose the one to keep.</p>
      <Members name={name} shown={shown} keep={keep} disabled={busy} owner={owner} signs={signs} onKeep={onKeep} onLook={onLook} />
      {shown.length < members.length && <Button type="button" variant="link" className="px-0" onClick={() => setAll(true)}>Show all {sayCount(members.length)}</Button>}
      <div className="-mx-4 flex flex-wrap gap-2 border-t px-4 py-3">
        <Button type="button" variant="outline" wrap busy={running?.outdated} disabled={busy} onClick={onOutdated}><TriangleAlert aria-hidden />Mark {theOthers(others)} as outdated</Button>
        <Button type="button" variant="outline" wrap busy={running?.trash} disabled={busy} onClick={onTrash}><Trash2 aria-hidden />Move {theOthers(others)} to Trash…</Button>
      </div>
    </SectionCard>
  );
}

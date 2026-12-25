import { FileCode, GitCompare, History, Undo2 } from "lucide-react";

import { useVersions, type SavedVersion } from "@/api/automations/versions";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { Note } from "@/components/ui/say";
import { copyLink } from "@/lib/copyLink";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount, sayDateAndHour, sayWhen } from "@/lib/values";
import { hasDraft } from "../code/draft";
import type { One } from "../page/useOne";
import { Quiet, TwoLines } from "../parts/cells";
import { usePeople } from "../parts/useYou";
import { linkTo } from "../routes";
import { Marks, marksOf, saySavedBy } from "./SavedBy";
import { useNewest } from "./useNewest";
import { toShown } from "./versionLinks";
import { sayChange, sayFew, sayLines } from "./versionWords";

interface Props {
  one: One;
  onBack: (version: number) => void;
}

const othersOf = ({ saved_together: with_ }: SavedVersion) => (with_?.scripts?.length ?? 0) + (with_?.others ?? 0);
const sayTogether = (v: SavedVersion) => (othersOf(v) > 0 ? `Saved together with ${plural(othersOf(v), "other automation")}` : "");

const columnsOf = (nameOf: (email: string) => string): ListColumn<SavedVersion>[] => [
  { id: "changed", label: "What changed", text: (v) => [sayChange(v), sayTogether(v)].filter(Boolean).join(" "), cell: (v) => <TwoLines first={v.change_summary ? sayChange(v) : <Quiet>{sayChange(v)}</Quiet>} second={sayTogether(v)} />, width: 340 },
  { id: "saved_by", label: "Saved by", text: (v) => saySavedBy(v, nameOf), width: 180 },
  { id: "saved", label: "Saved", text: (v) => sayDateAndHour(new Date(v.saved_at)), width: 160, order: "time" },
  { id: "lines", label: "Lines of code", text: (v) => (v.previous === 0 ? "" : sayLines(v)), cell: (v) => (v.previous === 0 ? <Quiet>–</Quiet> : sayFew(v) || <Quiet>None</Quiet>), width: 150 },
];

/** Every version, the newest first. */
export function VersionList({ one, onBack }: Props) {
  const { id, row, full, writes, go, currentPath } = one;
  const [state, onState] = useListAddress(currentPath, go);
  const list = useVersions(id, state);
  const nameOf = usePeople(list.rows.map((v) => v.saved_by));
  const now = full.contract.version;
  const newest = useNewest(one);
  const unsaved = writes && hasDraft(id, full.source);
  const rowOf = (v: SavedVersion): ListRow => {
    const to = toShown(one, { version: v.version });
    const older = v.version !== now;
    return {
      id: String(v.version),
      name: `Version ${sayCount(v.version)}`,
      href: linkTo(to),
      onOpen: () => go(to),
      after: <Marks of={v} library={row.library} />,
      line: [marksOf(v, row.library).join(", "), sayChange(v), `${saySavedBy(v, nameOf)}, ${sayWhen(new Date(v.saved_at))}`, sayTogether(v)].filter(Boolean),
      actions: [
        [
          { id: "changed", label: "Show what it changed", icon: History, onSelect: () => go(to) },
          ...(older ? [{ id: "compare", label: `Compare with version ${sayCount(now)}, ${newest.said}`, icon: GitCompare, onSelect: () => go(toShown(one, { version: v.version, against: now })) }] : []),
          { id: "code", label: "Show the code", icon: FileCode, onSelect: () => go(toShown(one, { version: v.version, code: true })) },
        ],
        ...(writes && older ? [[{ id: "back", label: "Go back to this version…", icon: Undo2, onSelect: () => onBack(v.version) }]] : []),
      ],
    };
  };
  return (
    <ListPage
      {...list}
      within
      title="Versions"
      nouns={["version", "versions"]}
      icon={History}
      state={state}
      onState={onState}
      startSort={{ key: "version", dir: "desc" }}
      nameLabel="Version"
      columns={columnsOf(nameOf)}
      rowOf={rowOf}
      wraps
      searchLabel="Search by words, person, day or number"
      notes={(unsaved || now === 1) && (
        <>
          {unsaved && <Note title="Your changes in Source are not a version yet.">They become version {sayCount(now + 1)} when you save.</Note>}
          {now === 1 && <p className="text-muted-foreground">It was not changed yet. Each time someone saves the code, a new version is added here.</p>}
        </>
      )}
      emptyTitle="No versions"
      empty="Each time someone saves the code, a version is added here."
    />
  );
}

export const copyVersion = (one: One, version: number): void => copyLink(linkTo(toShown(one, { version })));

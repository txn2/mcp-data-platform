import { BookOpen } from "lucide-react";

import { useLibraryUsers, type LibraryUser } from "@/api/automations/libraries";
import { Badge } from "@/components/ui/badge";
import { CopyLine } from "@/components/ui/code";
import { ListPage, type ListColumn, type ListFilter, type ListRow } from "@/components/ui/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { usePeople } from "../parts/useYou";
import { linkTo, toAutomation } from "../routes";
import { titleOf } from "../words";

const OLDER: ListFilter = { id: "show", label: "Older versions", kind: "only", options: [{ value: "older", label: "Older versions only" }] };

function sayUse(all: number, libraries: number): string {
  const automations = plural(all - libraries, "automation");
  const both = libraries > 0 ? `${automations} and ${plural(libraries, "library", "libraries")}` : automations;
  return `${both} ${all === 1 ? "uses" : "use"} it. A new version changes nothing for ${all === 1 ? "it until its owner takes" : "them until their owners take"} it.`;
}

/** The line that an automation puts at the top of its code. */
function ForCode({ one, line }: { one: One; line: string }) {
  return (
    <div className="rounded-lg border bg-card p-4">
      <CopyLine title="Line for the code" help={`An automation loads version ${sayCount(one.full.contract.version)} with this line at the top of its code. Leave out the functions that it does not need.`} text={line} />
    </div>
  );
}

/** Which automations load this library, and in which version (#3422). */
export function UsedByPart({ one }: { one: One }) {
  const { base, go, currentPath } = one;
  const [state, onState] = useListAddress(currentPath, go);
  const list = useLibraryUsers(one.id, state);
  const nameOf = usePeople(list.rows.map((u) => u.owner));
  const newest = one.full.contract.version;
  const { all = 0 } = list;
  const { line, libraries = 0 } = list.query.data ?? {};
  const columns: ListColumn<LibraryUser>[] = [
    { id: "version", label: "Version that it uses", text: (u) => `Version ${u.version}`, cell: (u) => <span className="flex flex-wrap items-center gap-2">Version {sayCount(u.version)}<Badge variant={u.older ? "warning" : "success"}>{u.older ? "Older" : "Newest"}</Badge></span>, width: 220 },
    { id: "owner", label: "Owner", text: (u) => (u.owner ? nameOf(u.owner) : "No owner"), width: 200 },
  ];
  const rowOf = (u: LibraryUser): ListRow => {
    const to = toAutomation(u.id, undefined, base);
    return { id: u.id, name: titleOf(u), href: linkTo(to), onOpen: () => go(to), under: u.library ? "Library" : undefined, line: [`Version ${u.version}${u.older ? `, the newest is ${newest}` : ""}`, u.owner ? nameOf(u.owner) : "No owner"] };
  };
  return (
    <>
      <ListPage
        {...list}
        title="Used by"
        within
        nouns={["automation", "automations"]}
        icon={BookOpen}
        state={state}
        onState={onState}
        startSort={{ key: "name", dir: "asc" }}
        notes={all > 0 && <p>{sayUse(all, libraries)}</p>}
        searchLabel="Search by name or owner"
        columns={columns}
        filters={[OLDER]}
        rowOf={rowOf}
        emptyTitle="No automation uses it yet"
        empty="Put the line for the code at the top of an automation."
      />
      {line && <ForCode one={one} line={line} />}
    </>
  );
}

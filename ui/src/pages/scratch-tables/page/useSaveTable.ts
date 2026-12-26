import { changeTable, readTable, useOnTable, type ScratchDetail, type TableChange } from "@/api/tables/scratch";
import { useSavedFirst, type Difference } from "@/components/patterns/SavedFirst";
import { sayCount } from "@/lib/values";
import { sayType } from "../words";

const sayFollows = (t: ScratchDetail) => (t.follows ? "The table always has the newest version" : "The table keeps this version");
const sayColumns = (t: ScratchDetail) => t.declared_columns.map((c) => `${c.name} (${sayType(c.type)})`).join(", ");

/** What else is true of the table now, in the words of its page. */
function differ(was: ScratchDetail, now: ScratchDetail): Difference[] {
  const facts: [string, (t: ScratchDetail) => string][] = [
    ["Columns", sayColumns], ["The first line has the names of the columns", (t) => (t.header_line ? "Yes" : "No")],
    ["When the file changes", sayFollows], ["Version", (t) => sayCount(t.version)],
  ];
  return facts.filter(([, say]) => say(was) !== say(now)).map(([label, say]) => ({ label, theirs: say(now) }));
}

/**
 * Saves a change to the table as it was when the form was opened. Another
 * change that came first is shown, and the person decides which values go on.
 */
export function useSaveTable(table: ScratchDetail, onTheirs: (now: ScratchDetail) => void) {
  const of = (t: ScratchDetail) => ({ t, version: t.base_version });
  const first = useSavedFirst({
    start: of(table),
    read: async () => of(await readTable(table.id)),
    differ: (was, now) => differ(was.t, now.t),
    onTheirs: (now) => onTheirs(now.t),
  });
  const { t, version } = first.based;
  const save = useOnTable(t, (change: TableChange) => changeTable(t.id, change, version));
  const send = (change: TableChange, onSaved: (after: ScratchDetail) => void) =>
    save.mutate(change, { onSuccess: onSaved, onError: (e) => void first.caught(e).then((clash) => clash && save.reset()) });
  return { based: t, note: first.note, save, send };
}

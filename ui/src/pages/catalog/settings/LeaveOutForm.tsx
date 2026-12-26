import { useMemo, useState } from "react";

import { changedSince } from "@/api/changes";
import { nameId, useSaveScanSettings, useScanSettings, type CatalogPart, type ConnectionName, type ScannedConnection } from "@/api/admin/hooks/catalogScans";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { plural } from "@/lib/values";
import { messageOf, SmallForm } from "@/pages/knowledge/parts/sending";
import { kindWord, quoted, sayFound } from "../words";
import { entriesOf, tidied, withEntries } from "./entries";
import { connectionItem, connectionSource, partSource } from "./partSource";

/** Says who was first, in words that say what to do about it. */
export const saySaveError = (error: unknown) =>
  changedSince(error) ? "Another administrator changed the settings. Check the list, then try again." : messageOf(error);

/** The same under a form, which keeps what was chosen. */
export const sayStillHere = (error: unknown) => `${saySaveError(error)} Your selection is still here.`;

/** The connection, and what is known of its last scan where that was read. */
type Chosen = ConnectionName & Partial<Pick<ScannedConnection, "result" | "found">>;

const HINT: Record<string, string> = { trino: "You can exclude a catalog, a schema or a single table.", api: "You can exclude one or more operations.", graphql: "You can exclude all queries, all mutations, or single ones." };
const NAMED = 3;

/** What the choice takes away: how much leaves the catalog, and which names the last scan did not know. */
function Effect({ of, chosen, known }: { of: Chosen; chosen: string[]; known: ReadonlyMap<string, CatalogPart> }) {
  if (chosen.length === 0) return <>{HINT[of.connection_kind]}</>;
  const kind = of.connection_kind;
  const n = tidied(kind, chosen).reduce((sum, entry) => sum + (known.get(entry)?.found ?? 0), 0);
  const unknown = chosen.filter((entry) => !known.has(entry));
  const them = n === 1 ? "it" : "them";
  return (
    <>
      {n > 0 && <span className="block"><b>{sayFound(kind, n)} {n === 1 ? "is" : "are"} removed from the catalog</b> with the next scan. People and assistants can no longer find {them} with search.{of.found !== undefined && n >= of.found && " This is everything that the last scan found."} Descriptions and tags are kept.</span>}
      {unknown.length > 0 && <span className="block">The last scan did not find <span className="font-mono text-code">{unknown.slice(0, NAMED).join(", ")}</span>{unknown.length > NAMED && ` and ${unknown.length - NAMED} more`}. Names are case-sensitive.</span>}
    </>
  );
}

function Parts({ of, out, value, onChange }: { of: Chosen; out: string[]; value: string[]; onChange: (entries: string[]) => void }) {
  const [known, setKnown] = useState<ReadonlyMap<string, CatalogPart>>(new Map());
  const source = useMemo(
    () => partSource({ connection: of, out, scanned: of.result !== "new", seen: (parts) => setKnown((now) => new Map([...now, ...parts.map((p) => [p.entry, p] as const)])) }),
    [of, out],
  );
  return <PickManyField label="Items to exclude" required missing="Choose at least one item." source={source} value={value} onChange={onChange} note={<Effect of={of} chosen={value} known={known} />} />;
}

const NONE: string[] = [];

/** Leaves parts of a connection out of the catalog (#3454). Without `of` the connection is chosen first. */
export function LeaveOutForm({ of, onClose }: { of?: Chosen; onClose: () => void }) {
  const settings = useScanSettings().data;
  const save = useSaveScanSettings();
  const [seen, setSeen] = useState<ReadonlyMap<string, ScannedConnection>>(new Map());
  const [id, setId] = useState<string | null>(null);
  const [entries, setEntries] = useState<string[]>([]);
  const chosen: Chosen | undefined = of ?? (id ? seen.get(id) : undefined);
  const out = useMemo(() => (settings && chosen ? entriesOf(settings, chosen) : NONE), [settings, chosen]);
  const connections = useMemo(() => connectionSource((rows) => setSeen((now) => new Map([...now, ...rows.map((r) => [r.id, r] as const)]))), []);

  const send = async () => {
    if (!settings || !chosen) throw new Error("Loading settings…");
    const added = tidied(chosen.connection_kind, entries);
    const what = added.length === 1 ? quoted(added[0]!) : plural(added.length, "item");
    await save.mutateAsync({
      was: settings,
      change: { exclusions: withEntries(settings.exclusions, chosen, tidied(chosen.connection_kind, [...out, ...added])) },
      said: () => `${what} of ${quoted(chosen.connection)} ${added.length === 1 ? "is" : "are"} excluded from the next scan`,
    });
  };

  return (
    <SmallForm
      title={out.length > 0 ? "Exclude more items" : "Exclude from scans"}
      about={of && `${of.connection}, ${kindWord(of.connection_kind)}`}
      dirty={entries.length > 0}
      label="Exclude"
      doing="Saving…"
      failed="The exclusion could not be saved"
      say={sayStillHere}
      onSend={send}
      onClose={onClose}
    >
      {!of && <PickOneField label="Connection" required missing="Choose a connection." source={connections} value={id} known={id && seen.has(id) ? [connectionItem(seen.get(id)!)] : []} onChange={(next) => { setId(next); setEntries([]); }} />}
      {chosen && <Parts key={nameId(chosen)} of={chosen} out={out} value={entries} onChange={setEntries} />}
    </SmallForm>
  );
}

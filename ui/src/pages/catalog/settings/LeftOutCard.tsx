import { Plug, Plus, X } from "lucide-react";

import type { ConnectionName, Exclusion, ScanSettings } from "@/api/admin/hooks/catalogScans";
import { nameId } from "@/api/admin/hooks/catalogScans";
import { Button, IconButton } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { Few } from "@/pages/knowledge/parts/Few";
import { kindWord } from "../words";
import { entryWord, isDeleted } from "./entries";

const CONNECTIONS = 12;
const ENTRIES = 6;

export interface LeftOutActions {
  /** Adds to one connection, or asks which one. */
  onAdd: (of?: ConnectionName) => void;
  onScanAgain: (of: Exclusion, entry: string) => void;
  onRemoveAll: (of: Exclusion) => void;
}

/** What one connection leaves out. Of a deleted one there is only the way to clear it away. */
function OfConnection({ of, gone, onAdd, onScanAgain, onRemoveAll }: LeftOutActions & { of: Exclusion; gone: boolean }) {
  return (
    <li className="grid grid-cols-[minmax(0,1fr)] gap-1 border-t pt-3">
      <div className="flex items-start gap-3">
        <span aria-hidden className="grid size-8 shrink-0 place-items-center rounded-md bg-muted text-muted-foreground"><Plug className="size-4" /></span>
        <h4 className="min-w-0 flex-1 wrap-anywhere">
          <span className="block font-semibold">{of.connection}</span>
          <span className="font-normal text-muted-foreground">{gone ? "This connection was deleted" : kindWord(of.connection_kind)}</span>
        </h4>
        {gone
          ? <Button type="button" variant="outline" onClick={() => onRemoveAll(of)} aria-label={`Remove all exclusions for ${of.connection}`}>Remove all</Button>
          : <Button type="button" variant="outline" onClick={() => onAdd(of)} aria-label={`Exclude more items of ${of.connection}`}>Exclude more…</Button>}
      </div>
      <Few items={of.entries} limit={ENTRIES}>
        {(shown) => (
          <ul aria-label={`Excluded from ${of.connection}`} className="md:pl-11">
            {shown.map((entry) => (
              <li key={entry} className="flex min-h-9 items-center gap-3 border-b last:border-b-0">
                <span className="min-w-0 flex-1 py-1.5 wrap-anywhere"><span className="mr-2.5 font-mono text-code">{entry}</span><span className="text-muted-foreground">{entryWord(of.connection_kind, entry)}</span></span>
                {!gone && <IconButton label={`Include ${entry} again`} onClick={() => onScanAgain(of, entry)}><X aria-hidden /></IconButton>}
              </li>
            ))}
          </ul>
        )}
      </Few>
    </li>
  );
}

/** Everything the catalog leaves out, by connection. Those of deleted connections come last. */
export function LeftOutCard({ settings, ...actions }: LeftOutActions & { settings: ScanSettings }) {
  const gone = (x: Exclusion) => isDeleted(settings, x);
  const all = [...settings.exclusions.filter((x) => !gone(x)), ...settings.exclusions.filter(gone)];
  return (
    <DocumentCard
      title="Excluded from scans"
      sub="Excluded catalogs, schemas, tables and operations are not listed in the catalog, so people and assistants cannot find them with search. This does not block access: people whose persona allows the connection can still query them. To exclude something, select “Exclude…”. To include it again, remove it here."
      tools={<Button type="button" variant="outline" onClick={() => actions.onAdd()}><Plus aria-hidden />Exclude…</Button>}
    >
      {all.length === 0
        ? <p>Nothing is excluded. All connections are scanned completely.</p>
        : <Few items={all} limit={CONNECTIONS}>{(shown) => <ul className="grid gap-4">{shown.map((x) => <OfConnection key={nameId(x)} of={x} gone={gone(x)} {...actions} />)}</ul>}</Few>}
    </DocumentCard>
  );
}

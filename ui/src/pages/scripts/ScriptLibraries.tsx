import { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import type { LibraryPin } from "@/api/portal/hooks/libraryPins";
import { useVendorLibraries, type VendorLibrary } from "@/api/portal/hooks/vendorTemplates";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";

// ScriptLibraries is a script's Libraries section (#3252): the version of each
// library it loads, the newest saved, and for one it is behind on, what each
// version it has not taken changed. Nothing here moves the script: a pinned
// version is a choice, and being behind is never an error. A vendor library's
// newest version comes from its catalog, told only to a reader who sees the
// catalog; for anyone else it shows its versions alone.

/** LibraryRow is one library as the section shows it. */
export interface LibraryRow {
  pin: LibraryPin;
  /** The vendor's name, for a vendor library. */
  vendor?: string;
  /** Whether the reader may read what each newer version changed. */
  readable: boolean;
}

/** libraryRows joins the server's pins with what each vendor library's catalog says. */
export function libraryRows(pins: LibraryPin[], vendors: VendorLibrary[]): LibraryRow[] {
  return pins.map((pin) => {
    if (!pin.vendor) return { pin, readable: true };
    const v = vendors.find((l) => l.name === pin.name);
    const latest = v?.latest ?? 0;
    return {
      pin: { ...pin, latest, behind: latest > pin.version },
      vendor: v?.vendor || pin.name.split("/")[0],
      readable: latest > 0,
    };
  });
}

export function ScriptLibraries({ scriptId, libraries = [] }: { scriptId: string; libraries?: LibraryPin[] }) {
  const { data: vendors } = useVendorLibraries(libraries.some((l) => l.vendor) ? scriptId : "");
  const rows = libraryRows(libraries, vendors ?? []);
  if (rows.length === 0) return null;
  return (
    <SectionCard title="Libraries">
      <div className="space-y-2">
        <p className="text-sm text-muted-foreground">
          The version of each library this script loads. A newer save of a library does not move it; change the load
          line to take it.
        </p>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Library</TableHead>
              <TableHead>Pinned</TableHead>
              <TableHead>Latest</TableHead>
              <TableHead />
              <TableHead />
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((row) => (
              <LibraryTableRow key={`${row.pin.name}@${row.pin.version}`} row={row} />
            ))}
          </TableBody>
        </Table>
      </div>
    </SectionCard>
  );
}

function LibraryTableRow({ row }: { row: LibraryRow }) {
  const { pin } = row;
  return (
    <TableRow data-testid={`library-${pin.name}`}>
      <TableCell className="whitespace-normal">
        <div className="font-mono text-sm font-semibold">{pin.name}</div>
        {row.vendor && <div className="text-xs text-muted-foreground">Vendor, from the {row.vendor} API catalog</div>}
      </TableCell>
      <TableCell>v{pin.version}</TableCell>
      <TableCell>{pin.latest > 0 ? `v${pin.latest}` : "—"}</TableCell>
      <TableCell>
        {pin.latest > 0 &&
          (pin.behind ? <Badge variant="warning">Behind</Badge> : <Badge variant="muted">Up to date</Badge>)}
      </TableCell>
      <TableCell className="whitespace-normal">
        <NewerVersions row={row} />
      </TableCell>
    </TableRow>
  );
}

// NewerVersions lists what each version the script has not taken changed, or
// says why it cannot.
function NewerVersions({ row }: { row: LibraryRow }) {
  const [open, setOpen] = useState(true);
  const { pin } = row;
  if (!row.readable) {
    return (
      <span className="text-xs text-muted-foreground">
        You cannot open <span className="font-mono">{pin.name}</span>, so its change summaries are not shown.
      </span>
    );
  }
  if (!pin.behind || pin.changes.length === 0) return null;
  const Icon = open ? ChevronDown : ChevronRight;
  return (
    <div className="space-y-1.5">
      <button
        type="button"
        className="inline-flex items-center gap-1 text-xs text-muted-foreground"
        onClick={() => setOpen(!open)}
        aria-expanded={open}
      >
        <Icon className="size-3" />
        {pin.changes.length} newer {pin.changes.length === 1 ? "version" : "versions"}
      </button>
      {open && (
        <ul className="space-y-1.5 rounded-md bg-muted/50 px-3 py-2.5">
          {pin.changes.map((c) => (
            <li key={c.version} className="text-sm">
              <span className="font-mono font-semibold">v{c.version}</span>{" "}
              <span className="text-muted-foreground">
                {c.author || "unknown"}, {new Date(c.created_at).toLocaleDateString()}
              </span>
              <br />
              {c.summary || <span className="text-muted-foreground">No change summary.</span>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

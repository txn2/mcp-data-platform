import { useState } from "react";

import type { FilesOf } from "@/api/admin/hooks/storage";
import type { StorageBucketUsage, StorageReport } from "@/api/admin/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { formatBytes } from "@/lib/format";
import { formatCount } from "@/lib/chart";
import { plural, sayCount, sayDateAndHour } from "@/lib/values";
import { FilesSheet } from "./FilesSheet";
import { sayPurpose } from "./stores";

const FIRST = 10;
const NAMES = { unused: "Files that nothing uses", missing: "Entries without their file" };

interface CountProps {
  row: StorageBucketUsage;
  of: FilesOf["of"];
  onOpen: (files: FilesOf) => void;
}

/** How many there are, which opens them. */
function Count({ row, of, onOpen }: CountProps) {
  const n = row[of];
  if (n === undefined) return <span className="text-muted-foreground">Not counted</span>;
  if (n === 0) return <span className="text-muted-foreground">None</span>;
  return <Button type="button" variant="link" className="-ml-1 min-w-11 justify-start px-1" aria-label={`${sayCount(n)}: ${NAMES[of]}, show them`} onClick={() => onOpen({ of, bucket: row.bucket, purpose: row.purpose })}>{sayCount(n)}</Button>;
}

const keyOf = (b: StorageBucketUsage) => `${b.bucket}/${b.purpose}`;

function Cards({ rows, onOpen }: { rows: StorageBucketUsage[] } & Pick<CountProps, "onOpen">) {
  return (
    <ul className="w-full">
      {rows.map((b) => (
        <li key={keyOf(b)} className="grid gap-0.5 border-b py-2.5 wrap-anywhere last:border-b-0">
          <b className="font-semibold">{sayPurpose(b.purpose)}</b>
          <span className="text-muted-foreground">{b.bucket}</span>
          <span>{formatBytes(b.bytes)}, {plural(b.objects, "file")}</span>
          {(["unused", "missing"] as const).map((of) => b[of] !== 0 && <span key={of} className="flex flex-wrap items-center gap-x-1">{NAMES[of]}: <Count row={b} of={of} onOpen={onOpen} /></span>)}
        </li>
      ))}
    </ul>
  );
}

function Rows({ rows, onOpen }: { rows: StorageBucketUsage[] } & Pick<CountProps, "onOpen">) {
  return (
    <Table>
      <TableHeader>
        <TableRow><TableHead>Kind</TableHead><TableHead>Bucket</TableHead><TableHead className="text-right">Size</TableHead><TableHead className="text-right">Files</TableHead><TableHead className="whitespace-normal">{NAMES.unused}</TableHead><TableHead className="whitespace-normal">{NAMES.missing}</TableHead></TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((b) => (
          <TableRow key={keyOf(b)}>
            <TableCell className="font-medium whitespace-normal">{sayPurpose(b.purpose)}</TableCell>
            <TableCell className="min-w-32 whitespace-normal wrap-anywhere">{b.bucket}</TableCell>
            <TableCell className="text-right tabular-nums">{formatBytes(b.bytes)}</TableCell>
            <TableCell className="text-right tabular-nums">{formatCount(b.objects)}</TableCell>
            <TableCell><Count row={b} of="unused" onOpen={onOpen} /></TableCell>
            <TableCell><Count row={b} of="missing" onOpen={onOpen} /></TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** How old a file is before it is deleted: "a day", "36 hours". */
export const sayAge = (hours: number) => (hours === 24 ? "a day" : hours % 24 === 0 ? plural(hours / 24, "day") : plural(hours, "hour"));

function sayCounted({ last_scan, deletes_unused, unused_after_hours }: StorageReport) {
  const when = last_scan ? `Counted on ${sayDateAndHour(new Date(last_scan.finished_at))}.` : "The files were never counted, so the sizes are what was saved and deleted since the start.";
  const what = deletes_unused ? `The platform deletes files that nothing uses when they are older than ${sayAge(unused_after_hours)}.` : "Files that nothing uses are kept: deleting them is turned off on this server.";
  return `${when} ${what}`;
}

/** What is in the buckets, by kind. */
export function Files({ report, go }: { report: StorageReport; go: (path: string) => void }) {
  const phone = useIsMobile();
  const [all, setAll] = useState(false);
  const [open, setOpen] = useState<FilesOf | null>(null);
  const { buckets } = report;
  const rows = all ? buckets : buckets.slice(0, FIRST);
  return (
    <SectionCard title="Files">
      {buckets.length === 0 ? <p className="text-muted-foreground">No files are stored yet.</p> : (
        <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-2">
          <div className="w-full">{phone ? <Cards rows={rows} onOpen={setOpen} /> : <Rows rows={rows} onOpen={setOpen} />}</div>
          {buckets.length > FIRST && <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(buckets.length)}`}</Button>}
          <p className="text-muted-foreground">{sayCounted(report)}</p>
        </div>
      )}
      {open && <FilesSheet files={open} title={NAMES[open.of]} deletes={report.deletes_unused ? sayAge(report.unused_after_hours) : ""} onClose={() => setOpen(null)} go={go} />}
    </SectionCard>
  );
}

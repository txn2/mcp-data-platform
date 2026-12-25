import { useEffect, useState } from "react";
import { ChevronDown, ChevronRight, Download, File } from "lucide-react";

import type { AnswerPart, ToolAnswer } from "@/api/admin/hooks/tools";
import { Button } from "@/components/ui/button";
import { JsonBlock } from "@/components/ui/json";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Fact, Facts } from "@/components/ui/values";
import { linkToOpen } from "@/lib/assetLinks";
import { saveBlob } from "@/lib/download";
import { formatBytes } from "@/lib/format";
import { sayCount } from "@/lib/values";
import { cellText, toBlob, type AnswerTable } from "./answerFile";
import { isValues } from "./draft";
import { labelOf } from "./words";

const FIRST = 25;
const MORE = 100;

/** The rows of a query. It scrolls in its own box. */
export function RowsOf({ table: { columns, rows } }: { table: AnswerTable }) {
  const [n, setN] = useState(FIRST);
  if (rows.length === 0) return <p>The query ran and found no rows.</p>;
  const isNumber = columns.map((_, i) => rows.slice(0, FIRST).every((r) => r[i] === null || typeof r[i] === "number"));
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <div data-grid className="rounded-md border">
        <Table>
          <TableHeader><TableRow>{columns.map((c, i) => <TableHead key={i} className={isNumber[i] ? "text-right" : undefined}>{c}</TableHead>)}</TableRow></TableHeader>
          <TableBody>
            {rows.slice(0, n).map((r, i) => (
              <TableRow key={i}>{r.map((v, j) => <TableCell key={j} className={isNumber[j] ? "text-right tabular-nums" : undefined}><span className="block max-w-80 truncate" title={cellText(v)}>{v === null || v === undefined ? <span className="text-muted-foreground">empty</span> : cellText(v)}</span></TableCell>)}</TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      {rows.length > n && <div className="flex flex-wrap items-center gap-3"><span className="text-muted-foreground">{sayCount(n)} of {sayCount(rows.length)} rows</span><Button type="button" variant="link" className="px-1" onClick={() => setN(n + MORE)}>Show {Math.min(MORE, rows.length - n)} more</Button></div>}
    </div>
  );
}

/** A picture or a sound is drawn from its bytes, which came with the answer. */
function useBytes(part: AnswerPart) {
  const [url, setUrl] = useState("");
  useEffect(() => {
    const made = URL.createObjectURL(toBlob(part));
    setUrl(made);
    return () => URL.revokeObjectURL(made);
  }, [part]);
  return url;
}

function Picture({ part }: { part: AnswerPart }) {
  const url = useBytes(part);
  return url ? <img src={url} alt={`Picture that the tool returned${part.name ? `: ${part.name}` : ""}`} className="h-auto max-h-120 max-w-full rounded-md border bg-white object-contain" /> : null;
}

function Sound({ part }: { part: AnswerPart }) {
  const url = useBytes(part);
  return url ? <audio controls src={url} aria-label={`Sound that the tool returned${part.name ? `: ${part.name}` : ""}`} className="w-full" /> : null;
}

function FilePart({ part }: { part: AnswerPart }) {
  const name = part.name?.split("/").pop() || "answer";
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-md border p-3">
      <File aria-hidden className="size-5 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1"><b className="block">The tool returned a file</b><span className="wrap-anywhere text-muted-foreground">{name}{part.size !== undefined && `, ${formatBytes(part.size)}`}. It cannot be shown here.</span></span>
      <Button type="button" variant="outline" onClick={() => saveBlob(toBlob(part), name)}><Download aria-hidden />Download</Button>
    </div>
  );
}

/** What a tool names is only a link when it leads somewhere safe. */
function LinkPart({ part: { uri = "", name } }: { part: AnswerPart }) {
  const href = linkToOpen(uri);
  return <p className="wrap-anywhere">{href ? <a href={href} target="_blank" rel="noopener noreferrer" className="text-link underline underline-offset-2">{name || uri}</a> : <>{name && `${name}: `}<code className="text-code">{uri}</code></>}</p>;
}

const PARTS: Partial<Record<AnswerPart["type"], React.ComponentType<{ part: AnswerPart }>>> = { image: Picture, audio: Sound, file: FilePart, link: LinkPart };

/** Pictures, sounds, files and links of an answer. Its text is shown by itself. */
export function OtherParts({ parts }: { parts: AnswerPart[] }) {
  return parts.map((part, i) => {
    const Part = PARTS[part.type];
    return Part ? <Part key={i} part={part} /> : null;
  });
}

const isPlain = (v: unknown) => typeof v !== "object" || v === null || (Array.isArray(v) && v.every((x) => typeof x !== "object"));
const sayPlain = (v: unknown) => (Array.isArray(v) ? v.join(", ") : cellText(v));

function AddedValue({ title, value }: { title: string; value: unknown }) {
  if (typeof value === "string") return <p className="whitespace-pre-line wrap-anywhere">{value}</p>;
  if (Array.isArray(value) && isPlain(value)) return <ul className="list-disc pl-5">{value.map((v, i) => <li key={i} className="wrap-anywhere">{cellText(v)}</li>)}</ul>;
  if (isValues(value) && Object.values(value).every(isPlain)) return <Facts>{Object.entries(value).map(([k, v]) => <Fact key={k} label={labelOf(k)}>{sayPlain(v) || "Not known"}</Fact>)}</Facts>;
  return <JsonBlock title={title} value={value} />;
}

function Added({ title, value }: { title: string; value: unknown }) {
  const [open, setOpen] = useState(false);
  const Chevron = open ? ChevronDown : ChevronRight;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={open} onClick={() => setOpen(!open)}><Chevron aria-hidden />{title}</Button>
      {open && <AddedValue title={title} value={value} />}
    </div>
  );
}

/** What the platform put beside the tool's own answer, one line each. */
export function PlatformAdded({ added }: { added: NonNullable<ToolAnswer["added"]> }) {
  if (added.length === 0) return null;
  return <div className="grid grid-cols-[minmax(0,1fr)] gap-1 border-t pt-3"><h3 className="font-semibold">What the platform added</h3>{added.map((a) => <Added key={a.key} title={a.title} value={a.value} />)}</div>;
}

import { useMemo, useState } from "react";
import type { FileMetaData } from "hyparquet";
import { Button } from "@/components/ui/button";
import { ShowAs } from "@/components/ui/document-parts";
import { Loading } from "@/components/ui/say";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Fact, Facts } from "@/components/ui/values";
import { DownloadLink, ViewerFrame, ViewerSays } from "@/components/ui/viewer";
import { formatBytes } from "@/lib/format";
import { plural, sayCount } from "@/lib/values";
import { DataTable } from "./DataTable";
import { codecsOf, parquetColumns, type ParquetColumn } from "./parquet/schema";
import { useParquetFile, useParquetRows, type OpenFile } from "./parquet/useParquet";

interface ParquetRendererProps {
  contentUrl: string;
  fileName?: string;
  sizeBytes?: number;
}

type View = "rows" | "columns";

const VIEWS: { value: View; label: string }[] = [{ value: "rows", label: "Rows" }, { value: "columns", label: "Columns" }];

/**
 * A Parquet file: its rows, read as they are needed, and its columns with the
 * kind each has when a table is made from the file.
 */
export function ParquetRenderer({ contentUrl, fileName, sizeBytes }: ParquetRendererProps) {
  const [tries, setTries] = useState(0);
  const { open, error } = useParquetFile(contentUrl, sizeBytes, tries);
  const name = fileName || "Parquet file";
  const download = <DownloadLink url={contentUrl} name={fileName} short />;

  if (error) {
    return (
      <ViewerFrame name={name} download={download}>
        <ViewerSays error title="This Parquet file could not be read" details={error} actions={<Button type="button" onClick={() => setTries((n) => n + 1)}>Try again</Button>}>
          It may be damaged, or your connection may have dropped. Download it to open it in another program.
        </ViewerSays>
      </ViewerFrame>
    );
  }
  if (!open) return <ViewerFrame name={name} download={download}><Loading label="Opening the file" className="px-4" /></ViewerFrame>;
  return <OpenParquet open={open} name={name} download={download} onRetry={() => setTries((n) => n + 1)} />;
}

function OpenParquet({ open, name, download, onRetry }: { open: OpenFile; name: string; download: React.ReactNode; onRetry: () => void }) {
  const [view, setView] = useState<View>("rows");
  // Choosing draws the other view in place of this one, and the choice with it.
  const [chose, setChose] = useState(false);
  const show = (next: View) => {
    setChose(true);
    setView(next);
  };
  const columns = useMemo(() => parquetColumns(open.metadata), [open.metadata]);
  const names = useMemo(() => columns.map((c) => c.name), [columns]);
  const { rows, more, error } = useParquetRows(open);
  const lead = <ShowAs key={view} label="Shown as" value={view} onChange={show} options={VIEWS} focus={chose} />;

  if (view === "columns") {
    return (
      <ViewerFrame name={name} tools={lead} download={download} foot={<span>{plural(columns.length, "column")}</span>}>
        <FileFacts metadata={open.metadata} sizeBytes={open.file.byteLength} />
        <Columns columns={columns} />
      </ViewerFrame>
    );
  }
  if (error) {
    return (
      <ViewerFrame name={name} tools={lead} download={download}>
        <ViewerSays error title="The rows could not be read" details={error} actions={<><Button type="button" onClick={() => show("columns")}>See the columns</Button><Button type="button" variant="outline" onClick={onRetry}>Try again</Button></>}>
          The list of columns still works.
        </ViewerSays>
      </ViewerFrame>
    );
  }
  const all = more.most === more.total;
  return (
    <DataTable
      testId="parquet-rows"
      name={name}
      columns={names}
      rows={rows}
      more={more}
      lead={lead}
      download={download}
      searchLabel={all ? "Find in all rows" : `Find in the first ${sayCount(more.most!)} rows`}
    />
  );
}

const PACKED: Record<string, string> = { SNAPPY: "Snappy", GZIP: "Gzip", ZSTD: "Zstandard", BROTLI: "Brotli", LZ4: "LZ4", LZ4_RAW: "LZ4" };

function FileFacts({ metadata, sizeBytes }: { metadata: FileMetaData; sizeBytes: number }) {
  const codecs = codecsOf(metadata).filter((c) => c !== "UNCOMPRESSED").map((c) => PACKED[c] ?? c);
  return (
    <div data-testid="parquet-facts" className="p-4">
      <Facts>
        <Fact label="Rows">{sayCount(Number(metadata.num_rows))}</Fact>
        <Fact label="Stored in">{plural(metadata.row_groups.length, "row group")}</Fact>
        <Fact label="Size">{formatBytes(sizeBytes)}</Fact>
        <Fact label="Packed with">{codecs.join(", ") || "Nothing"}</Fact>
        <Fact label="Written by">{metadata.created_by ?? <span className="text-muted-foreground">The file does not say</span>}</Fact>
      </Facts>
    </div>
  );
}

function Columns({ columns }: { columns: ParquetColumn[] }) {
  return (
    <div data-testid="parquet-schema">
      <Table>
        <TableHeader>
          <TableRow className="border-t">
            <TableHead>Column</TableHead>
            <TableHead>Kind of value</TableHead>
            <TableHead>Can be empty</TableHead>
            <TableHead>Kind when used as a table</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {columns.map((c) => (
            <TableRow key={c.name}>
              <TableCell className="align-top whitespace-normal wrap-anywhere">{c.name}</TableCell>
              <TableCell className="align-top whitespace-normal">
                {c.kind}
                <div className="font-mono text-xs text-muted-foreground">{c.parquetType}</div>
              </TableCell>
              <TableCell className="align-top">{c.nullable ? "Yes" : "No"}</TableCell>
              <TableCell className="min-w-50 align-top whitespace-normal"><TableKind column={c} /></TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

/** A table keeps its column names in small letters, so another name is said. */
function TableKind({ column: { name, trinoType, refused } }: { column: ParquetColumn }) {
  if (!trinoType) return <>Cannot be used in a table<div className="text-xs text-muted-foreground wrap-anywhere">{refused}</div></>;
  const small = name.toLowerCase();
  return (
    <>
      <span className="font-mono text-code wrap-anywhere">{trinoType}</span>
      {small !== name && <div className="text-xs text-muted-foreground">Named {small}</div>}
    </>
  );
}

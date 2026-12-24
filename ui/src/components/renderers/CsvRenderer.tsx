import { useMemo, useState } from "react";
import { Download } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { ViewerEmpty, ViewerFrame } from "@/components/ui/viewer";
import { csvLines, csvTable, headerLine, titleNote } from "./csvTable";
import { DataTable } from "./DataTable";
import { HeaderCheck } from "./HeaderCheck";

interface Props {
  content: string;
  fileName?: string;
  /** A tab for text/tab-separated-values, which is otherwise the same file. */
  delimiter?: "," | "\t";
}

function save(content: string, type: string, name: string) {
  const url = URL.createObjectURL(new Blob([content], { type }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

/** A CSV or TSV file as its table. */
export function CsvRenderer({ content, fileName, delimiter = "," }: Props) {
  const [type, fallback] = delimiter === "\t" ? ["text/tab-separated-values", "data.tsv"] : ["text/csv", "data.csv"];
  const name = fileName || fallback;
  const lines = useMemo(() => csvLines(content, delimiter), [content, delimiter]);
  const [named, setNamed] = useState(true);
  const header = useMemo(() => headerLine(lines), [lines]);
  const table = useMemo(() => csvTable(lines, named && lines.length > 0 ? header : null), [lines, named, header]);
  if (lines.length === 0) return <ViewerFrame name={name}><ViewerEmpty /></ViewerFrame>;
  const titles = titleNote(table.titles, header);

  return (
    <DataTable
      name={name}
      columns={table.columns}
      rows={table.rows}
      options={<HeaderCheck row={header} on={named} onChange={setNamed} />}
      note={(titles || table.uneven) && <>
        {titles && <Note>{titles}</Note>}
        {table.uneven && <Note><span data-testid="csv-shape-notice">{table.uneven}</span></Note>}
      </>}
      download={
        <Button type="button" variant="outline" className="max-md:min-w-11" onClick={() => save(content, type, name)}>
          <Download aria-hidden />
          <span className="max-md:sr-only">Download</span>
        </Button>
      }
    />
  );
}

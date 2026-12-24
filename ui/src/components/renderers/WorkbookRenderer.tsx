import { useMemo, useState, type ReactNode } from "react";
import { Loading, Note } from "@/components/ui/say";
import { DownloadLink, FileNotLoaded, ViewerEmpty, ViewerFrame, ViewerSays } from "@/components/ui/viewer";
import { ViewerTabs } from "@/components/ui/viewer-tabs";
import { titleNote } from "./csvTable";
import { DataTable } from "./DataTable";
import { HeaderCheck } from "./HeaderCheck";
import { gridOf, refusalSentence, tabOrder, type SheetInfo, type SheetPage, type SheetRow } from "./workbook/sheets";
import { useSheetRows, useWorkbook } from "./workbook/useWorkbook";

interface WorkbookRendererProps {
  contentUrl: string;
  fileName?: string;
  sizeBytes?: number;
}

/**
 * An Excel workbook: its sheets as tabs under the table, as in Excel. The
 * browser never reads the workbook itself: the server does, by the access the
 * file already has, and sends values as Excel shows them.
 */
export function WorkbookRenderer({ contentUrl, fileName }: WorkbookRendererProps) {
  const [tries, setTries] = useState(0);
  const { sheets, firstPage, refusal, lost } = useWorkbook(contentUrl, tries);
  const [picked, setPicked] = useState<string | null>(null);
  const name = fileName || "Workbook";
  const download = <DownloadLink url={contentUrl} name={fileName} short />;
  const frame = (testId: string | undefined, children: ReactNode) => <ViewerFrame name={name} download={download} testId={testId}>{children}</ViewerFrame>;

  if (refusal) return frame("workbook-refusal", <ViewerSays error title="This workbook could not be read">{refusalSentence(refusal)}</ViewerSays>);
  if (lost) return frame(undefined, <FileNotLoaded details={lost} onRetry={() => setTries((n) => n + 1)} />);
  if (!sheets) return frame(undefined, <Loading label="Opening the workbook" className="px-4" />);

  const ordered = tabOrder(sheets);
  const sheet = ordered.find((s) => s.name === (picked ?? firstPage?.sheet)) ?? ordered[0];
  if (!sheet) return frame("workbook", <ViewerEmpty title="This workbook has no sheets">There is nothing in it to show.</ViewerEmpty>);
  const tabs = ordered.length > 1 && (
    <ViewerTabs
      key={sheet.name}
      label="Sheet"
      tabs={ordered.map((s) => ({ id: s.name, label: s.hidden ? `${s.name} (hidden)` : s.name }))}
      value={sheet.name}
      onChange={setPicked}
      focus={picked !== null}
    />
  );
  return (
    <SheetView
      key={sheet.name}
      name={name}
      contentUrl={contentUrl}
      sheet={sheet}
      first={firstPage?.sheet === sheet.name ? firstPage : null}
      alone={ordered.length === 1}
      tabs={tabs}
      download={download}
    />
  );
}

interface SheetViewProps {
  name: string;
  contentUrl: string;
  sheet: SheetInfo;
  /** The page the sheet list came with, when it is this sheet's first. */
  first: SheetPage | null;
  alone: boolean;
  tabs: ReactNode;
  download: ReactNode;
}

const titlesOver = (rows: SheetRow[], header: number) => rows.filter((r) => r.n < header).map((r) => r.cells.find((c) => c.trim() !== "") ?? "").filter(Boolean);

const cellsOf = (rows: SheetRow[], n: number) => rows.find((r) => r.n === n)?.cells ?? null;

/** One sheet as a table, with its header row as the server guessed it, which can be switched off. */
function SheetView({ name, contentUrl, sheet, first, alone, tabs, download }: SheetViewProps) {
  const { rows, unread, reading, error, need } = useSheetRows(contentUrl, sheet.name, first);
  const header = sheet.header_row;
  const [named, setNamed] = useState(header > 0);
  const grid = useMemo(() => rows && gridOf(sheet, rows, named ? cellsOf(rows, header) : null), [sheet, rows, named, header]);
  const frame = (children: ReactNode) => <ViewerFrame name={name} testId="workbook" tabs={tabs} download={download}>{children}</ViewerFrame>;

  if (sheet.rows === 0) {
    return frame(
      <ViewerEmpty title="This sheet is empty" testId="workbook-empty">
        {alone ? "It may hold only formatting, a chart or a picture, which are not shown here." : "The other sheets may have something in them."}
      </ViewerEmpty>,
    );
  }
  if (error) return frame(<ViewerSays error title="This sheet could not be read">{refusalSentence(error)}</ViewerSays>);
  if (!grid || !rows) return frame(<Loading label="Opening the sheet" className="px-4" />);

  const under = named ? header : 0;
  // Until the last part is read, the sheet's own last row is the best count there is.
  const total = unread ? Math.max(grid.rows.length + 1, sheet.rows - under) : grid.rows.length;
  return (
    <DataTable
      testId="workbook"
      name={name}
      columns={grid.columns}
      rows={grid.rows}
      numbers={grid.numbers}
      asShown
      more={{ total, need, reading }}
      searchLabel="Find in this sheet"
      tabs={tabs}
      download={download}
      options={header > 0 ? <HeaderCheck row={header} on={named} onChange={setNamed} /> : <span className="text-xs text-muted-foreground">No header row found</span>}
      note={sheetNotes(sheet.hidden, titleNote(titlesOver(rows, under), under))}
    />
  );
}

function sheetNotes(hidden: boolean, titles: string): ReactNode {
  if (!hidden && !titles) return null;
  return <>{hidden && <Note>This sheet is hidden in Excel.</Note>}{titles && <Note>{titles}</Note>}</>;
}

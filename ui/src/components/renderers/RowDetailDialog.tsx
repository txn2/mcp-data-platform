import { useEffect, useState } from "react";
import { ArrowDown, ArrowUp, Copy } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { CopyIcon } from "./CopyIcon";
import { extraOf, shownText, type ColumnKind, type Row } from "@/lib/fileRows";
import { useCopy } from "@/lib/useCopy";
import { plural, sayCount } from "@/lib/values";
import { cellText, detailText } from "./cellText";

/** A longer value starts with its first part. */
const LONG = 400;

/** The row as lines of name and value, which a spreadsheet and a text both take. */
function asLines(columns: string[], row: Row): string {
  const lines = columns.map((c) => `${c}\t${c in row ? cellText(row[c]) : ""}`);
  return [...lines, ...extraOf(row).map((v) => `Extra value\t${cellText(v)}`)].join("\n");
}

/** J and K go to the next and the previous row, as the arrows of a list do. */
function useKeys(onPrev?: () => void, onNext?: () => void) {
  useEffect(() => {
    const press = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || (e.target as HTMLElement | null)?.closest?.("input, textarea, select")) return;
      const go = e.key === "j" ? onNext : e.key === "k" ? onPrev : undefined;
      if (!go) return;
      e.preventDefault();
      go();
    };
    window.addEventListener("keydown", press);
    return () => window.removeEventListener("keydown", press);
  }, [onPrev, onNext]);
}

/**
 * One row of a table file, with every value in full. A value that is empty and
 * one that is not in the row are told apart: a table made from the file would
 * not treat them alike.
 */
export function RowDetailDialog({ columns, kinds, row, one = "row", number, at, total, onPrev, onNext, onClose }: {
  columns: string[];
  kinds: ColumnKind[];
  row: Row;
  one?: "row" | "record";
  /** The number it has in the file. */
  number: number;
  /** Its place among the rows that are shown. */
  at: number;
  total: number;
  onPrev?: () => void;
  onNext?: () => void;
  onClose: () => void;
}) {
  const { copied, copy, reset } = useCopy();
  useKeys(onPrev, onNext);
  const step = (go?: () => void) => () => { reset(); go?.(); };
  return (
    <Sheet
      open
      dirty={false}
      startAt="title"
      title={`${one === "row" ? "Row" : "Record"} ${sayCount(number)}`}
      onClose={onClose}
      footer={
        <div className="flex w-full flex-wrap items-center gap-2">
          <Button type="button" variant="outline" aria-label={`Previous ${one}`} disabled={!onPrev} onClick={step(onPrev)}><ArrowUp aria-hidden />Previous</Button>
          <Button type="button" variant="outline" aria-label={`Next ${one}`} disabled={!onNext} onClick={step(onNext)}><ArrowDown aria-hidden />Next</Button>
          <span className="text-muted-foreground tabular-nums">{sayCount(at)} of {sayCount(total)}</span>
          <Button type="button" variant="outline" className="ml-auto" done={copied === "yes" && "Copied"} onClick={() => copy(asLines(columns, row))}><Copy aria-hidden />Copy {one}</Button>
          {copied === "no" && <span role="status" className="basis-full text-muted-foreground">It could not be copied. Select the text to copy it yourself.</span>}
        </div>
      }
    >
      <dl key={number} data-testid="row-detail-fields" className="grid gap-x-4 gap-y-0.5 md:grid-cols-[minmax(6rem,12rem)_minmax(0,1fr)] md:gap-y-2">
        {columns.map((c, i) => <Field key={c} name={c} has={c in row} value={row[c]} kind={kinds[i]!} />)}
        {extraOf(row).map((v, i) => <Field key={`extra-${i}`} name="Extra value" has value={v} />)}
      </dl>
    </Sheet>
  );
}

function Field({ name, has, value, kind }: { name: string; has: boolean; value: unknown; kind?: ColumnKind }) {
  const [whole, setWhole] = useState(false);
  const full = detailText(value);
  const text = kind && typeof value !== "object" ? shownText(value, kind) : full;
  const long = text.length > LONG;
  return (
    <>
      <dt className="min-w-0 text-muted-foreground wrap-anywhere max-md:mt-2">{name}</dt>
      <dd className="min-w-0 wrap-anywhere whitespace-pre-wrap">
        {text === "" ? <span className="text-muted-foreground">{has ? "empty" : "missing"}</span> : long && !whole ? `${text.slice(0, LONG)}…` : text}
        {text.length > 60 && <CopyIcon text={full} what={name} />}
        {long && !whole && <div><Button type="button" variant="link" className="px-0" onClick={() => setWhole(true)}>Show all {plural(text.length, "character")}</Button></div>}
      </dd>
    </>
  );
}

import { dayHeading, hourOf } from "@/lib/discussion";
import { sayMomentInFull } from "@/lib/values";
import type { ListColumn } from "./list-columns";
import type { ListRow } from "./list-rows";

// A list of what happened: its rows stand under their day while it is in the
// order of time, and each then says only its hour.

function sayMoment(at: Date, now: Date) {
  const year = at.getFullYear() === now.getFullYear() ? undefined : ("numeric" as const);
  return `${at.toLocaleDateString("en-US", { month: "short", day: "numeric", year })}, ${hourOf(at, now)}`;
}

function Moment({ at, underDay }: { at: string; underDay: boolean }) {
  const [moment, now] = [new Date(at), new Date()];
  return <time dateTime={at} title={sayMomentInFull(moment)}>{underDay ? hourOf(moment, now) : sayMoment(moment, now)}</time>;
}

/** When each row happened. A list with this column stands in days. */
export const dayColumn = <R,>(id: string, label: string, at: (row: R) => string): ListColumn<R> => ({
  id, label, at, order: "time", width: 92, text: (row) => sayMoment(new Date(at(row)), new Date()),
});

/** The columns and rows of a list in the order it has now. */
export function inDays<R>(columns: ListColumn<R>[], rowOf: (row: R) => ListRow, sortedBy: string | undefined): { columns: ListColumn<R>[]; rowOf: (row: R) => ListRow } {
  const when = columns.find((c) => c.at);
  if (!when?.at) return { columns, rowOf };
  const { at, id } = when;
  const underDay = id === sortedBy;
  const moment = (row: R) => <Moment at={at(row)} underDay={underDay} />;
  return {
    // The day needs more room than the hour alone.
    columns: columns.map((c) => (c === when ? { ...c, cell: moment, width: underDay ? c.width : 150 } : c)),
    rowOf: (row) => {
      const said = rowOf(row);
      const day = dayHeading(new Date(at(row)), new Date());
      return { ...said, line: [...said.line, moment(row)], group: underDay ? { id: day, title: day } : said.group };
    },
  };
}

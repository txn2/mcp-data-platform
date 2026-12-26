import type { ScratchDetail } from "@/api/tables/scratch";
import { SectionCard } from "@/components/patterns/SectionCard";
import { CopyLine } from "@/components/ui/code";
import { sayType } from "../words";

const ALL_TEXT = "All columns are text. Convert numbers and dates in your query before you add or compare them.";

/** What to know about the columns before writing a query. */
function advice(t: ScratchDetail): string {
  if (t.source.kind === "webhook") return "New events are available shortly after they arrive. Event data is in the column “payload”. Times are in UTC.";
  if (t.declared_columns.length === 0) return "Column information is not available yet.";
  if (t.declared_columns.every((c) => sayType(c.type) === "Text")) return ALL_TEXT;
  if (t.format === "jsonl") return "Numbers and true/false values keep their types. Dates are text: convert them before you compare them.";
  return t.format === "parquet" ? "Column types come from the file." : "Column types were set manually.";
}

/** A query to start with. */
export function QueryCard({ table: t }: { table: ScratchDetail }) {
  if (!t.sql) return null;
  return (
    <SectionCard title="Query this table">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <p>{advice(t)}</p>
        <CopyLine title="Example query" text={t.sql} />
      </div>
    </SectionCard>
  );
}

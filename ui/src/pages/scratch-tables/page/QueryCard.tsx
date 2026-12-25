import type { ScratchDetail } from "@/api/tables/scratch";
import { SectionCard } from "@/components/patterns/SectionCard";
import { CopyLine } from "@/components/ui/code";
import { sayType } from "../words";

const ALL_TEXT = "Every column is text. In a query, convert numbers and dates before you add them up or compare them.";

/** What to know about the columns before writing a query. */
function advice(t: ScratchDetail): string {
  if (t.source.kind === "webhook") return "New events can be queried shortly after they arrive. The values of an event are in the column “payload”. Times are in UTC.";
  if (t.declared_columns.length === 0) return "The columns of this table are not known yet.";
  if (t.declared_columns.every((c) => sayType(c.type) === "Text")) return ALL_TEXT;
  if (t.format === "jsonl") return "Numbers and yes or no have their types. A date is text: convert it before you compare it.";
  return t.format === "parquet" ? "Columns have the types that the file gives them." : "Columns have the types that were chosen for them.";
}

/** A query to start with. */
export function QueryCard({ table: t }: { table: ScratchDetail }) {
  if (!t.sql) return null;
  return (
    <SectionCard title="Ask a question of it">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <p>{advice(t)}</p>
        <CopyLine title="A query to start with" text={t.sql} />
      </div>
    </SectionCard>
  );
}

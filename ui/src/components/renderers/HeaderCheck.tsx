import { CheckField } from "@/components/ui/choice-field";

/** Whether a row of the file names its columns. Off, it is a row like the others. */
export function HeaderCheck({ row, on, onChange }: { row: number; on: boolean; onChange: (on: boolean) => void }) {
  return <CheckField className="shrink-0 [&_.font-semibold]:font-normal" label={row === 1 ? "First row is the header" : `Row ${row} is the header`} value={on} onChange={onChange} />;
}

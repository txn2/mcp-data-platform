import { TilesField } from "@/components/ui/choice-field";
import type { PictureSize } from "../sizes";

const COLUMNS: { value: PictureSize; label: string; n: number; high: number }[] = [
  { value: "large", label: "Large", n: 1, high: 20 },
  { value: "medium", label: "Medium", n: 2, high: 16 },
  { value: "small", label: "Small", n: 4, high: 10 },
  { value: "none", label: "None", n: 0, high: 0 },
];

/** Pictures of this size, with their names under them. */
function Drawing({ n, high }: { n: number; high: number }) {
  const wide = n ? (52 - (n - 1) * 3) / n : 0;
  return (
    <svg viewBox="0 0 64 36" width="64" height="36" fill="currentColor">
      {n === 0
        ? [6, 15, 24].map((y) => <rect key={y} x="6" y={y} width="52" height="4" rx="1" />)
        : Array.from({ length: n }, (_, i) => <g key={i}><rect x={6 + i * (wide + 3)} y="4" width={wide} height={high} rx="2" /><rect x={6 + i * (wide + 3)} y={high + 7} width={wide * 0.7} height="3" rx="1" /></g>)}
    </svg>
  );
}

export function SizeChoice({ value, onChange }: { value: PictureSize; onChange: (size: PictureSize) => void }) {
  return (
    <TilesField
      label="Size of the pictures"
      help="Readers see this size first. Each reader can choose another size."
      value={value}
      onChange={onChange}
      options={COLUMNS.map((c) => ({ value: c.value, label: c.label, drawing: <Drawing n={c.n} high={c.high} /> }))}
    />
  );
}

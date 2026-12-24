import { FigureCard } from "@/components/ui/figure";
import type { Change } from "@/lib/chart";

export interface MetricTileProps {
  label: string;
  value: string;
  /** @deprecated A line without a scale says less than the change in words. */
  spark?: number[];
  /** How the newer half of the time differs from the older, 0.12 for 12% more. */
  delta?: number;
  /** Which way is good news. */
  goodDirection?: "up" | "down" | "neutral";
  /** @deprecated A number has no color of its own. */
  accent?: string;
  /** @deprecated Every figure has the same weight. */
  emphasize?: boolean;
  /** One line under the value saying what it counts. */
  detail?: string;
}

function changeOf(delta: number, good: MetricTileProps["goodDirection"]): Change {
  const percent = Math.round(Math.abs(delta) * 100);
  if (percent === 0) return { text: "The same as in the first half" };
  const direction = delta > 0 ? "up" : "down";
  const tone = good === "neutral" || !good ? undefined : direction === good ? "ok" : "bad";
  return { text: `${percent > 999 ? "much" : `${percent}%`} ${delta > 0 ? "more" : "less"} than in the first half`, direction, tone };
}

/** A figure whose number is already written and whose change is already known. */
export function MetricTile({ label, value, delta, goodDirection, detail }: MetricTileProps) {
  const known = delta !== undefined && Number.isFinite(delta);
  return <FigureCard label={label} shown={value} of={detail} change={known ? changeOf(delta, goodDirection) : undefined} />;
}

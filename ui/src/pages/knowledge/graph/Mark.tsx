import { useResolvedDark } from "@/stores/theme";
import { FAMILIES, markOf, outline } from "./kinds";

/** The sign of a type, as it is in the drawing. */
export function Mark({ kind }: { kind: string }) {
  const { family, shape, full } = markOf(kind);
  const color = FAMILIES[useResolvedDark() ? "dark" : "light"][family]!;
  return <svg aria-hidden viewBox="0 0 14 14" className="size-3.5 shrink-0"><path d={outline(shape, 7, 7, 4.6)} fill={full ? color : "none"} stroke={color} strokeWidth={1.4} /></svg>;
}

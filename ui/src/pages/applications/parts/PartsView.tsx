import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import type { AppPage } from "../page/asks";
import { pageOf } from "../words";

/** The parts as a list, or drawn with what links them. */
export function PartsView({ id, go, view }: Pick<AppPage, "id" | "go"> & { view: "parts" | "diagram" }) {
  return <SegmentedControl label="Show parts as" value={view} onChange={(next) => go(pageOf(id, next))} options={[{ value: "parts", label: "List", text: "List" }, { value: "diagram", label: "Diagram", text: "Diagram" }]} />;
}

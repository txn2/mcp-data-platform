import { ItemLink } from "@/components/ui/values";
import type { One } from "../page/useOne";
import { linkTo, toAutomation } from "../routes";

/** The way from a failure to the line of the code it is about. */
export function ToLine({ one: { id, base, go }, line }: { one: Pick<One, "id" | "base" | "go">; line: number }) {
  const to = `${toAutomation(id, "source", base)}?line=${line}`;
  return <p><ItemLink name={`Line ${line} of the code`} href={linkTo(to)} onOpen={() => go(to)} /></p>;
}

import { useNames } from "@/api/portal/hooks/names";
import { AUTOMATIONS, type TimelineOffered } from "@/api/portal/hooks/projectTimeline";
import { useMe } from "../work/usePeople";
import { kindOf, type TimeLook } from "./timeWords";

export interface ToolsProps {
  project: string;
  look: TimeLook;
  view: "time" | "log";
  phone: boolean;
  /** The time shown, once it is known where it starts. */
  span: { from: Date; to: Date } | null;
  offered?: TimelineOffered;
  hasSubs: boolean;
  onLook: (more: Partial<TimeLook>) => void;
  /** Goes back out after looking closer. */
  onOut?: () => void;
}

const orMore = (all: string[]) => (all.length > 2 ? `${all.slice(0, 2).join(" or ")} and ${all.length - 2} more` : all.join(" or "));

/** "Work: closed" for a kind of change. */
export const sayWhat = (value: string, offered?: TimelineOffered) => `${kindOf(value.split(":")[0]!).label}: ${offered?.what.find((w) => w.value === value)?.label ?? value.split(":")[1] ?? ""}`;

export function useSaidLook(look: TimeLook, offered: TimelineOffered | undefined, phone: boolean): { id: string; label: string; off: Partial<TimeLook> }[] {
  const me = useMe();
  const names = useNames(look.who.filter((w) => w !== AUTOMATIONS));
  const nameOf = (w: string) => (w === AUTOMATIONS ? "an automation" : w.toLowerCase() === me ? "you" : (names[w.toLowerCase()] ?? w));
  return [
    look.kinds.length > 0 && { id: "kinds", label: orMore(look.kinds.map((k) => kindOf(k).label)), off: { kinds: [] } },
    look.what.length > 0 && { id: "what", label: orMore(look.what.map((w) => sayWhat(w, offered))), off: { what: [] } },
    look.who.length > 0 && { id: "who", label: `By ${orMore(look.who.map(nameOf))}`, off: { who: [] } },
    look.wrong && { id: "wrong", label: "Failed or rolled back", off: { wrong: false } },
    look.sub && phone && { id: "sub", label: "Including sub-projects", off: { sub: false } },
  ].filter((x) => x !== false);
}

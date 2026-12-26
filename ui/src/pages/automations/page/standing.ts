import type { ListedAutomation } from "@/api/automations/types";
import type { One } from "./useOne";

/** Why nobody can start it now, for the button that would. */
export function cannotStart({ state, cannot_run }: Pick<ListedAutomation, "state" | "cannot_run">): string | undefined {
  if (state === "off") return "The automation is turned off";
  if (state === "outdated") return "The automation is outdated and does not run any more";
  return cannot_run;
}

/** Whether a run asks for values. What is filled in from the sign-in of a person is not asked. */
export const asksValues = ({ full }: Pick<One, "full">): boolean => (full.contract.params ?? []).some((p) => !p.bind);

/** Whom a reader can ask to change something. */
export const whomToAsk = ({ row, nameOf }: Pick<One, "row" | "nameOf">): string => `Ask ${row.owner ? `${nameOf(row.owner)} or an administrator` : "an administrator"}.`;

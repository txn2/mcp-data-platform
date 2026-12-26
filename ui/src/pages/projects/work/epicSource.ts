import { Layers } from "lucide-react";

import type { Epic } from "@/api/portal/hooks/work";
import type { PickItem, PickSource } from "@/lib/picker";
import { isShut, orderEpics, sayDay } from "./workWords";

const whenOf = (e: Epic) => {
  if (e.perpetual) return "Ongoing";
  return e.due ? `Due ${sayDay(e.due)}` : "No due date";
};

const stateWord = (e: Epic) => (e.status === "archived" ? "Archived" : "Closed");

export const epicItem = (e: Epic, reason?: string): PickItem => ({ id: e.id, name: e.title, detail: isShut(e) ? stateWord(e) : whenOf(e), words: e.reference, icon: Layers, reason });

/** Epics to choose from, open ones first. With `adding`, a closed one says why it takes no more work. */
export function epicSource(epics: Epic[], { adding = false, except, loading = false }: { adding?: boolean; except?: string; loading?: boolean } = {}): PickSource {
  const reason = (e: Epic) => {
    if (e.id === except) return "Current epic";
    return adding && isShut(e) ? `${stateWord(e)}. Reopen it to add work items` : undefined;
  };
  return { word: ["epic", "epics"], placeholder: "Search epics", items: orderEpics(epics, "due").map((e) => epicItem(e, reason(e))), loading };
}

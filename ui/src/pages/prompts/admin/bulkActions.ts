import { Eye, EyeOff, Folder, User, Users } from "lucide-react";

import type { PromptRow } from "@/api/prompts/types";
import type { Action } from "@/components/ui/action-menu";
import { subject } from "../parts/words";
import type { Sheet } from "./row";
import type { Change } from "./useBulk";

const turned = (on: boolean, rows: PromptRow[]): Change => ({
  action: on ? "on" : "off", rows, did: `turned ${on ? "on" : "off"}`,
  said: (done) => (on ? `${subject(done)} can be run again` : `${subject(done)} ${done.length === 1 ? "is" : "are"} turned off. Nobody can run ${done.length === 1 ? "it" : "them"} now.`),
});

/** What several prompts can be done to at once. */
export function bulkActions(picked: PromptRow[], onSheet: (what: Sheet) => void, onNow: (change: Change) => void): Action[][] {
  const some = picked.length > 0;
  return [
    [
      { id: "owner", label: "Change the owner…", icon: User, onSelect: () => onSheet("owner") },
      { id: "people", label: "Change who can use them…", icon: Users, onSelect: () => onSheet("people") },
      { id: "off", label: "Turn off", icon: EyeOff, reason: some && picked.every((p) => !p.enabled) ? "They are off already" : undefined, onSelect: () => onNow(turned(false, picked)) },
    ],
    [
      { id: "on", label: "Turn on", icon: Eye, reason: some && picked.every((p) => p.enabled) ? "They are on already" : undefined, onSelect: () => onNow(turned(true, picked)) },
      { id: "move", label: "Move to a collection…", icon: Folder, onSelect: () => onSheet("move") },
    ],
  ];
}

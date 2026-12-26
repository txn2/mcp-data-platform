import { Eye, EyeOff, Folder, User, Users } from "lucide-react";

import type { PromptRow } from "@/api/prompts/types";
import type { Action } from "@/components/ui/action-menu";
import { subject } from "../parts/words";
import type { Sheet } from "./row";
import type { Change } from "./useBulk";

const turned = (on: boolean, rows: PromptRow[]): Change => ({
  action: on ? "on" : "off", rows, did: `turned ${on ? "on" : "off"}`,
  said: (done) => (on ? `${subject(done)} turned on` : `${subject(done)} turned off`),
});

/** What several prompts can be done to at once. */
export function bulkActions(picked: PromptRow[], onSheet: (what: Sheet) => void, onNow: (change: Change) => void): Action[][] {
  const some = picked.length > 0;
  return [
    [
      { id: "owner", label: "Change owner…", icon: User, onSelect: () => onSheet("owner") },
      { id: "people", label: "Change availability…", icon: Users, onSelect: () => onSheet("people") },
      { id: "off", label: "Turn off", icon: EyeOff, reason: some && picked.every((p) => !p.enabled) ? "Already turned off" : undefined, onSelect: () => onNow(turned(false, picked)) },
    ],
    [
      { id: "on", label: "Turn on", icon: Eye, reason: some && picked.every((p) => p.enabled) ? "Already turned on" : undefined, onSelect: () => onNow(turned(true, picked)) },
      { id: "move", label: "Move to collection…", icon: Folder, onSelect: () => onSheet("move") },
    ],
  ];
}

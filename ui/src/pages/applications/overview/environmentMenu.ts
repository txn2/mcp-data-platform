import { LogIn, LogOut, RefreshCw, RotateCcw, SlidersHorizontal, Trash2, Users } from "lucide-react";

import type { EnvironmentFacts } from "@/api/applications/environments";
import type { Environment } from "@/api/applications/types";
import type { Action } from "@/components/ui/action-menu";
import { lastOf, type AppPage } from "../page/asks";

/** It runs the release already, and a site or a migration of it can still be missing. */
function againOf(facts: EnvironmentFacts | undefined, release: number, ask: AppPage["ask"]): Action[] {
  if (!facts?.same || !facts.before) return [];
  const from = facts.before;
  return [{ id: "again", label: `Promote release ${release} again…`, hint: "Finishes the last promotion", icon: RefreshCw, reason: facts.waiting ? "A release or rollback is waiting for approval." : undefined, onSelect: () => ask({ is: "promote", from }) }];
}

/** What can be done with an environment, for whom it is. */
export function menuOf({ detail, admin, mayEdit, ask }: AppPage, { name, release }: Environment, service: boolean, signedIn: number, facts?: EnvironmentFacts): { groups: Action[][]; destructive: Action[] } {
  const last = lastOf(detail).name === name;
  const settings: Action[] = [
    { id: "settings", label: "Settings…", icon: SlidersHorizontal, onSelect: () => ask({ is: "settings", environment: name }) },
    { id: "rollback", label: "Roll back…", icon: RotateCcw, reason: release > 1 ? undefined : "There is no earlier release.", onSelect: () => ask({ is: "rollback", environment: name }) },
  ];
  const people: Action[] = [
    { id: "sign-in", label: service ? "Change sign-in…" : "Use another sign-in service…", hint: "For people without a portal account", icon: LogIn, onSelect: () => ask({ is: "sign-in", environment: name }) },
    ...(service ? [{ id: "people", label: `Signed-in people ${signedIn}`, icon: Users, onSelect: () => ask({ is: "people", environment: name }) }] : []),
  ];
  const remove: Action[] = [{ id: "remove", label: "Remove…", icon: Trash2, reason: last ? "The last environment cannot be removed." : undefined, onSelect: () => ask({ is: "remove-environment", environment: name }) }];
  return {
    groups: [admin ? [...settings, ...againOf(facts, release, ask)] : [], mayEdit ? people : []],
    destructive: [
      ...(mayEdit && service ? [{ id: "no-sign-in", label: "Remove the sign-in service…", icon: LogOut, onSelect: () => ask({ is: "no-sign-in", environment: name }) }] : []),
      ...(admin ? remove : []),
    ],
  };
}


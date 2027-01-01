import { LogIn, LogOut, RefreshCw, RotateCcw, Send, SlidersHorizontal, Trash2, Users } from "lucide-react";

import type { EnvironmentFacts } from "@/api/applications/environments";
import type { Environment } from "@/api/applications/types";
import type { Action } from "@/components/ui/action-menu";
import { asksToPromote, lastOf, mayMove, type AppPage } from "../page/asks";

/** It runs the release already, and a site or a migration of it can still be missing. */
function againOf(facts: EnvironmentFacts | undefined, release: number, ask: AppPage["ask"]): Action[] {
  if (!facts?.same || !facts.before) return [];
  const from = facts.before;
  return [{ id: "again", label: `Promote release ${release} again…`, hint: "Finishes the last promotion", icon: RefreshCw, reason: facts.waiting ? "A release or rollback is waiting for approval." : undefined, onSelect: () => ask({ is: "promote", from }) }];
}

/** The owner has an approval for one release, and a newer one came since. */
function newerOf({ detail, ask, ...who }: AppPage, name: string, facts: EnvironmentFacts | undefined): Action[] {
  const { approved, promote, before, waiting } = facts ?? {};
  if (!asksToPromote({ detail, ...who }, name) || !approved || !before || !promote || promote === approved.release) return [];
  return [{ id: "newer", label: `Ask to promote release ${promote}…`, icon: Send, reason: waiting ? "This promotion is waiting for approval." : undefined, onSelect: () => ask({ is: "promote", from: before, release: promote }) }];
}

/** What changes the release it runs. */
function movesOf(page: AppPage, { name, release }: Environment, facts: EnvironmentFacts | undefined): Action[] {
  const back: Action = { id: "rollback", label: "Roll back…", icon: RotateCcw, reason: release > 1 ? undefined : "There is no earlier release.", onSelect: () => page.ask({ is: "rollback", environment: name }) };
  return [...(mayMove(page, name) ? [back] : []), ...(page.admin ? againOf(facts, release, page.ask) : newerOf(page, name, facts))];
}

/** What can be done with an environment, for whom it is. */
export function menuOf(page: AppPage, environment: Environment, service: boolean, signedIn: number, facts?: EnvironmentFacts): { groups: Action[][]; destructive: Action[] } {
  const { detail, admin, mayEdit, ask } = page;
  const { name } = environment;
  const last = lastOf(detail).name === name;
  const settings: Action[] = [{ id: "settings", label: "Settings…", icon: SlidersHorizontal, onSelect: () => ask({ is: "settings", environment: name }) }];
  const people: Action[] = [
    { id: "sign-in", label: service ? "Change sign-in…" : "Use another sign-in service…", hint: "For people without a portal account", icon: LogIn, onSelect: () => ask({ is: "sign-in", environment: name }) },
    ...(service ? [{ id: "people", label: `Signed-in people ${signedIn}`, icon: Users, onSelect: () => ask({ is: "people", environment: name }) }] : []),
  ];
  const remove: Action[] = [{ id: "remove", label: "Remove…", icon: Trash2, reason: last ? "The last environment cannot be removed." : undefined, onSelect: () => ask({ is: "remove-environment", environment: name }) }];
  return {
    groups: [[...(admin ? settings : []), ...movesOf(page, environment, facts)], mayEdit ? people : []],
    destructive: [
      ...(mayEdit && service ? [{ id: "no-sign-in", label: "Remove the sign-in service…", icon: LogOut, onSelect: () => ask({ is: "no-sign-in", environment: name }) }] : []),
      ...(admin ? remove : []),
    ],
  };
}


import { useEffect, useRef } from "react";

import type { useAutomations } from "@/api/automations/list";
import type { AutomationState, HandlerType } from "@/api/automations/types";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import type { ListFilter } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { Note } from "@/components/ui/say";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { sayCount } from "@/lib/values";
import { MAY_NOT_WRITE } from "../parts/useMayWrite";
import { HANDLER, quoted } from "../words";
import { STATES } from "./listWords";

// Which automations the list shows, and how it can be narrowed.

export type Show = "yours" | "all" | "attention";
const LAST = "automations-show";

export const READY: ListView[] = [
  { id: "failed", name: "Failed last time", look: { ...EMPTY_LIST, filters: { state: ["failed", "cannot_run"] } } },
  { id: "next", name: "Next to run", look: { ...EMPTY_LIST, sort: { key: "next_run", dir: "asc" } } },
];

/** Whose automations are shown, and the library they are behind on, stand in the address and are no filter in the bar. */
export function useShow(state: ListState, onState: (s: ListState) => void) {
  const { show, behind_on: behind, ...filters } = state.filters;
  const now = (show?.[0] ?? "all") as Show;
  const kept = (next: ListState, s: Show, library = behind): ListState => ({ ...next, filters: { ...next.filters, show: s === "all" ? [] : [s], behind_on: library ?? [] } });
  return {
    now,
    library: behind?.[0],
    shown: { ...state, filters },
    onShown: (next: ListState) => onState(kept(next, now)),
    onShow: (s: Show) => {
      if (s !== "attention") localStorage.setItem(LAST, s);
      onState(kept({ ...state, filters, page: 1 }, s, []));
    },
  };
}

/** The list opens as it was left: with the reader's own automations, or with all. */
export function useLastChoice(currentPath: string, onState: (s: ListState) => void) {
  const waits = useRef(!/[?#]./.test(currentPath) && localStorage.getItem(LAST) === "yours");
  useEffect(() => {
    if (!waits.current) return;
    waits.current = false;
    onState({ ...EMPTY_LIST, filters: { show: ["yours"] } });
  }, [onState]);
}

/** `read` is for a person who may not write automations. */
const EMPTY: Record<Show, { title: string; text: string; read?: string }> = {
  all: { title: "No automations yet", text: "Create the first one, start from a template, or ask your AI assistant to write one.", read: "The automations of this portal appear here." },
  yours: { title: "You have no automations yet", text: "Create an automation for a report or an export that you make regularly. You can also ask your AI assistant to write it.", read: MAY_NOT_WRITE },
  attention: { title: "No automation needs attention", text: "The last run of each automation is done, or someone has looked at the failure." },
};

/** What an empty list says, and the way out of it. */
export function emptyOf(now: Show, library: string | undefined, writer: boolean, onAll: () => void) {
  const { title, text, read }: (typeof EMPTY)[Show] = library
    ? { title: "Every automation uses the newest version", text: `All automations that use ${quoted(library)} have its newest version.` }
    : EMPTY[now];
  const narrowed = now !== "all" || library !== undefined;
  return { emptyTitle: title, empty: <>{writer ? text : read ?? text}{narrowed && <span className="mt-2 block"><Button type="button" variant="link" className="px-0" onClick={onAll}>Show all automations</Button></span>}</> };
}

export function OnlyBehind({ library, onAll }: { library: string; onAll: () => void }) {
  return (
    <Note>
      <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span>Automations that use an older version of the library <b>{quoted(library)}</b></span>
        <Button type="button" variant="link" className="px-0" onClick={onAll}>Show all automations</Button>
      </span>
    </Note>
  );
}

export function ShowSwitch({ now, all, count, onShow }: { now: Show; all: number; count: (v: string) => number; onShow: (s: Show) => void }) {
  return (
    <SegmentedControl
      label="Show"
      value={now}
      onChange={onShow}
      options={[
        { value: "yours", label: "Yours", text: `Yours ${sayCount(count("yours"))}` },
        { value: "all", label: "All", text: `All ${sayCount(all)}` },
        { value: "attention", label: "Automations that cannot run, or that failed and were not looked at", text: `Need attention ${sayCount(count("attention"))}` },
      ]}
    />
  );
}

const startedBy = (v: string) => (v === "none" ? "Only by hand" : v === "library" ? "Not started: library" : HANDLER[v as HandlerType]?.name);
export const noProject = (v: string) => (v === "none" ? "In no project" : undefined);

export function filtersOf({ choices }: ReturnType<typeof useAutomations>): ListFilter[] {
  return [
    { id: "started_by", label: "Started by", options: choices("started_by", startedBy).map((o) => ({ ...o, help: HANDLER[o.value as HandlerType]?.help })) },
    { id: "owner", label: "Owner", options: choices("owner") },
    { id: "state", label: "Status", options: choices("state", (v) => STATES[v as AutomationState]).filter((o) => o.count !== 0) },
    { id: "project", label: "Project", options: choices("project", noProject) },
    { id: "category", label: "Category", options: choices("category") },
    { id: "tag", label: "Tag", options: choices("tag") },
  ];
}

import { useRef, useState } from "react";
import { Eye, FolderPlus, Pause, Play, Plus, Workflow } from "lucide-react";

import { useStars } from "@/api/portal/hooks/library";
import { useAutomations } from "@/api/automations/list";
import type { ListedAutomation } from "@/api/automations/types";
import { useListViews } from "@/api/portal/hooks/listViews";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import { Note } from "@/components/ui/say";
import { toast } from "@/lib/toast";
import { useListAddress } from "@/lib/useListAddress";
import { AutomationsFrame } from "../parts/AutomationsFrame";
import { useAttributes } from "../parts/useAttributes";
import { useSwitchSchedules } from "../parts/useDoing";
import { useMayWrite } from "../parts/useMayWrite";
import { useYou } from "../parts/useYou";
import { baseOf, HOME } from "../routes";
import type { Navigate } from "../words";
import { Over, type Doing } from "./Doing";
import { columnsOf, rowOf } from "./rowOf";
import { emptyOf, filtersOf, OnlyBehind, READY, ShowSwitch, useLastChoice, useShow } from "./show";

/** The chosen rows, also those of other pages, which the page has seen. */
function useChosen(rows: ListedAutomation[]) {
  const [ids, setIds] = useState<Set<string>>(new Set());
  const seen = useRef(new Map<string, ListedAutomation>());
  rows.forEach((a) => seen.current.set(a.id, a));
  return { ids, setIds, chosen: () => [...ids].flatMap((id) => seen.current.get(id) ?? []) };
}

const failures = (list: ListedAutomation[]) => list.filter((a) => a.failed_run_id && !a.last_run?.looked_at);

/** What can be done with the chosen rows. */
function useSelection(rows: ListedAutomation[], onDo: (doing: Doing) => void) {
  const { ids, setIds, chosen } = useChosen(rows);
  const turn = useSwitchSchedules();
  const look = () => {
    const found = failures(chosen());
    if (found.length === 0) toast({ text: "None of the selected automations failed last time." });
    else onDo({ kind: "look", list: found });
  };
  return {
    ids,
    onChange: setIds,
    max: 500,
    actions: [
      [
        { id: "pause", label: "Pause schedules", icon: Pause, onSelect: () => turn(chosen(), false) },
        { id: "resume", label: "Resume schedules", icon: Play, onSelect: () => turn(chosen(), true) },
        { id: "look", label: "Mark failures as looked at…", icon: Eye, onSelect: look },
      ],
      [{ id: "project", label: "Add to a project…", icon: FolderPlus, onSelect: () => onDo({ kind: "project", list: chosen() }) }],
    ],
  };
}

/** Every automation the reader can see: what starts it, and whether it works (#3399). */
export function AutomationsPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const base = baseOf(currentPath);
  const [state, onState] = useListAddress(currentPath, onNavigate);
  useLastChoice(currentPath, onState);
  const attributes = useAttributes(currentPath, onNavigate);
  const list = useAutomations(state, attributes.terms);
  const views = useListViews("automations", READY);
  const { now, library, shown, onShown, onShow } = useShow(state, onState);
  const [doing, setDoing] = useState<Doing>(null);
  const selection = useSelection(list.rows, setDoing);
  const turn = useSwitchSchedules();
  const stars = useStars("automation", base === HOME);
  const writer = useMayWrite();
  const nameOf = useYou(list.nameOf);
  const count = (v: string) => list.query.data?.filters.show?.find((s) => s.value === v)?.count ?? 0;
  const all = list.query.data?.all ?? 0;
  const onAll = () => onShow("all");

  return (
    <AutomationsFrame at="list" currentPath={currentPath} onNavigate={onNavigate}>
      <ListPage
        {...list}
        all={now === "all" ? all : count(now)}
        title="Automations"
        within="bar"
        nouns={["automation", "automations"]}
        icon={Workflow}
        state={shown}
        onState={onShown}
        startSort={{ key: "name", dir: "asc" }}
        columns={columnsOf(nameOf)}
        rowOf={(a) => rowOf(a, {
          base,
          nameOf,
          stars,
          go: onNavigate,
          run: (one) => setDoing({ kind: "run", a: one }),
          look: (one) => setDoing({ kind: "look", list: [one] }),
          project: (one) => setDoing({ kind: "project", list: [one] }),
          turn: (one, on) => turn([one], on),
        })}
        wraps
        searchLabel="Search automations"
        views={views}
        parts={
          <>
            {library !== undefined && <OnlyBehind library={library} onAll={onAll} />}
            {library === undefined && all > 0 && <ShowSwitch now={now} all={all} count={count} onShow={onShow} />}
          </>
        }
        filters={filtersOf(list)}
        tools={attributes.tools(list.total)}
        narrowedBy={attributes.narrowedBy}
        notes={<>{attributes.chips}{list.query.data?.project_gone && <Note>The project in this link no longer exists, or you cannot open it.</Note>}</>}
        action={writer && <Button type="button" onClick={() => setDoing({ kind: "new" })}><Plus aria-hidden />New automation</Button>}
        selection={selection}
        {...emptyOf(now, library, writer, onAll)}
      />
      <Over doing={doing} base={base} onClose={() => setDoing(null)} onNavigate={onNavigate} />
    </AutomationsFrame>
  );
}

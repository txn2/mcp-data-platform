import { Ban, Play, Zap } from "lucide-react";

import { useHandlers } from "@/api/automations/handlers";
import { useListViews } from "@/api/portal/hooks/listViews";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { EMPTY_LIST } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { sayCount } from "@/lib/values";
import { SectionTabs } from "../parts/SectionTabs";
import { Segments } from "../parts/Segments";
import { useChosen } from "../parts/useChosen";
import { useOnOff } from "../parts/useOnOff";
import { useSegment } from "../parts/useSegment";
import { useYou } from "../parts/useYou";
import { ADMIN } from "../routes";
import type { Navigate } from "../words";
import { columnsOf, filtersOf, rowOf, switchable } from "./rowOf";

const READY: ListView[] = [
  { id: "calls", name: "On connections", look: { ...EMPTY_LIST, filters: { type: ["policy", "transform", "watch"] } } },
  { id: "outside", name: "Used from outside", look: { ...EMPTY_LIST, filters: { type: ["endpoint", "form", "webhook"] } } },
];

const EMPTY = {
  all: { title: "No automation has a handler yet", text: "Automations start only when a person or an assistant runs them. You add a handler on the page of an automation." },
  attention: { title: "All handlers work", text: "Each handler that is on can start its automation." },
  off: { title: "No handler is off", text: "" },
};

/** Everything that starts automations by itself, for administrators (#3402). */
export function HandlersPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const segment = useSegment<"attention" | "off">(state, onState);
  const list = useHandlers(state);
  const views = useListViews("handlers", READY);
  const nameOf = useYou(list.nameOf);
  const { turn, question } = useOnOff("handler");
  const { chosen, ...chose } = useChosen(list.rows);
  const { data } = list.query;
  const count = (v: string) => (v === "all" ? data?.all : data?.filters.show?.find((s) => s.value === v)?.count) ?? 0;
  const empty = EMPTY[segment.now];
  return (
    <>
      <ListPage
        {...list}
        all={count(segment.now)}
        title="Automations"
        holds="Handlers"
        nouns={["handler", "handlers"]}
        icon={Zap}
        intro="A handler starts an automation by itself: a schedule, a form, an event of another system or a call on a connection."
        state={segment.shown}
        onState={segment.onShown}
        startSort={{ key: "automation", dir: "asc" }}
        nameLabel="What starts it"
        nameSorts={false}
        columns={columnsOf(nameOf)}
        rowOf={(h) => rowOf(h, { go: onNavigate, nameOf, turn })}
        wraps
        searchLabel="Search handlers or automations"
        views={views}
        filters={filtersOf(list)}
        parts={
          <>
            <SectionTabs at="handlers" currentPath={currentPath} onNavigate={onNavigate} />
            {data && data.all > 0 && <div className="flex"><Segments now={segment.now} onShow={segment.onShow} options={[["all", `All ${sayCount(count("all"))}`], ["attention", `Need attention ${sayCount(count("attention"))}`], ["off", `Off ${sayCount(count("off"))}`]]} /></div>}
          </>
        }
        selection={{
          ...chose,
          actions: [[
            { id: "off", label: "Turn off…", icon: Ban, onSelect: () => turn(chosen().map(switchable), false) },
            { id: "on", label: "Turn on", icon: Play, onSelect: () => turn(chosen().map(switchable), true) },
          ]],
        }}
        emptyTitle={empty.title}
        empty={<>{empty.text}<span className="mt-2 block"><Button type="button" variant="link" className="px-0" onClick={() => (segment.now === "all" ? onNavigate(ADMIN) : segment.onShow("all"))}>{segment.now === "all" ? "Go to Automations" : "Show all handlers"}</Button></span></>}
      />
      {question}
    </>
  );
}

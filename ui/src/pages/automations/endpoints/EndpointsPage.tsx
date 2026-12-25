import { useState } from "react";
import { Ban, Globe, Play, Plus } from "lucide-react";

import { useEndpoints, type Lately } from "@/api/automations/endpoints";
import { useListViews } from "@/api/portal/hooks/listViews";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { useIsMobile } from "@/hooks/useIsMobile";
import { sayRange } from "@/lib/chartTime";
import { EMPTY_LIST } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { sayCount } from "@/lib/values";
import { SectionTabs } from "../parts/SectionTabs";
import { Segments } from "../parts/Segments";
import { useChosen } from "../parts/useChosen";
import { useOnOff } from "../parts/useOnOff";
import { useParams } from "../parts/useParams";
import { useSegment } from "../parts/useSegment";
import { useYou } from "../parts/useYou";
import type { Navigate } from "../words";
import { LatelySwitch } from "./LatelySwitch";
import { NewEndpoint } from "./NewEndpoint";
import { columnsOf, filtersOf, rowOf, switchable } from "./rowOf";

const READY: ListView[] = [
  { id: "busy", name: "Most requests first", look: { ...EMPTY_LIST, sort: { key: "requests", dir: "desc" } } },
  { id: "slow", name: "Slowest first", look: { ...EMPTY_LIST, sort: { key: "most_ms", dir: "desc" } } },
];

type Show = "all" | "public" | "failures" | "off";

const emptyOf = (at: Lately): Record<Show, { title: string; text: string }> => ({
  all: { title: "No automation has an address yet", text: "With an endpoint, a website or another system can call an automation and gets its answer." },
  public: { title: "No endpoint is open to everyone", text: "All endpoints check who calls them." },
  failures: { title: "No request failed", text: `In the last ${at === "7d" ? "7 days" : "24 hours"}, each automation answered all its requests.` },
  off: { title: "No endpoint is off", text: "" },
});

const INTRO = "An endpoint is an address where an automation answers websites and other systems.";

/** The addresses where automations answer, and how they do, for administrators (#3403). */
export function EndpointsPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const phone = useIsMobile();
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const { get, set } = useParams(currentPath, onNavigate);
  const at: Lately = get("at") === "7d" ? "7d" : "24h";
  const period = sayRange({ key: at }, "");
  const segment = useSegment<Exclude<Show, "all">>(state, onState);
  const list = useEndpoints(state, at);
  const views = useListViews("endpoints", READY);
  const nameOf = useYou(list.nameOf);
  const { turn, question } = useOnOff("endpoint");
  const { chosen, ...chose } = useChosen(list.rows);
  const [making, setMaking] = useState(false);
  const { data } = list.query;
  const count = (v: Show) => (v === "all" ? data?.all : data?.filters.show?.find((s) => s.value === v)?.count) ?? 0;
  const empty = emptyOf(at)[segment.now];
  return (
    <>
      <ListPage
        {...list}
        all={count(segment.now)}
        title="Automations"
        holds="Endpoints"
        nouns={["endpoint", "endpoints"]}
        icon={Globe}
        intro={phone ? INTRO : `${INTRO} Refused requests are turned away before the automation starts, for example because the caller has no permission or sends too many.`}
        state={segment.shown}
        onState={segment.onShown}
        startSort={{ key: "name", dir: "asc" }}
        nameLabel="Address"
        columns={columnsOf(nameOf)}
        rowOf={(e) => rowOf(e, { go: onNavigate, turn, period })}
        wraps
        searchLabel="Search endpoints or automations"
        views={views}
        filters={filtersOf(list)}
        parts={
          <>
            <SectionTabs at="endpoints" currentPath={currentPath} onNavigate={onNavigate} />
            {data && data.all > 0 && (
              <div className="flex flex-wrap items-center gap-2 max-md:flex-nowrap">
                <Segments now={segment.now} onShow={segment.onShow} options={[["all", `All ${sayCount(count("all"))}`], ["public", `Open to everyone ${sayCount(count("public"))}`], ["failures", `With failures ${sayCount(count("failures"))}`], ["off", `Off ${sayCount(count("off"))}`]]} />
                <LatelySwitch className="ml-auto" at={at} onChange={(next) => set({ at: next === "7d" ? "7d" : null })} />
              </div>
            )}
          </>
        }
        action={<Button type="button" onClick={() => setMaking(true)}><Plus aria-hidden />New endpoint</Button>}
        selection={{
          ...chose,
          actions: [[
            { id: "off", label: "Turn off…", icon: Ban, onSelect: () => turn(chosen().map((e) => switchable(e, period)), false) },
            { id: "on", label: "Turn on", icon: Play, onSelect: () => turn(chosen().map((e) => switchable(e, period)), true) },
          ]],
        }}
        emptyTitle={empty.title}
        empty={<>{empty.text}{segment.now !== "all" && <span className="mt-2 block"><Button type="button" variant="link" className="px-0" onClick={() => segment.onShow("all")}>Show all endpoints</Button></span>}</>}
      />
      {making && <NewEndpoint onClose={() => setMaking(false)} onMade={() => segment.onShow("all")} />}
      {question}
    </>
  );
}

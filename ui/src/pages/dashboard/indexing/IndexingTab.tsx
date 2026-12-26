import { useState } from "react";

import { useIndexing } from "@/api/admin/hooks/indexing";
import { Note } from "@/components/ui/say";
import { runsPath, type Filters } from "../address";
import type { TabProps } from "../DashboardPage";
import { Numbers, Section, TWO, type Shape } from "../Numbers";
import { minutesSince, sayLength } from "../health/length";
import { Failed } from "./Failed";
import { IndexCharts } from "./IndexCharts";
import { Kinds } from "./Kinds";
import { ResourceRules } from "./ResourceRules";
import { Runs } from "./Runs";
import { TopCallers } from "./TopCallers";
import { WorkNow } from "./WorkNow";

const SHAPE: Shape = { figures: [], rows: [{ titles: ["Could not be indexed"], height: 160 }, { titles: ["What is indexed"], height: 260 }, { titles: ["Being indexed now", "How resources are searched"], height: 180 }] };

/** Whether search covers everything, and what could not be indexed (#3438). */
export function IndexingTab(tab: TabProps) {
  const read = useIndexing();
  // The list of runs stands far below what leads to it. A link to some of them opens there too.
  const [asked, setAsked] = useState(/[?&]f\./.test(tab.currentPath) ? 1 : 0);
  const showRuns = (filters: Filters) => {
    tab.onNavigate(runsPath(tab.currentPath, filters));
    setAsked((n) => n + 1);
  };
  return (
    <Numbers read={read} what="The state of the indexing" shape={SHAPE} still="Search still works. The other tabs too.">
      {({ service, failed, reasons, kinds, work }) => {
        const off = service.state === "none";
        const has = (kind: string) => kinds.some((k) => k.kind === kind);
        return (
          <>
            {off && <Note tone="warn" title="There is no embedding service.">Search matches words only, and nothing is being indexed. It is set up under “embedding” in the server’s configuration file.</Note>}
            {service.state === "not_answering" && (
              <Note tone="error" title={`The embedding service has not answered${service.last_at ? ` for ${sayLength(Math.max(1, minutesSince(service.last_at)))}` : " yet"}.`}>Search matches words only until it does. What is waiting is tried again by itself.</Note>
            )}
            {!off && <Failed failed={failed} reasons={reasons} onNavigate={tab.onNavigate} onRuns={showRuns} />}
            <Kinds kinds={kinds} off={off} />
            <div className={!off && has("resources") ? TWO : undefined}>
              {!off && <WorkNow work={work} onNavigate={tab.onNavigate} />}
              {has("resources") && <ResourceRules />}
            </div>
            <Section title="How much and how fast"><IndexCharts {...tab} onRuns={showRuns} /></Section>
            <Section title="Runs and callers" asked={asked}>
              <Runs {...tab} asked={asked} />
              {has("calls") && <TopCallers onNavigate={tab.onNavigate} />}
            </Section>
          </>
        );
      }}
    </Numbers>
  );
}

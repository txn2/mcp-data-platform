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

const SHAPE: Shape = { figures: [], rows: [{ titles: ["Not indexed"], height: 160 }, { titles: ["Indexed content"], height: 260 }, { titles: ["Being indexed now", "Resource indexing"], height: 180 }] };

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
    <Numbers read={read} what="The indexing status" shape={SHAPE} still="Search and the other tabs still work.">
      {({ service, failed, reasons, kinds, work }) => {
        const off = service.state === "none";
        const has = (kind: string) => kinds.some((k) => k.kind === kind);
        return (
          <>
            {off && <Note tone="warn" title="No embedding service configured">Search finds only exact words, and no content is indexed. Set up a service under “embedding” in the configuration file of the server.</Note>}
            {service.state === "not_answering" && (
              <Note tone="error" title={`The embedding service has not responded${service.last_at ? ` for ${sayLength(Math.max(1, minutesSince(service.last_at)))}` : " yet"}.`}>Until it responds, search finds only exact words. Waiting items are indexed automatically after that.</Note>
            )}
            {!off && <Failed failed={failed} reasons={reasons} onNavigate={tab.onNavigate} onRuns={showRuns} />}
            <Kinds kinds={kinds} off={off} />
            <div className={!off && has("resources") ? TWO : undefined}>
              {!off && <WorkNow work={work} onNavigate={tab.onNavigate} />}
              {has("resources") && <ResourceRules />}
            </div>
            <Section title="Number and duration"><IndexCharts {...tab} onRuns={showRuns} /></Section>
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

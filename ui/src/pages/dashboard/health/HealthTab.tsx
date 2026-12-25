import { CircleCheck, Minus, TriangleAlert } from "lucide-react";

import { useHealth, type HealthSystem } from "@/api/admin/hooks/dashboard";
import { ChartFrame } from "@/components/ui/chart";
import { Note } from "@/components/ui/say";
import { sayRange } from "@/lib/chartTime";
import { today } from "../address";
import type { TabProps } from "../DashboardPage";
import { NoMetrics } from "../NoMetrics";
import { Numbers, type Shape } from "../Numbers";
import { SYSTEMS } from "../troubles";
import { Copies } from "./Copies";
import { minutesSince, sayLength } from "./length";
import { SiteTraffic } from "./SiteTraffic";

const SHAPE: Shape = { figures: [], rows: [{ titles: ["What it depends on"], height: 160 }, { titles: ["Running copies"], height: 260 }, { titles: ["Site traffic by copy"], height: 180 }] };

const SIGNS = {
  answers: { icon: CircleCheck, tone: "text-ok" },
  not_answering: { icon: TriangleAlert, tone: "text-destructive" },
  not_set_up: { icon: Minus, tone: "text-muted-foreground" },
};

function says({ name, state, since }: HealthSystem): string {
  const known = SYSTEMS[name];
  if (state === "not_set_up") return "Not set up";
  if (state === "answers") return known?.about ?? "It answers";
  return `${since ? `Has not answered for ${sayLength(Math.max(1, minutesSince(since)))}` : "Does not answer"}. ${known?.without ?? ""}`;
}

function System({ system }: { system: HealthSystem }) {
  const { icon: Icon, tone } = SIGNS[system.state];
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2">
      <Icon aria-hidden className={`mt-0.75 size-4 ${tone}`} />
      <div className="min-w-0"><b className="font-semibold">{SYSTEMS[system.name]?.name ?? system.name}</b><p className={system.state === "not_answering" ? "text-destructive" : "text-xs text-muted-foreground"}>{says(system)}</p></div>
    </li>
  );
}

/** Whether every running copy and every system behind them works (#3437). */
export function HealthTab({ place: { range, at }, onNavigate }: TabProps) {
  const read = useHealth(at);
  return (
    <Numbers read={read} what="The state of the platform" shape={SHAPE} still="This page was answered, so the platform runs.">
      {({ systems, metrics, copies, sites }) => (
        <>
          <ChartFrame title="What it depends on" sub="Asked about once a minute by every copy" height={160}>
            <ul className="grid gap-x-6 gap-y-3 py-1 sm:grid-cols-2 xl:grid-cols-3">{systems.map((s) => <System key={s.name} system={s} />)}</ul>
          </ChartFrame>
          {metrics === "off" && <NoMetrics what="Numbers about each copy" />}
          {metrics === "no_answer" && <Note tone="warn" title="The metrics server did not answer.">So nothing is known about each copy now. This page was answered by one, so the platform runs.</Note>}
          {metrics === "on" && <Copies copies={copies} at={at} period={sayRange(range, today())} />}
          <SiteTraffic sites={sites} period={sayRange(range, today())} onNavigate={onNavigate} />
        </>
      )}
    </Numbers>
  );
}

import { When } from "@/components/ui/values";
import { plural, sayCount } from "@/lib/values";
import { GoTo, Opens } from "../section/go";
import type { SectionPlan } from "../section/meet";
import { PLACES, toAutomation } from "../section/places";
import { toldOf, type Told } from "../section/say";
import { Beside, Lines, Section } from "../section/Section";
import { ToldNow } from "../section/ToldNow";
import { useAlert } from "../section/useAlert";
import { WhoIsTold } from "../section/WhoIsTold";

interface Failures {
  runs: number;
  automations: { id: string; name: string; runs: number; last_at: string }[];
}

const PLAN: SectionPlan<Told, Told, Failures> = { id: "run-failures", path: "/settings/script-run-alert", fields: [], read: toldOf, write: (f) => f };

export function RunFailures() {
  const s = useAlert(PLAN);
  return (
    <Section
      of={s}
      title="Run failures"
      about="Who hears about it when an automation fails that ran by itself, by its schedule or for a webhook."
      actions={<GoTo to={PLACES.failedRuns} variant="outline">Open failed runs</GoTo>}
      side={<><ToldNow {...s.toldNow} /><Failed facts={s.facts} failed={s.factsFailed} /></>}
    >
      {() => (
        <WhoIsTold
          {...s.who()}
          kind="Automations"
          about="The owner of an automation is always told. The people here are told as well, for every automation."
          more="If an automation keeps failing, only the first failure is told. When it works again, that is told too."
        />
      )}
    </Section>
  );
}

const sayTimes = (n: number) => (n === 1 ? "once" : `${sayCount(n)} times`);

function Failed({ facts, failed }: { facts?: Failures; failed: boolean }) {
  const all = facts?.automations ?? [];
  return (
    <Beside title="Failed in the last 7 days" failed={failed}>
      {facts?.runs ? <p><b>{plural(facts.runs, "run")}</b> of {plural(all.length, "automation")}.</p> : <p>None.</p>}
      <Lines
        label="Automations that failed"
        lines={all.slice(0, 3).map((a) => ({
          id: a.id,
          title: <Opens to={toAutomation(a.id)}>{a.name}</Opens>,
          text: <>{sayTimes(a.runs)}, last <When at={a.last_at} /></>,
        }))}
      />
    </Beside>
  );
}

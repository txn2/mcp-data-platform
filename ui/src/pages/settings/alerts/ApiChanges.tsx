import { When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { GoTo, Opens } from "../section/go";
import type { SectionPlan } from "../section/meet";
import { PLACES, toCatalog } from "../section/places";
import { sayTime, toldOf, type Told } from "../section/say";
import { Beside, Lines, Section } from "../section/Section";
import { ToldNow } from "../section/ToldNow";
import { nobodyRisk, useAlert } from "../section/useAlert";
import { WhoIsTold } from "../section/WhoIsTold";

interface Catalogs {
  total: number;
  checked: { id: string; name: string; every_seconds: number; last_checked_at?: string; last_changed_at?: string; last_error?: string }[];
}

const PLAN: SectionPlan<Told, Told, Catalogs> = {
  id: "api-changes",
  path: "/settings/api-changes",
  fields: [],
  read: toldOf,
  write: (f) => f,
  risks: (was, now) => nobodyRisk(was, now, "No alerts are sent when an API changes. Changes are still shown under API catalogs."),
};

export function ApiChanges() {
  const s = useAlert(PLAN);
  const unchecked = s.facts !== undefined && s.facts.checked.length === 0;
  return (
    <Section
      of={s}
      title="API changes"
      about="Alerts when a connected API changes or its provider announces that a part will be removed."
      actions={<GoTo to={PLACES.apis} variant="outline">Open API catalogs</GoTo>}
      trouble={unchecked ? <Unchecked some={s.facts!.total > 0} /> : s.nobody && <><b>No recipients.</b> Changes are still shown under API catalogs.</>}
      side={<><ToldNow {...s.toldNow} /><Checked facts={s.facts} failed={s.factsFailed} /></>}
    >
      {() => <WhoIsTold {...s.who()} kind="Alerts" />}
    </Section>
  );
}

function Unchecked({ some }: { some: boolean }) {
  return (
    <>
      <b>No catalogs are checked for changes.</b> Alerts are sent only for notices in the API’s responses, such as a deprecated operation.
      {some && "  Set up checks on the page of a catalog."} <Opens to={PLACES.apis}>Open API catalogs</Opens>
    </>
  );
}

const EVERY: Record<number, string> = { 86400: "every day", 604800: "every week", 3600: "every hour" };

function Checked({ facts, failed }: { facts?: Catalogs; failed: boolean }) {
  const { total = 0, checked = [] } = facts ?? {};
  return (
    <Beside title="Checked for changes" failed={failed}>
      <p><HowMany total={total} checked={checked.length} /></p>
      <Lines
        label="Catalogs checked for changes"
        lines={checked.slice(0, 3).map((c) => ({
          id: c.id,
          title: <Opens to={toCatalog(c.id)}>{c.name}</Opens>,
          text: (
            <>
              Checked {EVERY[c.every_seconds] ?? `every ${sayTime(c.every_seconds)}`}{c.last_checked_at && <>, last <When at={c.last_checked_at} /></>}.{" "}
              {c.last_changed_at ? <>Changed <When at={c.last_changed_at} /></> : "No change yet"}
              {c.last_error && ". The last check failed"}
            </>
          ),
        }))}
      />
    </Beside>
  );
}

function HowMany({ total, checked }: { total: number; checked: number }) {
  if (total === 0) return <>No catalogs yet.</>;
  if (checked === 0) return <>None of the {sayCount(total)} catalogs.</>;
  return <><b>{sayCount(checked)}</b> of {sayCount(total)} {total === 1 ? "catalog" : "catalogs"}.</>;
}

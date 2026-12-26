import { useState } from "react";

import type { Recipients } from "@/api/admin/hooks/settingSections";
import { Button } from "@/components/ui/button";
import { SwitchField } from "@/components/ui/choice-field";
import { DurationField } from "@/components/ui/quantity-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { When } from "@/components/ui/values";
import { GoTo } from "../section/go";
import type { SectionPlan } from "../section/meet";
import { Named } from "../section/Named";
import { PLACES, toConnection } from "../section/places";
import { DAY, HOUR, none, sayTime, some, toldOf, type Told } from "../section/say";
import { Beside, Lines, Section } from "../section/Section";
import { ToldNow } from "../section/ToldNow";
import { nobodyRisk, useAlert } from "../section/useAlert";
import { WhoIsTold } from "../section/WhoIsTold";

interface Settings {
  enabled?: boolean;
  escalate_after_hours?: number;
  recipients?: Recipients;
}

interface Form extends Told {
  enabled: boolean;
  /** In seconds. */
  escalate_after_hours: number | null;
}

interface SignedOut {
  kind: string;
  name: string;
  description?: string;
  at: string;
  signed_in_by?: string;
  others_told_at?: string;
}

const PLAN: SectionPlan<Settings, Form, SignedOut[]> = {
  id: "connection-revocations",
  path: "/settings/connection-alert",
  fields: [
    { id: "enabled", label: "Tell people when a connection is signed out" },
    { id: "escalate_after_hours", label: "Tell more people after", say: (n: number | null) => sayTime(n) },
  ],
  read: (s) => ({ ...toldOf(s), enabled: Boolean(s.enabled), escalate_after_hours: some(s.escalate_after_hours, HOUR) }),
  write: (f) => ({ ...f, escalate_after_hours: none(f.escalate_after_hours, HOUR) }),
  risks: (was, now) => {
    if (now.enabled) return nobodyRisk(was, now, "Only the person who signed the connection in is told. If that person is away, nobody else hears about it.");
    return was.enabled ? [{ title: "Stop telling people?", text: "Nobody is told when a service signs a connection out. Automations that use it fail until somebody notices.", act: "Stop telling them" }] : [];
  },
};

export function Revocations() {
  const s = useAlert(PLAN);
  const [was, now] = [s.was?.enabled, s.form?.enabled];
  return (
    <Section
      of={s}
      title="Connection revocations"
      about="Who hears about it when a service signs a connection out. Until somebody signs it in again, everything that uses it fails."
      actions={<GoTo to={PLACES.connections} variant="outline">Open Connections</GoTo>}
      note={was === false && now === false && <><b>This is turned off.</b> Nobody is told when a connection is signed out.</>}
      trouble={was && now && s.nobody && <><b>Only the person who signed the connection in is told.</b> If that person is away, nobody else hears about it.</>}
      side={<><ToldNow {...s.toldNow} off={!now} /><SignedOutNow facts={s.facts} failed={s.factsFailed} /></>}
    >
      {(form) => (
        <>
          <SettingsGroup>
            <Setting {...s.setting("enabled")} wide>
              <SwitchField {...s.on("enabled")} help="The person who signed it in is told at once. When this is off, nobody is told. The page of the connection shows it all the same." />
            </Setting>
          </SettingsGroup>
          <SettingsGroup title="If nobody signs it in again">
            <Setting {...s.setting("escalate_after_hours")}>
              <DurationField
                {...s.on("escalate_after_hours")}
                required
                min={HOUR}
                max={30 * DAY}
                units={["h", "d"]}
                example="1 day"
                reason={form.enabled ? undefined : "Turn the alert on first."}
                help="The people below are told then. If somebody signs it in before that, they are not."
              />
            </Setting>
          </SettingsGroup>
          <WhoIsTold
            {...s.who()}
            kind="Connections"
            about={<><b>People and personas</b> are told after the time above. <b>Channels</b> get a post at once, and another one after that time. Some connections sign in with a key of the platform, so nobody signed them in. For those, everyone here is told at once.</>}
          />
        </>
      )}
    </Section>
  );
}

const FIRST = 4;

function SignedOutNow({ facts, failed }: { facts?: SignedOut[]; failed: boolean }) {
  const [all, setAll] = useState(false);
  const out = facts ?? [];
  return (
    <Beside title="Signed out now" failed={failed}>
      {out.length === 0 && <p>None. All connections are signed in.</p>}
      <Lines
        label="Connections that are signed out"
        lines={out.slice(0, all ? undefined : FIRST).map((c) => ({
          id: `${c.kind}/${c.name}`,
          title: c.name,
          text: <>{c.signed_in_by && <>Signed in by <Named email={c.signed_in_by} />. </>}Signed out <When at={c.at} />{c.others_told_at && ", others were told"}</>,
          act: <GoTo to={toConnection(c.kind, c.name)} label={`Open ${c.name}`} className="px-1">Open</GoTo>,
        }))}
      />
      {out.length > FIRST && <div><Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${out.length}`}</Button></div>}
    </Beside>
  );
}

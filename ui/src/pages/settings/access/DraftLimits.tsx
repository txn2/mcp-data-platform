import { useMemo, useState } from "react";

import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { DurationField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { Sheet } from "@/components/ui/sheet";
import type { PickSource } from "@/lib/picker";
import { plural, sayCount } from "@/lib/values";
import { usePersonas } from "../section/personas";
import { MINUTE, sayTime } from "../section/say";
import { Beside, Lines, Section } from "../section/Section";
import { Things, type ThingForm } from "../section/Things";
import { useSection } from "../section/useSection";
import { allOf, draftPlan, limitTrouble, mostOf, type DraftSettings, type Limit } from "./draftPlan";

export function DraftLimits() {
  const personas = usePersonas();
  const { all, nameOf } = personas;
  const plan = useMemo(() => draftPlan((name) => all?.find((p) => p.name === name)?.display_name || name), [all]);
  const s = useSection(plan);
  const now = s.view?.settings;
  const longer = mostOf(now) > allOf(now);
  const known = all?.map((p) => p.name);
  const peopleOf = (name: string) => all?.find((p) => p.name === name)?.people;
  return (
    <Section of={s} title="Draft limits" about="How long a test run of an unsaved automation can take." side={longer && <LongTests now={now} />}>
      {() => (
        <SettingsGroup>
          <Most now={now} />
          {longer && (
            <Setting {...s.setting("personas")} wide>
              <Things<Limit>
                {...s.on("personas")}
                was={s.was?.personas}
                idOf={(l) => l.persona}
                add="Add persona"
                none={`No personas have a longer limit. The limit for everyone except administrators is ${sayTime(allOf(now))}.`}
                row={(l) => {
                  const people = peopleOf(l.persona);
                  return { title: nameOf(l.persona), text: `Up to ${sayTime(l.seconds)}${people === undefined ? "" : `, ${plural(people, "person", "people")}`}`, trouble: limitTrouble(l, now, known) };
                }}
                form={(props) => <LimitForm {...props} source={personas.source} known={known} least={allOf(now)} most={mostOf(now)} />}
              />
            </Setting>
          )}
        </SettingsGroup>
      )}
    </Section>
  );
}

const FILE = <>This is set in the configuration file, as <code className="font-mono text-code wrap-anywhere">scripts.draft.max_seconds</code>. Ask the server administrator to change it there.</>;

/** Who may test for how long, before any of the personas below. */
function Most({ now }: { now: DraftSettings | undefined }) {
  const [most, all] = [mostOf(now), allOf(now)];
  const longer = most > all;
  const lines = longer ? [["Administrators", sayTime(most)], ["Personas below", "Custom limit"], ["Everyone else", sayTime(all)]] : [["Everyone", sayTime(all)]];
  return (
    <div className="col-span-full grid grid-cols-[minmax(0,1fr)] gap-3">
      <dl className="grid max-w-120 gap-1">
        {lines.map(([who, time]) => <div key={who} className="flex justify-between gap-3 border-b pb-1"><dt>{who}</dt><dd className="font-medium">{time}</dd></div>)}
      </dl>
      {longer ? <p className="text-xs text-muted-foreground">The highest possible limit is {sayTime(most)}. {FILE}</p> : <Note><b>The highest possible limit on this platform is {sayTime(all)}.</b> {FILE}</Note>}
    </div>
  );
}

function LongTests({ now }: { now: DraftSettings | undefined }) {
  const lines = [
    { id: "by-itself", title: "The test continues in the background. The assistant gets the result later." },
    { id: "how-many", title: `Each person can have ${sayCount(now?.per_person ?? 2)} test runs at the same time, and each server ${sayCount(now?.per_replica ?? 4)} in total. Further test runs are rejected until one finishes.` },
    { id: "too-much", title: "If someone requests more time than allowed, the longest allowed time is used." },
    { id: "several", title: "If a person has several personas, the longest limit applies." },
  ];
  return <Beside title={`Tests longer than ${sayTime(allOf(now))}`}><Lines lines={lines} /></Beside>;
}

const UNITS = ["s", "m", "h"] as ("s" | "m" | "h")[];

function LimitForm({ thing, others, onClose, onDone, source, known, least, most }: ThingForm<Limit> & { source: PickSource; known: string[] | undefined; least: number; most: number }) {
  // One whose persona is gone gets another persona.
  const start = { persona: thing && (!known || known.includes(thing.persona)) ? thing.persona : null, seconds: thing?.seconds ?? Math.min(5 * MINUTE, most) };
  const [persona, setPersona] = useState<string | null>(start.persona);
  const [seconds, setSeconds] = useState<number | null>(start.seconds);
  const [title, act] = thing ? ["Change the limit", "Change"] : ["Add persona", "Add"];
  const items = source.items?.map((p) => ({ ...p, reason: others.some((o) => o.persona === p.id) ? "Already added" : undefined }));
  return (
    <Sheet
      open
      onClose={onClose}
      title={title}
      about="Applies after you save this section."
      dirty={persona !== start.persona || seconds !== start.seconds}
      onSubmit={() => onDone({ persona: persona!, seconds: seconds! })}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">{act}</Button></>}
    >
      <div className="grid gap-5">
        <PickOneField label="Persona" required missing="Choose a persona." help="Administrators already have the longest limit." source={{ ...source, items }} value={persona} onChange={setPersona} />
        <DurationField label="Time limit" required units={UNITS} example="5 minutes" also={(n) => (n > least && n <= most ? "" : `Enter more than ${sayTime(least)} and at most ${sayTime(most)}.`)} help={`More than ${sayTime(least)}, and up to ${sayTime(most)}.`} value={seconds} onChange={setSeconds} />
      </div>
    </Sheet>
  );
}

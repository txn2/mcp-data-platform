import type { Recipients } from "@/api/admin/hooks/settingSections";
import { SwitchField, RadioField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { NumberField } from "@/components/ui/quantity-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { plural, sayCount } from "@/lib/values";
import { GoTo } from "../section/go";
import type { SectionPlan } from "../section/meet";
import { usePersonas } from "../section/personas";
import { PLACES } from "../section/places";
import { none, some, toldOf, type Told } from "../section/say";
import { Beside, Section } from "../section/Section";
import { ToldNow } from "../section/ToldNow";
import { useAlert } from "../section/useAlert";
import { WhoIsTold } from "../section/WhoIsTold";

interface Settings {
  enabled?: boolean;
  recipients?: Recipients;
  personas?: string[];
  session_limit?: number;
  persona_daily_limit?: number;
}

/** Whose agents can report: null is everybody. */
type Whose = string[] | null;

interface Form extends Told {
  enabled: boolean;
  personas: Whose;
  session_limit: number | null;
  persona_daily_limit: number | null;
}

interface Reports {
  reports: number;
  blocked: number;
  ideas: number;
  refused: number;
  yesterday: { persona: string; reports: number }[];
}

const sayReports = (n: number | null) => (n === null ? "empty" : plural(n, "report"));

const PLAN: SectionPlan<Settings, Form, Reports> = {
  id: "platform-feedback",
  path: "/settings/platform-feedback",
  fields: [
    { id: "enabled", label: "AI agents can report problems and ideas" },
    { id: "personas", label: "Agents of people who have", say: (p: Whose) => (p === null ? "any persona" : p.join(", ") || "none") },
    { id: "session_limit", label: "In one session", say: sayReports },
    { id: "persona_daily_limit", label: "In a day, for each persona", say: sayReports },
  ],
  read: (s) => ({
    ...toldOf(s),
    enabled: Boolean(s.enabled),
    personas: s.personas?.length ? s.personas : null,
    session_limit: some(s.session_limit),
    persona_daily_limit: some(s.persona_daily_limit),
  }),
  write: (f) => ({ ...f, personas: f.personas ?? [], session_limit: none(f.session_limit), persona_daily_limit: none(f.persona_daily_limit) }),
  risks: (was, now) =>
    was.enabled && !now.enabled
      ? [{ title: "Turn off platform feedback?", text: "Agents are not asked any more, and cannot report anything. The reports of the past are kept.", act: "Turn it off" }]
      : [],
};

type State = ReturnType<typeof useAlert<Settings, Form, Reports>>;

export function PlatformFeedback() {
  const s = useAlert(PLAN);
  const [on, wasOn] = [Boolean(s.form?.enabled), Boolean(s.was?.enabled)];
  const shown = on || wasOn;
  return (
    <Section
      of={s}
      title="Platform feedback"
      about="Whether AI agents can report what they could not do here, and what would help them."
      actions={<GoTo to={PLACES.platformFeedback} variant="outline">Open Platform feedback</GoTo>}
      trouble={on && wasOn && s.nobody && <><b>It is on, but nobody is told.</b> The reports are only on the page Platform feedback.</>}
      side={<>{shown && <ToldNow {...s.toldNow} off={!on} />}<Reported facts={s.facts} failed={s.factsFailed} /></>}
    >
      {() => (
        <>
          <SettingsGroup>
            <Setting {...s.setting("enabled")} wide>
              <SwitchField {...s.on("enabled")} help="The portal asks an agent for a report when a tool refuses something again, when something does not exist, when a check refuses an automation, or when its work goes in circles. At the start of a session it tells the agent that it can report." />
              <p className="text-xs text-muted-foreground">A report says what the agent tried, what stopped it and what it suggests. It holds no data that a tool returned. A report that looks like it holds a password or a key is refused.</p>
            </Setting>
          </SettingsGroup>
          {shown && <WhoIsTold {...s.who()} kind="Alerts" more="Only the first report of a problem is sent. Agents who report it again are counted." />}
          {shown && <Limits s={s} />}
        </>
      )}
    </Section>
  );
}

function Limits({ s }: { s: State }) {
  const { source, nameOf } = usePersonas();
  const personas = s.form!.personas;
  const most = [...(s.facts?.yesterday ?? [])].sort((a, b) => b.reports - a.reports)[0];
  return (
    <>
      <SettingsGroup title="Which agents">
        <Setting {...s.setting("personas")} says={personas === null ? "Any persona" : personas.map(nameOf).join(", ")} wide>
          <RadioField
            beside
            label="Agents of people who have"
            value={personas === null ? "all" : "some"}
            onChange={(v) => s.set({ personas: v === "all" ? null : (s.was?.personas ?? []) })}
            options={[{ value: "all", label: "Any persona", help: "Except personas for service accounts." }, { value: "some", label: "Only these personas" }]}
            under={{ some: <PickManyField label="Personas" required missing="Choose at least one persona." source={source} value={personas ?? []} onChange={(next) => s.set({ personas: next })} /> }}
          />
        </Setting>
      </SettingsGroup>
      <SettingsGroup title="How many reports" about="A report over a limit is refused. The agent is told which limit it was.">
        <Setting {...s.setting("session_limit")}>
          <NumberField {...s.on("session_limit")} required min={1} max={100} example="5" unit="reports" help="A session is one connection of one agent, often one chat." />
        </Setting>
        <Setting {...s.setting("persona_daily_limit")} now={most && `Most yesterday: ${sayCount(most.reports)} by ${nameOf(most.persona)}.`}>
          <NumberField {...s.on("persona_daily_limit")} required min={1} max={10_000} example="50" unit="reports" help="All agents of a persona together." />
        </Setting>
      </SettingsGroup>
    </>
  );
}

function Reported({ facts, failed }: { facts?: Reports; failed: boolean }) {
  if (!facts?.reports) return <Beside title="Reports in the last 7 days" failed={failed}><p>None.</p></Beside>;
  const { reports, blocked, ideas, refused } = facts;
  return (
    <Beside title="Reports in the last 7 days">
      <p><b>{sayCount(reports)}</b>. {sayCount(blocked)} about something that stopped an agent, {sayCount(ideas)} with an idea.</p>
      {refused > 0 && <p className="text-xs text-muted-foreground">{refused === 1 ? "1 more was" : `${sayCount(refused)} more were`} refused.</p>}
    </Beside>
  );
}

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
    { id: "enabled", label: "Allow AI agents to report problems and ideas" },
    { id: "personas", label: "Allow reports from", say: (p: Whose) => (p === null ? "any persona" : p.join(", ") || "none") },
    { id: "session_limit", label: "Reports per session", say: sayReports },
    { id: "persona_daily_limit", label: "Reports per day, for each persona", say: sayReports },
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
      ? [{ title: "Turn off platform feedback?", text: "Agents can no longer send reports. Existing reports are kept.", act: "Turn off" }]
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
      about="Lets AI agents report problems and suggest improvements to the platform."
      actions={<GoTo to={PLACES.platformFeedback} variant="outline">Open Platform feedback</GoTo>}
      trouble={on && wasOn && s.nobody && <><b>Reports are on, but there are no recipients.</b> Reports are listed only on the Platform feedback page.</>}
      side={<>{shown && <ToldNow {...s.toldNow} off={!on} />}<Reported facts={s.facts} failed={s.factsFailed} /></>}
    >
      {() => (
        <>
          <SettingsGroup>
            <Setting {...s.setting("enabled")} wide>
              <SwitchField {...s.on("enabled")} help="Agents learn about this at the start of a session. They are asked for a report when a tool repeatedly fails, when something does not exist, when an automation is rejected by a check, or when they repeat the same steps." />
              <p className="text-xs text-muted-foreground">A report describes what the agent tried, what went wrong and what it suggests. It never includes data returned by a tool. Reports that seem to contain a password or a key are rejected.</p>
            </Setting>
          </SettingsGroup>
          {shown && <WhoIsTold {...s.who()} kind="Alerts" more="Only the first report of a problem sends a message. Repeated reports are counted." />}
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
      <SettingsGroup title="Agents">
        <Setting {...s.setting("personas")} says={personas === null ? "Any persona" : personas.map(nameOf).join(", ")} wide>
          <RadioField
            beside
            label="Allow reports from"
            value={personas === null ? "all" : "some"}
            onChange={(v) => s.set({ personas: v === "all" ? null : (s.was?.personas ?? []) })}
            options={[{ value: "all", label: "Any persona", help: "Except personas for service accounts." }, { value: "some", label: "Selected personas" }]}
            under={{ some: <PickManyField label="Personas" required missing="Choose at least one persona." source={source} value={personas ?? []} onChange={(next) => s.set({ personas: next })} /> }}
          />
        </Setting>
      </SettingsGroup>
      <SettingsGroup title="Report limits" about="Reports over a limit are rejected, and the agent receives the reason.">
        <Setting {...s.setting("session_limit")}>
          <NumberField {...s.on("session_limit")} required min={1} max={100} example="5" unit="reports" help="A session is one connection of an agent, usually one chat." />
        </Setting>
        <Setting {...s.setting("persona_daily_limit")} now={most && `Highest number yesterday: ${sayCount(most.reports)} by ${nameOf(most.persona)}.`}>
          <NumberField {...s.on("persona_daily_limit")} required min={1} max={10_000} example="50" unit="reports" help="Total for all agents with the same persona." />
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
      <p><b>{sayCount(reports)}</b>: {sayCount(blocked)} about a problem, {sayCount(ideas)} with an idea.</p>
      {refused > 0 && <p className="text-xs text-muted-foreground">{refused === 1 ? "1 more was" : `${sayCount(refused)} more were`} rejected.</p>}
    </Beside>
  );
}

import type { SecretDetails, SecretUse } from "@/api/admin/hooks/secrets";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { firstOf } from "@/lib/peopleWords";
import { usePersonaSource } from "./sources";

export interface Limit {
  who: "all" | "some";
  personas: string[];
}

export const limitOf = (personas: string[]): Limit => ({ who: personas.length ? "some" : "all", personas });
export const personasOf = (l: Limit, connections: string[]) => (l.who === "some" && !connections.includes("bot_check") ? l.personas : []);

/** Who can use a secret: everyone, or only some personas. */
export function LimitFields({ value, onChange, connections, s }: {
  value: Limit;
  onChange: (value: Limit) => void;
  connections: string[];
  /** The secret as it is, when it is changed. */
  s?: SecretDetails;
}) {
  const personas = usePersonaSource();
  if (connections.includes("bot_check")) return <p className="text-muted-foreground">Access cannot be limited to personas, because bot checks run for every visitor.</p>;
  return (
    <RadioField
      label="Access"
      value={value.who}
      onChange={(who) => onChange({ ...value, who })}
      options={[{ value: "all", label: "Everyone who can use one of these connections" }, { value: "some", label: "Selected personas", help: "Administrators always have access." }]}
      under={{
        some: (
          <div className="grid gap-3">
            <PickManyField label="Personas" required missing="Choose at least one persona." source={personas} value={value.personas} onChange={(next) => onChange({ ...value, personas: next })} />
            {s && <WhoLoses s={s} />}
          </div>
        ),
      }}
    />
  );
}

const named = (s: SecretDetails, kind: SecretUse["kind"]) => s.uses.filter((u) => u.kind === kind).map((u) => u.name);

/** What of its uses a limit takes it from, before it is saved. */
function WhoLoses({ s }: { s: SecretDetails }) {
  const signIn = named(s, "connection");
  const automations = named(s, "automation");
  return (
    <>
      {signIn.length > 0 && <Note tone="warn" title={`${firstOf(signIn)} ${signIn.length === 1 ? "signs" : "sign"} in with it.`}>Connections are shared, so they cannot use a secret that is limited to personas. All calls of {signIn.length === 1 ? "this connection" : "these connections"} are rejected.</Note>}
      {automations.length > 0 && <Note title={`${firstOf(automations)} ${automations.length === 1 ? "uses" : "use"} it.`}>Automations with a different persona are rejected. After you save, the secret’s page lists them.</Note>}
    </>
  );
}

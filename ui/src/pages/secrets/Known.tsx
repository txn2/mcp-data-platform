import type { SecretDetails } from "@/api/admin/hooks/secrets";
import { Person } from "@/components/patterns/Person";
import { SideFact } from "@/components/ui/detail-fact";
import { SideCard } from "@/components/ui/detail-parts";
import { CopyId, Gap, When } from "@/components/ui/values";
import { callsOf } from "@/lib/peopleWords";
import { plural, sayDate } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { CurrentCode } from "./CurrentCode";
import { endOf, LastUsed, noRequests, sayNamed } from "./words";

type Go = (path: string) => void;

/** Its value, when it was used and who made it, beside the page. */
export function Known({ s, go }: { s: SecretDetails; go: Go }) {
  return (
    <>
      <SideCard>
        <h2 className="font-semibold">{s.kind === "totp" ? "Sign-in codes" : "Value"}</h2>
        {s.waiting ? <p>Not entered yet.</p> : <TheValue s={s} />}
      </SideCard>
      <SideCard>
        <SideFact label="Last used"><LastUsed s={s} /></SideFact>
        <Calls s={s} go={go} />
        <SideFact label="Projects">{s.projects.length ? s.projects.map((p) => <div key={p.id}><InnerLink to={`/projects/${encodeURIComponent(p.id)}`} go={go}>{p.name}</InnerLink></div>) : "None"}</SideFact>
        <SideFact label={s.created_by_agent ? "Made by an assistant, for" : "Made by"}><Person email={s.created_by} /> <span className="block"><When at={s.created_at} /></span></SideFact>
        <SideFact label="Last change"><When at={s.updated_at} />{s.updated_by && <span className="block"><Person email={s.updated_by} /></span>}</SideFact>
        {!noRequests(s) && <InRequests s={s} />}
      </SideCard>
    </>
  );
}

function TheValue({ s }: { s: SecretDetails }) {
  return (
    <>
      <SideFact label="Entered">{s.value_set_at ? <When at={s.value_set_at} /> : <Gap kind="unknown" why="It was entered before the platform kept the day." />}{s.value_set_by && <span className="block"><Person email={s.value_set_by} /></span>}</SideFact>
      {s.kind === "totp" ? <CurrentCode s={s} /> : <SideFact label="Runs out">{s.value_ends_on ? `On ${sayDate(endOf(s.value_ends_on))}` : <Gap kind="none">Not set</Gap>}</SideFact>}
    </>
  );
}

function Calls({ s, go }: { s: SecretDetails; go: Go }) {
  if (s.calls_7d === 0) return <SideFact label="Calls in 7 days"><Gap kind="none" /></SideFact>;
  return (
    <SideFact label="Calls in 7 days">
      <InnerLink to={callsOf("secret", s.name)} go={go}>{plural(s.calls_7d, "call")}</InnerLink>
      {s.calls_on.length > 0 && <span className="block text-xs text-muted-foreground">With all calls of {sayNamed({ names: s.calls_on.slice(0, 3), total: s.calls_on.length })}, which read the secret once and keep it.</span>}
    </SideFact>
  );
}

const InRequests = ({ s }: { s: SecretDetails }) => (
  <SideFact label="In a request">
    <CopyId id={s.placeholder} what="the text for requests" whole />
    <span className="block text-xs text-muted-foreground">Automations and assistants write this text where the {s.kind === "totp" ? "code" : "value"} belongs. The portal fills it in.</span>
  </SideFact>
);

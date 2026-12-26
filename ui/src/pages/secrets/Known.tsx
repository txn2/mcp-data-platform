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
        <h2 className="font-semibold">{s.kind === "totp" ? "One-time codes" : "Value"}</h2>
        {s.waiting ? <p>Not entered yet.</p> : <TheValue s={s} />}
      </SideCard>
      <SideCard>
        <SideFact label="Last used"><LastUsed s={s} /></SideFact>
        <Calls s={s} go={go} />
        <SideFact label="Projects">{s.projects.length ? s.projects.map((p) => <div key={p.id}><InnerLink to={`/projects/${encodeURIComponent(p.id)}`} go={go}>{p.name}</InnerLink></div>) : "None"}</SideFact>
        <SideFact label={s.created_by_agent ? "Created by an assistant for" : "Created by"}><Person email={s.created_by} /> <span className="block"><When at={s.created_at} /></span></SideFact>
        <SideFact label="Last changed"><When at={s.updated_at} />{s.updated_by && <span className="block"><Person email={s.updated_by} /></span>}</SideFact>
        {!noRequests(s) && <InRequests s={s} />}
      </SideCard>
    </>
  );
}

function TheValue({ s }: { s: SecretDetails }) {
  return (
    <>
      <SideFact label="Value entered">{s.value_set_at ? <When at={s.value_set_at} /> : <Gap kind="unknown" why="The date was not recorded when this value was entered." />}{s.value_set_by && <span className="block"><Person email={s.value_set_by} /></span>}</SideFact>
      {s.kind === "totp" ? <CurrentCode s={s} /> : <SideFact label="Expires">{s.value_ends_on ? `On ${sayDate(endOf(s.value_ends_on))}` : <Gap kind="none">Not set</Gap>}</SideFact>}
    </>
  );
}

function Calls({ s, go }: { s: SecretDetails; go: Go }) {
  if (s.calls_7d === 0) return <SideFact label="Calls in the last 7 days"><Gap kind="none" /></SideFact>;
  return (
    <SideFact label="Calls in the last 7 days">
      <InnerLink to={callsOf("secret", s.name)} go={go}>{plural(s.calls_7d, "call")}</InnerLink>
      {s.calls_on.length > 0 && <span className="block text-xs text-muted-foreground">Includes all calls of {sayNamed({ names: s.calls_on.slice(0, 3), total: s.calls_on.length })}, because they read the secret once and keep it.</span>}
    </SideFact>
  );
}

const InRequests = ({ s }: { s: SecretDetails }) => (
  <SideFact label="Placeholder">
    <CopyId id={s.placeholder} what="the placeholder" whole />
    <span className="block text-xs text-muted-foreground">Use this placeholder in a request. The portal replaces it with the {s.kind === "totp" ? "code" : "value"}.</span>
  </SideFact>
);

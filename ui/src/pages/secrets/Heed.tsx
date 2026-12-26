import type { SecretDetails } from "@/api/admin/hooks/secrets";
import { useName } from "@/api/portal/hooks/names";
import { Note } from "@/components/ui/say";
import { Few } from "@/pages/connections/parts";
import { sayDate, sayTimeTo, sayWhen } from "@/lib/values";
import { doNot, endOf, sayNamed } from "./words";

/** What is wrong with a secret, in full, and what to do. */
export function Heed({ s }: { s: SecretDetails }) {
  const broken = s.uses.flatMap((u) => u.cannot.map((c) => `${u.name} ${c.text}.`));
  return (
    <>
      {s.waiting && <NoValue s={s} able={broken.length === 0} />}
      {s.refused_by.total > 0 && <Note tone="warn" title={`${sayNamed(s.refused_by)} ${doNot(s.refused_by.total)} not work.`}>The service rejected this value. Get a new one from the service and replace it here.</Note>}
      {broken.length > 0 && (
        <Note tone="warn" title="Some items can no longer use this secret:">
          <Few items={broken} few={5} idOf={(text) => text}>{(text) => <li className="ml-5 list-disc">{text}</li>}</Few>
        </Note>
      )}
      <Ends s={s} />
    </>
  );
}

function NoValue({ s, able }: { s: SecretDetails; able: boolean }) {
  const by = useName(s.created_by) ?? s.created_by;
  const signIn = s.uses.filter((u) => u.kind === "connection").map((u) => u.name);
  const so = signIn.length ? `, so ${sayNamed({ names: signIn.slice(0, 3), total: signIn.length })} ${doNot(signIn.length)} not work` : "";
  return (
    <Note tone="warn" title={`No value has been entered yet${so}.`}>
      {s.created_by_agent ? `Created by an assistant for ${by}` : `Created by ${by}`} {sayWhen(new Date(s.created_at))}.{able && so && " It works as soon as the value is entered."}
    </Note>
  );
}

function Ends({ s }: { s: SecretDetails }) {
  if (s.waiting || !s.value_ends_on || (s.state !== "ran_out" && s.state !== "runs_out_soon")) return null;
  return <Note tone="warn" title={`Its value ${s.state === "ran_out" ? "expired" : `expires ${sayTimeTo(endOf(s.value_ends_on))},`} on ${sayDate(endOf(s.value_ends_on))}.`}>Get a new value from the service and replace it here.</Note>;
}

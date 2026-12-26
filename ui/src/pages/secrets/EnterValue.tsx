import * as React from "react";

import { useEnterValue, type SecretDetails } from "@/api/admin/hooks/secrets";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { When } from "@/components/ui/values";
import { Few } from "@/pages/connections/parts";
import { firstOf } from "@/lib/peopleWords";
import { toast } from "@/lib/toast";
import { Destination } from "./Destination";
import { noValue, ShapeField, ValueFields, valueInput, kindOf, type ValueDraft } from "./ValueFields";
import { afterwards, sayNamed, valueAct, valueNoun } from "./words";

/** Enters the value that a secret waits for, or replaces the one it has. */
export function EnterValue({ s, onClose }: { s: SecretDetails; onClose: () => void }) {
  const [start] = React.useState<ValueDraft>(() => noValue(s.kind));
  const [d, setD] = React.useState(start);
  const save = useEnterValue(s.name);
  const noun = valueNoun({ kind: kindOf(d) });
  const submit = () => save.mutate(valueInput(d), {
    onSuccess: (now) => {
      toast({ text: s.waiting ? entered(now, noun) : afterwards(now, `The ${noun} was replaced`) });
      onClose();
    },
  });
  return (
    <Sheet
      open
      title={valueAct(s)}
      about={s.name}
      onClose={onClose}
      dirty={d.value !== "" || d.ends !== ""}
      busy={save.isPending}
      onSubmit={submit}
      failure={save.error && `${s.waiting ? "The value could not be saved" : "The value could not be replaced, and the old value is still in use"}: ${save.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={save.isPending && "Saving…"}>{s.waiting ? "Save value" : "Replace"}</Button></>}
    >
      {s.waiting ? <Check s={s} /> : <InUse s={s} />}
      <ShapeField d={d} onChange={setD}><OtherKind s={s} to={kindOf(d)} /></ShapeField>
      <ValueFields d={d} onChange={setD} isNew={s.waiting} />
    </Sheet>
  );
}

function entered(now: SecretDetails, noun: string) {
  const able = now.uses.filter((u) => u.cannot.length === 0).map((u) => u.name);
  if (now.cannot_use.total) return `The ${noun} was saved, but ${sayNamed(now.cannot_use)} cannot use it.`;
  return able.length ? `The ${noun} was saved. ${firstOf(able)} can use it now.` : `The ${noun} was saved`;
}

/** Somebody else may have chosen where it goes, so that is read first. */
function Check({ s }: { s: SecretDetails }) {
  const by = useName(s.created_by) ?? s.created_by;
  return (
    <div className="grid gap-2">
      <p>{s.created_by_agent ? <>This secret was created by an assistant for <bdi>{by}</bdi></> : <><bdi>{by}</bdi> created this secret</>} <When at={s.created_at} />. <b>Check the allowed destinations:</b></p>
      <Few items={s.sent_to} few={5} label="Allowed destinations" idOf={(to) => to.name}>{(to) => <Destination to={to} />}</Few>
    </div>
  );
}

function InUse({ s }: { s: SecretDetails }) {
  const able = s.uses.filter((u) => u.cannot.length === 0).map((u) => u.name);
  return (
    <p>
      {s.uses.length === 0 && "It is not in use. "}
      {able.length > 0 && `Used by ${firstOf(able)}. ${able.length === 1 ? "It gets" : "They get"} the new value with the next request. `}
      {s.cannot_use.total > 0 && `${sayNamed(s.cannot_use)} cannot use it. `}
      The old value cannot be restored.
    </p>
  );
}

/** Codes in place of a value, or the other way, is not what its users ask for. */
function OtherKind({ s, to }: { s: SecretDetails; to: SecretDetails["kind"] }) {
  if (to === s.kind) return null;
  const connections = s.uses.filter((u) => u.kind === "connection").map((u) => u.name);
  const others = s.uses.filter((u) => u.kind === "automation" || u.kind === "application").map((u) => u.name);
  const codes = to === "totp";
  return (
    <>
      {codes && connections.length > 0 && <Note tone="warn" title={`${firstOf(connections)} cannot sign in with one-time codes.`}>Its calls are rejected.</Note>}
      {codes && s.uses.some((u) => u.kind === "bot_check") && <Note tone="warn" title="Bot checks cannot use one-time codes.">Visitors of endpoints cannot be checked.</Note>}
      {others.length > 0 && <Asks names={others} name={s.name} codes={codes} />}
    </>
  );
}

/** Requests name a value and a code with different texts. */
function Asks({ names, name, codes }: { names: string[]; name: string; codes: boolean }) {
  const one = names.length === 1;
  return (
    <Note tone="warn" title={`${firstOf(names)} ${one ? "asks" : "ask"} for a ${codes ? "value" : "code"}.`}>
      The requests are rejected until {one ? "it uses" : "they use"} the new placeholder <code className="font-mono text-code">{`{{${codes ? "totp" : "secret"}:${name}}}`}</code>.
    </Note>
  );
}

import { useEffect, useState } from "react";

import { useMailTest, useMailTurnedOff } from "@/api/admin/hooks/mailServer";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { SwitchField, RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { NumberField } from "@/components/ui/quantity-field";
import { SecretField } from "@/components/ui/secret-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { TextField } from "@/components/ui/text-field";
import { When } from "@/components/ui/values";
import type { PickItem } from "@/lib/picker";
import { usePeopleSource } from "@/lib/pickerPeople";
import { toast } from "@/lib/toast";
import { plural, sayWhen } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { GoTo } from "../section/go";
import { Named } from "../section/Named";
import { PLACES } from "../section/places";
import { outsider } from "../section/recipients";
import { Said } from "../section/Said";
import { Beside, Lines, Section } from "../section/Section";
import { useSaidName, useSection, type SectionOf } from "../section/useSection";
import { hostProblem, MAIL_PLAN, portProblem, PORTS, PROTECTION, readHost, sayInARow, sayMailFailure, WAITS, whatToDo, type MailFacts, type MailForm, type Protection } from "./mail";

type State = SectionOf<object, MailForm, MailFacts>;

export function Email() {
  const s = useSection(MAIL_PLAN);
  const { section, was } = s;
  const onSave = async () => {
    const on = s.form?.enabled;
    await section.onSave?.();
    if (on) toast({ text: "Saved. Send a test to be sure that it works." });
  };
  return (
    <Section
      of={{ ...s, section: { ...section, onSave } }}
      title="Email"
      about="The mail server that sends invitations, alerts and reports by email."
      actions={<GoTo to={PLACES.deliveryHistory} variant="outline">Open Delivery history</GoTo>}
      note={!was?.enabled && !s.form?.enabled && <TurnedOff was={was} facts={s.facts} />}
      trouble={troubleOf(was, s.facts)}
      side={<>{!section.still && <TryIt on={Boolean(was?.enabled)} dirty={s.dirty} />}<LastWeek facts={s.facts} failed={s.factsFailed} /></>}
    >
      {(form) => (
        <>
          <SettingsGroup>
            <Setting {...s.setting("enabled")} wide>
              <SwitchField {...s.on("enabled")} help={`When this is off, nobody gets an email. ${WAITS}`} />
            </Setting>
          </SettingsGroup>
          <MailServer s={s} form={form} />
          <SettingsGroup title="What people see">
            <Setting {...s.setting("from")}>
              <TextField {...s.on("from")} kind="email" required={form.enabled} max={254} example="platform@example.com" help="The mail server has to allow sending from it." />
            </Setting>
            <Setting {...s.setting("from_name")}>
              <TextField {...s.on("from_name")} max={80} help="It stands before the address." />
              <span className="text-xs text-muted-foreground wrap-anywhere">People see: <b>{form.from_name.trim() || form.from || "the address"}</b>{form.from_name.trim() && form.from && ` <${form.from}>`}</span>
            </Setting>
          </SettingsGroup>
        </>
      )}
    </Section>
  );
}

function MailServer({ s, form }: { s: State; form: MailForm }) {
  const { facts } = s;
  const tidyHost = () => {
    const { host, port } = readHost(form.host);
    if (host !== form.host || port) s.set({ host, ...(port ? { port } : {}) });
  };
  // The port follows, unless somebody typed another one.
  const protect = (mode: Protection) => s.set({ tls_mode: mode, ...(form.port === null || Object.values(PORTS).includes(form.port) ? { port: PORTS[mode] } : {}) });
  return (
    <SettingsGroup title="Mail server">
      <Setting {...s.setting("host")}>
        <div onBlur={tidyHost}><TextField {...s.on("host")} required={form.enabled} max={253} example="mail.example.com" check={hostProblem} help="Your email administrator or provider knows it." /></div>
      </Setting>
      <Setting {...s.setting("tls_mode")} wide>
        <RadioField {...s.on("tls_mode")} onChange={protect} required beside options={[...PROTECTION]} />
      </Setting>
      <Setting {...s.setting("port")}>
        <NumberField {...s.on("port")} required plain min={1} max={65_535} example="587" also={(n) => portProblem(n, form.tls_mode)} help="Follows the connection above. Some providers use another one." />
      </Setting>
      <Setting {...s.setting("username")}>
        <TextField {...s.on("username")} max={254} help="Leave it empty if the server has no sign-in." />
      </Setting>
      {(form.username.trim() || form.stored) && (
        <Setting {...s.setting("password")} says={form.stored ? "Stored" : "Not set"}>
          <Password s={s} form={form} at={facts?.password_changed_at} by={facts?.password_changed_by} />
        </Setting>
      )}
    </SettingsGroup>
  );
}

const serverMoved = (was: MailForm, now: MailForm) => now.host.trim() !== was.host || now.port !== was.port;

/** The stored one is only ever sent to the server it was typed for. */
function Password({ s, form, at, by }: { s: State; form: MailForm; at?: string; by?: string }) {
  const name = useSaidName(by);
  const again = form.stored && form.username.trim() !== "" && serverMoved(s.was!, form);
  const stored = at ? `Changed ${sayWhen(new Date(at))}${by ? ` by ${name}` : ""}` : "It is not shown here";
  return (
    <SecretField
      {...s.on("password")}
      required={again || form.password !== null}
      stored={form.stored && !again && stored}
      help={again ? "The server changed, so the password has to be typed again. The stored one is not sent to another server." : "It cannot be read here after saving."}
    />
  );
}

function TurnedOff({ was, facts }: { was?: MailForm; facts?: MailFacts }) {
  if (!was) return null;
  if (!was.host) return <><b>Email is not set up yet.</b> Nobody gets invitations, alerts or reports by email. {WAITS}</>;
  if (!facts?.waiting) return <><b>Email is turned off.</b> {WAITS}</>;
  return <><b>Email is turned off.</b> {plural(facts.waiting, "email waits", "emails wait")}. Each one is dropped after {plural(facts.kept_days, "day")}.</>;
}

/** Why emails do not arrive, and what to do about it. */
function troubleOf(was: MailForm | undefined, facts: MailFacts | undefined) {
  if (!was?.enabled) return null;
  if (facts?.not_sent_in_a_row) {
    return (
      <>
        <b>{sayInARow(facts.not_sent_in_a_row)}.</b> {facts.reason} {whatToDo(facts.failure)} Each email is tried {plural(facts.attempts, "time")}, then not again. People still see it in their Inbox.
      </>
    );
  }
  return was.tls_mode === "none" && was.username ? <><b>The password is sent without protection.</b> Choose a protected connection, if the mail server has one.</> : null;
}

/** Whoever reads this page, as the first choice. */
function useMe(): PickItem | undefined {
  const email = useAuthStore((s) => (s.user?.unverified_email ? undefined : s.user?.email))?.toLowerCase();
  const name = useName(email);
  return email ? { id: email, name: name ?? email, email, detail: name && email } : undefined;
}

function TryIt({ on, dirty }: { on: boolean; dirty: boolean }) {
  const me = useMe();
  const mine = me?.id;
  const [to, setTo] = useState<string | null>(null);
  const [missing, setMissing] = useState("");
  const test = useMailTest();
  const source = usePeopleSource({ accept: outsider, placeholder: "Search people, or type an address", hint: "Someone who is not in the portal? Type the whole address." });
  const { reset } = test;
  // What a test said was about the settings of then.
  useEffect(() => { if (dirty) reset(); }, [dirty, reset]);
  useEffect(() => { if (mine) setTo((now) => now ?? mine); }, [mine]);
  const send = () => {
    if (to) test.mutate(to);
    else setMissing("Choose who gets the test.");
  };
  const reason = on ? dirty && "Save first. The test uses what is saved." : "Email is turned off.";
  return (
    <Beside title="Try it">
      <PickOneField label="Send a test to" required missing="Choose who gets the test." error={missing} source={source} known={me && [me]} value={to} onChange={(next) => { setTo(next); setMissing(""); reset(); }} />
      <TurnedOffBy to={to} />
      <div><Button type="button" variant="outline" busy={test.isPending && "Sending…"} reason={reason || undefined} onClick={send}>Send the test</Button></div>
      <div role="status">{test.data && <Taken to={test.data.to} />}{test.error && <NotTaken err={test.error} />}</div>
    </Beside>
  );
}

function TurnedOffBy({ to }: { to: string | null }) {
  const { data } = useMailTurnedOff(to);
  return data?.opted_out ? <p className="text-xs text-muted-foreground">Has turned email off. A test is sent all the same.</p> : null;
}

const Taken = ({ to }: { to: string }) => (
  <>
    <Said ok>The mail server took it for <Named email={to} />.</Said>
    <p className="text-xs text-muted-foreground">Look for it there, in the spam folder too.</p>
  </>
);

function NotTaken({ err }: { err: Error }) {
  const { why, act } = sayMailFailure(err);
  return (
    <>
      <Said><b>Not sent.</b> {why}</Said>
      {act && <p>{act}</p>}
    </>
  );
}

function LastWeek({ facts, failed }: { facts?: MailFacts; failed: boolean }) {
  const { sent = 0, not_sent = 0, last_sent_at, last_not_sent_at } = facts ?? {};
  const line = (id: string, title: string, at: string | undefined) => ({ id, title, text: at && <>The last one <When at={at} /></> });
  return (
    <Beside title="The last 7 days" failed={failed}>
      {sent + not_sent === 0 ? <p>No email was sent.</p> : <Lines lines={[line("sent", `${sent} sent`, last_sent_at), not_sent ? line("not", `${not_sent} not sent`, last_not_sent_at) : line("not", "None refused", undefined)]} />}
    </Beside>
  );
}

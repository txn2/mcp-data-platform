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
    if (on) toast({ text: "Saved. Send a test email to check the settings." });
  };
  return (
    <Section
      of={{ ...s, section: { ...section, onSave } }}
      title="Email"
      about="The mail server that sends invitations, alerts and reports."
      actions={<GoTo to={PLACES.deliveryHistory} variant="outline">Open Delivery history</GoTo>}
      note={!was?.enabled && !s.form?.enabled && <TurnedOff was={was} facts={s.facts} />}
      trouble={troubleOf(was, s.facts)}
      side={<>{!section.still && <TryIt on={Boolean(was?.enabled)} dirty={s.dirty} />}<LastWeek facts={s.facts} failed={s.factsFailed} /></>}
    >
      {(form) => (
        <>
          <SettingsGroup>
            <Setting {...s.setting("enabled")} wide>
              <SwitchField {...s.on("enabled")} help={`When this is off, the platform sends no email. ${WAITS}`} />
            </Setting>
          </SettingsGroup>
          <MailServer s={s} form={form} />
          <SettingsGroup title="Sender">
            <Setting {...s.setting("from")}>
              <TextField {...s.on("from")} kind="email" required={form.enabled} max={254} example="platform@example.com" help="Your mail server must allow this address." />
            </Setting>
            <Setting {...s.setting("from_name")}>
              <TextField {...s.on("from_name")} max={80} help="The name people see next to the address." />
              <span className="text-xs text-muted-foreground wrap-anywhere">Shown as: <b>{form.from_name.trim() || form.from || "the address"}</b>{form.from_name.trim() && form.from && ` <${form.from}>`}</span>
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
        <div onBlur={tidyHost}><TextField {...s.on("host")} required={form.enabled} max={253} example="mail.example.com" check={hostProblem} help="Your email provider can tell you this." /></div>
      </Setting>
      <Setting {...s.setting("tls_mode")} wide>
        <RadioField {...s.on("tls_mode")} onChange={protect} required beside options={[...PROTECTION]} />
      </Setting>
      <Setting {...s.setting("port")}>
        <NumberField {...s.on("port")} required plain min={1} max={65_535} example="587" also={(n) => portProblem(n, form.tls_mode)} help="587 for STARTTLS, 465 for TLS. Some providers use a different port." />
      </Setting>
      <Setting {...s.setting("username")}>
        <TextField {...s.on("username")} max={254} help="Leave empty if the server does not require a sign-in." />
      </Setting>
      {(form.username.trim() || form.stored) && (
        <Setting {...s.setting("password")} says={form.stored ? "Saved" : "Not set"}>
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
  const stored = at ? `Changed ${sayWhen(new Date(at))}${by ? ` by ${name}` : ""}` : "The password is hidden";
  return (
    <SecretField
      {...s.on("password")}
      required={again || form.password !== null}
      stored={form.stored && !again && stored}
      help={again ? "The server was changed. Enter the password again, because the saved password is not sent to another server." : "The password is not shown again after you save it."}
    />
  );
}

function TurnedOff({ was, facts }: { was?: MailForm; facts?: MailFacts }) {
  if (!was) return null;
  if (!was.host) return <><b>Email is not set up yet.</b> Invitations, alerts and reports are not sent. {WAITS}</>;
  if (!facts?.waiting) return <><b>Email is turned off.</b> {WAITS}</>;
  return <><b>Email is turned off.</b> {plural(facts.waiting, "email is waiting", "emails are waiting")}. Each one is deleted after {plural(facts.kept_days, "day")}.</>;
}

/** Why emails do not arrive, and what to do about it. */
function troubleOf(was: MailForm | undefined, facts: MailFacts | undefined) {
  if (!was?.enabled) return null;
  if (facts?.not_sent_in_a_row) {
    return (
      <>
        <b>{sayInARow(facts.not_sent_in_a_row)}.</b> {facts.reason} {whatToDo(facts.failure)} Each email is tried {plural(facts.attempts, "time")}. The notification still appears in the Inbox.
      </>
    );
  }
  return was.tls_mode === "none" && was.username ? <><b>The connection is not encrypted.</b> The password can be read in transit. Choose STARTTLS or TLS if your mail server supports it.</> : null;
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
  const source = usePeopleSource({ accept: outsider, placeholder: "Search people or enter an address", hint: "For someone without an account, enter the full address." });
  const { reset } = test;
  // What a test said was about the settings of then.
  useEffect(() => { if (dirty) reset(); }, [dirty, reset]);
  useEffect(() => { if (mine) setTo((now) => now ?? mine); }, [mine]);
  const send = () => {
    if (to) test.mutate(to);
    else setMissing("Choose a recipient.");
  };
  const reason = on ? dirty && "Save your changes before you send a test." : "Email is turned off.";
  return (
    <Beside title="Test email">
      <PickOneField label="Recipient" required missing="Choose a recipient." error={missing} source={source} known={me && [me]} value={to} onChange={(next) => { setTo(next); setMissing(""); reset(); }} />
      <TurnedOffBy to={to} />
      <div><Button type="button" variant="outline" busy={test.isPending && "Sending…"} reason={reason || undefined} onClick={send}>Send test email</Button></div>
      <div role="status">{test.data && <Taken to={test.data.to} />}{test.error && <NotTaken err={test.error} />}</div>
    </Beside>
  );
}

function TurnedOffBy({ to }: { to: string | null }) {
  const { data } = useMailTurnedOff(to);
  return data?.opted_out ? <p className="text-xs text-muted-foreground">This person turned off email. The test is sent anyway.</p> : null;
}

const Taken = ({ to }: { to: string }) => (
  <>
    <Said ok>The test was sent to <Named email={to} />.</Said>
    <p className="text-xs text-muted-foreground">If it does not arrive, check the spam folder.</p>
  </>
);

function NotTaken({ err }: { err: Error }) {
  const { why, act } = sayMailFailure(err);
  return (
    <>
      <Said><b>The test could not be sent.</b> {why}</Said>
      {act && <p>{act}</p>}
    </>
  );
}

function LastWeek({ facts, failed }: { facts?: MailFacts; failed: boolean }) {
  const { sent = 0, not_sent = 0, last_sent_at, last_not_sent_at } = facts ?? {};
  const line = (id: string, title: string, at: string | undefined) => ({ id, title, text: at && <>Last email: <When at={at} /></> });
  return (
    <Beside title="Last 7 days" failed={failed}>
      {sent + not_sent === 0 ? <p>No emails were sent.</p> : <Lines lines={[line("sent", `${sent} sent`, last_sent_at), not_sent ? line("not", `${not_sent} not sent`, last_not_sent_at) : line("not", "All delivered", undefined)]} />}
    </Beside>
  );
}

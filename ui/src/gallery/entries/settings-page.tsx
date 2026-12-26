import { useState } from "react";

import { RadioField, SwitchField } from "@/components/ui/choice-field";
import { Button } from "@/components/ui/button";
import { SideCard } from "@/components/ui/detail-parts";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NumberField } from "@/components/ui/quantity-field";
import { SecretField } from "@/components/ui/secret-field";
import { SettingsPage } from "@/components/ui/settings";
import { SettingsSection, type SettingsSectionProps } from "@/components/ui/settings-section";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { TextField } from "@/components/ui/text-field";
import { changesOf, type Risk, type SettingField, type SettingsGroupOf } from "@/lib/settings";
import { toast } from "@/lib/toast";
import { LONG_WORD, type GalleryEntry } from "../types";

const wait = () => new Promise<void>((done) => setTimeout(done, 500));

interface Mail { on: boolean; host: string; how: string; port: number | null; user: string; password: string | null; name: string }

const HOW = [
  { value: "tls", label: "Protected after connecting", help: "STARTTLS. Usually port 587." },
  { value: "ssl", label: "Protected from the start", help: "TLS. Usually port 465." },
  { value: "none", label: "Not protected", help: "The password and every message can be read on the way. Usually port 25." },
];
const sayHow = (v: string) => HOW.find((h) => h.value === v)?.label ?? v;
const FIELDS: SettingField<Mail>[] = [
  { id: "on", label: "Send email" },
  { id: "host", label: "Server" },
  { id: "how", label: "Connection", say: sayHow },
  { id: "port", label: "Port" },
  { id: "user", label: "Sign-in name" },
  { id: "password", label: "Password", secret: true },
  { id: "name", label: "Sender name" },
];
const SAVED: Mail = { on: true, host: "mail.example.com", how: "tls", port: 587, user: "platform@example.com", password: null, name: "Data platform" };
const DAY = 86_400_000;

const risksOf = (was: Mail, now: Mail): Risk[] => [
  ...(was.on && !now.on ? [{ title: "Turn off email?", text: "Nobody gets invitations, alerts or reports by email until it is on again. 38 emails were sent in the last 7 days.", act: "Turn it off" }] : []),
  ...(was.how !== "none" && now.how === "none" ? [{ title: "Send the password without protection?", text: "Anyone between this platform and the mail server can read the password and every message.", act: "Save it anyway" }] : []),
];

function MailFields({ v, set, fromFile, refused }: { v: Mail; set: (part: Partial<Mail>) => void; fromFile?: boolean; refused?: string }) {
  return (
    <>
      <SettingsGroup>
        <Setting id="on" label="Send email" says={v.on ? "On" : "Off"} wide>
          <SwitchField label="Send email" help="When this is off, nobody gets invitations, alerts or reports by email." value={v.on} onChange={(on) => set({ on })} />
        </Setting>
      </SettingsGroup>
      <SettingsGroup title="Mail server">
        <Setting id="host" label="Server" says={v.host} fromFile={fromFile}>
          <TextField label="Server" required help="Ask your email administrator." error={refused} max={253} value={v.host} onChange={(host) => set({ host })} />
        </Setting>
        <Setting id="how" label="Connection" says={sayHow(v.how)} fromFile={fromFile} wide>
          <RadioField label="Connection" required beside value={v.how} onChange={(how) => set({ how })} options={HOW} />
        </Setting>
        <Setting id="port" label="Port" says={String(v.port ?? "Not set")} now="Your email provider may ask for another." usual={v.port === 587 ? undefined : { says: "587", onUse: () => set({ port: 587 }) }}>
          <NumberField label="Port" required min={1} max={65535} value={v.port} onChange={(port) => set({ port })} />
        </Setting>
        <Setting id="user" label="Sign-in name" says={v.user || "Not set"}>
          <TextField label="Sign-in name" help="Leave empty if the server has no sign-in." value={v.user} onChange={(user) => set({ user })} />
        </Setting>
        <Setting id="password" label="Password" says="Stored">
          <SecretField label="Password" stored="Changed 3 months ago by Priya Shah" value={v.password} onChange={(password) => set({ password })} />
        </Setting>
      </SettingsGroup>
      <SettingsGroup title="What people see">
        <Setting id="name" label="Sender name" says={v.name || "Not set"} inFile={fromFile}>
          <TextField label="Sender name" max={80} value={v.name} onChange={(name) => set({ name })} />
        </Setting>
      </SettingsGroup>
    </>
  );
}

interface EmailProps extends Partial<SettingsSectionProps> {
  start?: Partial<Mail>;
  fails?: boolean;
  fromFile?: boolean;
  refused?: string;
}

function Email({ start, fails, fromFile, refused, ...rest }: EmailProps) {
  const [was, setWas] = useState(SAVED);
  const [now, setNow] = useState<Mail>({ ...SAVED, ...start });
  return (
    <SettingsSection
      title="Email"
      about="How this platform sends email: invitations, alerts and reports."
      saved={{ at: new Date(Date.now() - 15 * DAY).toISOString(), by: "Jordan Lee" }}
      within
      changes={changesOf(FIELDS, was, now)}
      risks={risksOf(was, now)}
      onSave={async () => {
        await wait();
        if (fails) throw new Error("the connection dropped");
        const next = { ...now, password: null };
        setWas(next);
        setNow(next);
      }}
      onDiscard={() => {
        const had = now;
        setNow(was);
        return () => setNow({ ...had, password: null });
      }}
      {...rest}
    >
      <MailFields v={now} set={(part) => setNow((v) => ({ ...v, ...part }))} fromFile={fromFile} refused={refused} />
    </SettingsSection>
  );
}

function Clashing() {
  const [open, setOpen] = useState(true);
  const done = () => setOpen(false);
  return <Email start={{ port: 2525 }} clash={open ? { by: "Jordan Lee", at: new Date(Date.now() - 60_000).toISOString(), changes: [{ label: "Port", theirs: "465", mine: "2525" }, { label: "Connection", theirs: "Protected from the start" }], onMine: done, onTheirs: done } : undefined} />;
}

const plainItem = (label: string) => ({ id: label, label });
const GROUPS: SettingsGroupOf[] = [
  { title: "Delivery", items: [
    { id: "Email", label: "Email", settings: FIELDS.map((f) => ({ id: f.id, label: f.label, words: f.id === "host" ? "smtp mail" : undefined })) },
    { ...plainItem("Channels"), trouble: "One channel does not deliver" },
    { ...plainItem("Delivery history"), elsewhere: true },
    { ...plainItem("General feedback"), trouble: "A new post reaches nobody" },
  ] },
  { title: "Alerts", items: ["Approvals", "Knowledge review", "Webhooks"].map(plainItem) },
  { title: "Content", items: [{ ...plainItem("Sites"), settings: [{ id: "big", label: "Largest file" }, { id: "domain", label: "Domain", words: "address", way: "Press “Add a domain” to see it." }] }, plainItem("Embed hosts")] },
];

function Whole() {
  const [at, setAt] = useState("Email");
  return (
    <SettingsPage groups={GROUPS} current={at} onGo={(id) => (id === "Delivery history" ? toast({ text: "This would open “Delivery history”." }) : setAt(id))}>
      {at === "Email" ? <Email /> : <Other key={at} title={at} />}
    </SettingsPage>
  );
}

function Other({ title }: { title: string }) {
  const [was, setWas] = useState<{ big: number | null }>({ big: 64 });
  const [now, setNow] = useState(was);
  return (
    <SettingsSection title={title} within changes={changesOf([{ id: "big", label: "Largest file" }], was, now)} onDiscard={() => setNow(was)} onSave={async () => { await wait(); setWas(now); }}>
      <SettingsGroup>
        <Setting id="big" label="Largest file" says={`${now.big} MB`} now="The largest today is 41 MB.">
          <NumberField label="Largest file" unit="MB" required min={1} value={now.big} onChange={(big) => setNow({ big })} />
        </Setting>
      </SettingsGroup>
    </SettingsSection>
  );
}

const box = (show: () => React.ReactNode) => () => <div className="w-full max-w-160">{show()}</div>;

export const settingsPage: GalleryEntry = {
  id: "settings-page",
  title: "Settings pages",
  covers: ["label", "settings", "settings-section", "settings-setting"],
  use: "For values that change how the platform works for everybody. A section is saved as a whole, since its values often work only together.",
  avoid: "Not for the facts of one thing: change them on its own page. Not for a switch that must work at once: use the switch field.",
  specimens: [
    { name: "All settings", show: () => <div className="w-full"><Whole /></div> },
    { name: "Changed, not saved", show: box(() => <Email start={{ port: 2525, name: "Store reports", host: `${LONG_WORD}.example.com` }} />) },
    { name: "A save that fails", show: box(() => <Email start={{ name: "Store reports" }} fails />) },
    { name: "Refused after saving", show: box(() => <Email start={{ host: "mial.example.com" }} refused="No mail server answers at this name. Check the spelling." />) },
    { name: "Changes that affect many people", show: box(() => <Email start={{ on: false, how: "none" }} />) },
    { name: "Somebody else saved meanwhile", show: box(() => <Clashing />) },
    { name: "Something is wrong, and some values come from the configuration file", show: box(() => <Email trouble={<b>The last email could not be sent</b>} fromFile />) },
    { name: "Cards beside the settings", show: () => <div className="w-full"><Email saved={null} actions={<Button variant="outline">Open Delivery history</Button>} side={<SideCard><h2 className="font-semibold">The last 7 days</h2><p>38 sent</p></SideCard>} note={<><b>Jordan Lee made the same change a minute ago.</b> There is nothing left to save.</>} /></div> },
    { name: "A list whose entries are saved one by one", show: box(() => <SettingsSection title="Channels" about="Places where alerts are posted." within actions={<Button>Add a channel</Button>}><SettingsGroup title="1 channel"><p>store-ops</p></SettingsGroup></SettingsSection>) },
    { name: "Only to look at", show: box(() => <Email still="Only an administrator can change these." />) },
    { name: "Nowhere to save", show: box(() => <Email still="Nothing here can be changed. This platform has no database to save settings in. Whoever installed the platform can add one." />) },
    { name: "The name of a box that is not one of the shared fields", show: () => <div className="grid w-full max-w-80 gap-1.5"><Label htmlFor="to">Send a test email to</Label><Input id="to" type="email" /></div> },
    { name: "Loading", show: box(() => <Email load="loading" />) },
    { name: "Did not load", show: box(() => <Email load="failed" onAgain={() => {}} />) },
  ],
};

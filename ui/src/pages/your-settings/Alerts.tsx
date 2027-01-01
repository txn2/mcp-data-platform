import { useId } from "react";

import { useAlertSettings, useTestAlert, type AlertSettings, type QuietHours } from "@/api/portal/hooks/desktop";
import type { EmailCategory } from "@/api/portal/hooks/notifications";
import { Button } from "@/components/ui/button";
import { ChecksField, SwitchField } from "@/components/ui/choice-field";
import { Input } from "@/components/ui/input";
import { Note } from "@/components/ui/say";
import { homeZone } from "@/lib/fieldTime";
import { clockOf, listed } from "@/lib/scheduleWords";
import { KINDS } from "./kinds";
import { Part } from "./Part";
import { SaveNote } from "./saves";
import { useAlertChoices } from "./useAlertChoices";

/** What is worth interrupting somebody for. The rest is in the Inbox and in emails. */
const ALERTING: EmailCategory[] = ["mention", "chat", "assigned", "comment", "approval", "message", "share", "script_run"];
const OPTIONS = ALERTING.map((id) => {
  const kind = KINDS.flatMap((g) => g.kinds).find((k) => k.id === id)!;
  return { value: id, label: kind.name, help: kind.what };
});

/** What the desktop app alerts to, and when it stays quiet (#3606). */
export function Alerts() {
  const query = useAlertSettings();
  return (
    <Part id="alerts" title="Desktop alerts" about="Plexara Desktop shows these alerts on your computer while it is open. Everything also stays in your Inbox." query={query} rows={6}>
      {(data) => <Choices settings={data} />}
    </Part>
  );
}

function Choices({ settings }: { settings: AlertSettings }) {
  const { now, saves, put, quiet } = useAlertChoices(settings);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <div>
        <ChecksField label="Alert me about" value={now.kinds} onChange={(kinds) => put("kinds", kinds)} options={OPTIONS} />
        <SaveNote save={saves.kinds} />
      </div>
      <div className="grid gap-2 border-t pt-3.5">
        <SwitchField label="Quiet hours" help="No alerts during these hours, every day." value={now.quiet.on} onChange={(on) => quiet({ on })} />
        {now.quiet.on && <Hours of={now.quiet} onChange={quiet} />}
        <SaveNote save={saves.quiet} />
      </div>
      <div className="grid gap-2 border-t pt-3.5">
        <SwitchField label="Show the message in the alert" help="When this is off, an alert says only who wrote." value={now.show_message} onChange={(on) => put("show_message", on, (was) => (was ? "On" : "Off"))} />
        <SaveNote save={saves.show_message} />
      </div>
      <Test />
    </div>
  );
}

function Hours({ of, onChange }: { of: QuietHours; onChange: (change: Partial<QuietHours>) => void }) {
  const here = homeZone();
  const same = of.from === of.to;
  return (
    <div className="grid justify-items-start gap-1.5">
      <div className="flex flex-wrap gap-x-4 gap-y-2">
        <Time label="From" value={of.from} onChange={(from) => onChange({ from })} />
        <Time label="Until" value={of.to} onChange={(to) => onChange({ to })} />
      </div>
      {same && <p role="alert" className="text-xs text-destructive">Both times are the same, so there are no quiet hours. Change one of them.</p>}
      <p className="text-xs text-muted-foreground">
        These times are in {clockOf(of.zone)}.
        {of.zone !== here && <> This device uses {clockOf(here)}. <Button type="button" variant="link" size="text" onClick={() => onChange({ zone: here })}>Use {clockOf(here)}</Button></>}
      </p>
    </div>
  );
}

/** A time of day. A half-typed one is not a value, so it is not saved. */
function Time({ label, value, onChange }: { label: string; value: string; onChange: (value: string) => void }) {
  const id = useId();
  return (
    <span className="grid gap-1">
      <label htmlFor={id} className="text-xs text-muted-foreground">{label}</label>
      <Input id={id} type="time" required value={value} className="w-32" onChange={(e) => { if (e.target.value) onChange(e.target.value); }} />
    </span>
  );
}

function Test() {
  const test = useTestAlert();
  const to = test.data?.sent_to;
  return (
    <div className="grid justify-items-start gap-2 border-t pt-3.5">
      <Button type="button" variant="outline" busy={test.isPending && "Sending…"} onClick={() => test.mutate()}>Send a test</Button>
      <div role="status" className="empty:hidden">
        {to && to.length > 0 && !test.isPending && <Note title={`A test alert was sent to ${listed(to)}.`}>If you do not see it, allow notifications from Plexara Desktop in the settings of that computer.</Note>}
        {to?.length === 0 && !test.isPending && <Note tone="warn" title="No test alert was sent.">Plexara Desktop is not open on any of your computers. Open it and send the test again.</Note>}
        {test.isError && <Note tone="error" title="The test alert could not be sent.">Try again in a moment.</Note>}
      </div>
    </div>
  );
}

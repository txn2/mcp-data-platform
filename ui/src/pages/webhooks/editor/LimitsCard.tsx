import * as React from "react";

import { ListField, RadioField, SegmentField } from "@/components/ui/choice-field";
import { FormFold } from "@/components/ui/form-fold";
import { PickOneField } from "@/components/ui/picker";
import { DurationField, NumberField, SizeField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { SIZE, sayQuantity } from "@/lib/quantity";
import { plural, sayCount } from "@/lib/values";
import { usePersonas } from "@/pages/settings/section/personas";
import { useSourceEditor } from "./context";
import { DAY, kindOf, USUAL, USUAL_DATABASE, USUAL_MAILBOX, type Draft } from "./draft";
import { Card, useNumbers } from "./parts";

const KB = 1024;
const MB = KB * KB;
const MILLION = 1_000_000;

/** Files go to the library of the administrators, or of one persona. It cannot be changed later. */
function WhoFinds() {
  const { draft: { config: { persona } }, config } = useSourceEditor();
  const { source } = usePersonas();
  const one = typeof persona === "string";
  return (
    <>
      <SegmentField label="Access to the files in Resources" help="This cannot be changed later." value={one ? "persona" : "admins"} options={[{ value: "admins", label: "Administrators" }, { value: "persona", label: "Persona" }]} onChange={(v) => config({ persona: v === "persona" ? "" : undefined })} />
      {one && <PickOneField label="Persona" required missing="Choose a persona." source={source} value={persona || null} known={source.items} onChange={(v) => config({ persona: v ?? "" })} />}
    </>
  );
}

const EVERY = [1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30, 60];
const sayEvery = (minutes: number) => (minutes === 60 ? "Every hour" : minutes === 1 ? "Every minute" : `Every ${minutes} minutes`);
const EVERY_LIST = EVERY.map((n) => ({ value: String(n), label: sayEvery(n) }));

const SEARCH = [
  { value: "default", label: "Default of the portal" }, { value: "full", label: "Content and details" },
  { value: "metadata", label: "Details only" }, { value: "none", label: "Not included in search" },
];

const daysOf = ({ config: { compacted_retention_days: days } }: Draft) => (days === undefined ? USUAL.compacted_retention_days : days);

function HowLong() {
  const { draft, start, isNew, config } = useSourceEditor();
  const days = daysOf(draft);
  const was = daysOf(start) || Infinity;
  const ever = days === 0;
  // Back to a number: the one that was saved, or the usual one.
  const back = was === Infinity ? USUAL.compacted_retention_days : was;
  return (
    <>
      <RadioField label="Retention" required value={ever ? "ever" : "days"} options={[{ value: "days", label: "Limited number of days", help: "Older events are deleted." }, { value: "ever", label: "Unlimited" }]} onChange={(v) => config({ compacted_retention_days: v === "ever" ? 0 : back })} />
      {!ever && <NumberField label="Days" required min={1} max={36_500} example="400" value={days} onChange={(v) => config({ compacted_retention_days: v })} />}
      {!isNew && !ever && days !== null && days > 0 && days < was && <Note tone="warn" title={`Events older than ${plural(days, "day")} are deleted after you save.`}>Deleted events cannot be restored.</Note>}
    </>
  );
}

function Files() {
  const { draft: { config: c }, isNew, config } = useSourceEditor();
  const number = useNumbers();
  return (
    <>
      {isNew && <WhoFinds />}
      <ListField
        label="Create a file of the events" required options={EVERY_LIST} value={String(c.compact_every_minutes ?? USUAL.compact_every_minutes)} onChange={(v) => number("config", "compact_every_minutes").onChange(Number(v))}
        help="Events can be queried as soon as they arrive. With a shorter interval, automations that wait for a file start sooner."
      />
      <HowLong />
      <DurationField label="Keep the original events for" required min={DAY} max={3650 * DAY} units={["d", "w"]} example="1 day" help="No events are lost after this time. The files contain all events." {...number("config", "raw_retention_days", DAY)} also={(v) => (v % DAY ? "Enter a whole number of days." : "")} />
      <ListField label="Search in files" required options={SEARCH} value={c.index ?? "default"} onChange={(v) => config({ index: v === "default" ? undefined : (v as "full") })} help="Applies to files created from now on." />
    </>
  );
}

function RequestLimits() {
  const { draft: { config: { rate_limit_per_minute: rate, rate_limit_burst: burst } }, config } = useSourceEditor();
  const number = useNumbers();
  // 0 is no limit, which an empty field says too.
  const [typed, setTyped] = React.useState(rate || null);
  return (
    <>
      <SizeField label="Maximum request size" required min={1} max={64 * MB} units={["KB", "MB"]} example="1 MB" help="Larger requests are rejected." {...number("config", "max_body_bytes")} />
      <NumberField label="Rate limit (requests per minute)" min={1} max={MILLION} example="600" empty="No limit" help="Each server applies the limit separately." value={typed} onChange={(v) => { setTyped(v); config({ rate_limit_per_minute: v ?? undefined }); }} />
      {rate ? <NumberField label="Burst" min={1} max={MILLION} example="100" empty="None" help="The number of requests that can exceed the rate limit for a short time." value={burst || null} onChange={(v) => config({ rate_limit_burst: v ?? undefined })} /> : null}
      <NumberField label="Maximum waiting events" required min={1} max={MILLION} example="50,000" help="If more events are waiting on a server, new requests are rejected until some are saved." {...number("config", "buffer_limit")} />
      <DurationField label="Save waiting events every" required min={0.001} max={60} units={["s", "m"]} example="1 second" {...number("config", "flush_max_interval_ms", 0.001)} />
      <NumberField label="Or when this many are waiting" required min={1} max={MILLION} example="5,000" {...number("config", "flush_max_events")} />
    </>
  );
}

const LARGEST_MAIL = 1000 * MB;

function MessageLimits() {
  const number = useNumbers();
  return (
    <>
      <SizeField label="Maximum text size per message" required min={1} max={LARGEST_MAIL} units={["KB", "MB"]} example="10 MB" help="For larger messages, the text and the attachments are loaded separately." {...number("imap", "max_message_bytes")} />
      <SizeField label="Maximum attachment size" required min={1} max={LARGEST_MAIL} units={["KB", "MB"]} example="25 MB" help="Larger attachments are listed with name and size but are not saved. The upload limit of the portal also applies." {...number("imap", "max_attachment_bytes")} />
      <SizeField label="Maximum total size per message" required min={1} max={2 * LARGEST_MAIL} units={["MB", "GB"]} example="100 MB" help="Attachments above this limit are listed but not saved." {...number("imap", "max_total_bytes")} />
    </>
  );
}

function RowLimits() {
  const { draft } = useSourceEditor();
  const number = useNumbers();
  const outbox = draft.config.postgres?.mode !== "notify";
  return (
    <>
      {outbox && <DurationField label="Check the table every" required min={1} max={3600} units={["s", "m", "h"]} example="30 seconds" help="The database notifies the portal about new rows. This check finds rows without a notification." {...number("postgres", "poll_seconds")} />}
      <SizeField label="Maximum event size" required min={1} max={MB} units={["KB", "MB"]} example="64 KB" help={outbox ? "Larger events are rejected, and their rows are deleted." : "Larger requests are rejected."} {...number("postgres", "max_payload_bytes")} />
    </>
  );
}

const size = (bytes: number | null | undefined, usual: number) => sayQuantity(bytes ?? usual, SIZE);

/** What holds while the settings are folded away. */
function sayAll(draft: Draft, isNew: boolean, nameOf: (persona: string) => string): string {
  const { config: c } = draft;
  const days = daysOf(draft);
  const persona = c.persona ? `The files are available to the persona ${nameOf(c.persona)}.` : "The files are available to administrators.";
  const limits = {
    http: `Requests up to ${size(c.max_body_bytes, USUAL.max_body_bytes)}${c.rate_limit_per_minute ? `, ${sayCount(c.rate_limit_per_minute)} per minute` : ""}.`,
    imap: `Attachments up to ${size(c.imap?.max_attachment_bytes, USUAL_MAILBOX.max_attachment_bytes)}.`,
    postgres: `Events larger than ${size(c.postgres?.max_payload_bytes, USUAL_DATABASE.max_payload_bytes)} are rejected.`,
    form: "",
  }[kindOf(draft)];
  const kept = days === 0 ? "without a time limit" : `for ${plural(days ?? 0, "day")}`;
  return [`A file ${sayEvery(c.compact_every_minutes ?? USUAL.compact_every_minutes).toLowerCase()}. Events are kept ${kept}.`, isNew && persona, limits].filter(Boolean).join(" ");
}

/** Limits, files and how long they are kept. The usual ones are fine for most, so they are folded away. */
export function LimitsCard({ open }: { open?: boolean }) {
  const { draft, isNew, kind } = useSourceEditor();
  const { nameOf } = usePersonas();
  return (
    <Card title={kind === "http" ? "Limits, files and retention" : "Files and retention"}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
        <p className="text-muted-foreground">{sayAll(draft, isNew, nameOf)}</p>
        <FormFold label="Settings" open={open}>
          <Files />
          {kind === "http" && <RequestLimits />}
          {kind === "imap" && <MessageLimits />}
          {kind === "postgres" && <RowLimits />}
        </FormFold>
      </div>
    </Card>
  );
}

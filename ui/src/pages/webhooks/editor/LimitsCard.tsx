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
      <SegmentField label="Who finds the files in Resources" help="It cannot be changed later." value={one ? "persona" : "admins"} options={[{ value: "admins", label: "Administrators" }, { value: "persona", label: "A persona" }]} onChange={(v) => config({ persona: v === "persona" ? "" : undefined })} />
      {one && <PickOneField label="Persona" required missing="Choose a persona." source={source} value={persona || null} known={source.items} onChange={(v) => config({ persona: v ?? "" })} />}
    </>
  );
}

const EVERY = [1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30, 60];
const sayEvery = (minutes: number) => (minutes === 60 ? "Every hour" : minutes === 1 ? "Every minute" : `Every ${minutes} minutes`);
const EVERY_LIST = EVERY.map((n) => ({ value: String(n), label: sayEvery(n) }));

const SEARCH = [
  { value: "default", label: "What is set for the whole portal" }, { value: "full", label: "Their content and their details" },
  { value: "metadata", label: "Their details only" }, { value: "none", label: "Nothing: they are left out" },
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
      <RadioField label="Keep the events" required value={ever ? "ever" : "days"} options={[{ value: "days", label: "For a number of days", help: "Then they are deleted." }, { value: "ever", label: "For ever" }]} onChange={(v) => config({ compacted_retention_days: v === "ever" ? 0 : back })} />
      {!ever && <NumberField label="Days" required min={1} max={36_500} example="400" value={days} onChange={(v) => config({ compacted_retention_days: v })} />}
      {!isNew && !ever && days !== null && days > 0 && days < was && <Note tone="warn" title={`Events older than ${plural(days, "day")} are deleted after you save.`}>They cannot be brought back.</Note>}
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
        label="Make a file of the events" required options={EVERY_LIST} value={String(c.compact_every_minutes ?? USUAL.compact_every_minutes)} onChange={(v) => number("config", "compact_every_minutes").onChange(Number(v))}
        help="Events can be queried as soon as they arrive. Automations that wait for a file start sooner with a shorter time."
      />
      <HowLong />
      <DurationField label="Also keep the events as they arrived, for" required min={DAY} max={3650 * DAY} units={["d", "w"]} example="1 day" help="Nothing is lost afterwards. The files have all events." {...number("config", "raw_retention_days", DAY)} also={(v) => (v % DAY ? "Type whole days." : "")} />
      <ListField label="Search finds the files by" required options={SEARCH} value={c.index ?? "default"} onChange={(v) => config({ index: v === "default" ? undefined : (v as "full") })} help="It counts for files made from now on." />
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
      <SizeField label="Largest request" required min={1} max={64 * MB} units={["KB", "MB"]} example="1 MB" help="A larger one is refused." {...number("config", "max_body_bytes")} />
      <NumberField label="Requests in a minute" min={1} max={MILLION} example="600" empty="No limit" help="Each server counts for itself." value={typed} onChange={(v) => { setTyped(v); config({ rate_limit_per_minute: v ?? undefined }); }} />
      {rate ? <NumberField label="More at once" min={1} max={MILLION} example="100" empty="None" help="How many may arrive at the same moment before the limit counts." value={burst || null} onChange={(v) => config({ rate_limit_burst: v ?? undefined })} /> : null}
      <NumberField label="Events that may wait" required min={1} max={MILLION} example="50,000" help="If more wait on a server, new requests are refused until some are saved." {...number("config", "buffer_limit")} />
      <DurationField label="Save the waiting events every" required min={0.001} max={60} units={["s", "m"]} example="1 second" {...number("config", "flush_max_interval_ms", 0.001)} />
      <NumberField label="Or as soon as this many wait" required min={1} max={MILLION} example="5,000" {...number("config", "flush_max_events")} />
    </>
  );
}

const LARGEST_MAIL = 1000 * MB;

function MessageLimits() {
  const number = useNumbers();
  return (
    <>
      <SizeField label="Most text of one message" required min={1} max={LARGEST_MAIL} units={["KB", "MB"]} example="10 MB" help="A larger message is read in parts: first the text, then each attachment." {...number("imap", "max_message_bytes")} />
      <SizeField label="Largest attachment" required min={1} max={LARGEST_MAIL} units={["KB", "MB"]} example="25 MB" help="A larger one is listed with its name and size, and not saved. The same goes for one over the upload limit of the portal." {...number("imap", "max_attachment_bytes")} />
      <SizeField label="Most of one message in all" required min={1} max={2 * LARGEST_MAIL} units={["MB", "GB"]} example="100 MB" help="Attachments that do not fit are listed and not saved." {...number("imap", "max_total_bytes")} />
    </>
  );
}

function RowLimits() {
  const { draft } = useSourceEditor();
  const number = useNumbers();
  const outbox = draft.config.postgres?.mode !== "notify";
  return (
    <>
      {outbox && <DurationField label="Also look into the table every" required min={1} max={3600} units={["s", "m", "h"]} example="30 seconds" help="The database tells the portal about new rows. This finds the ones that it did not hear about." {...number("postgres", "poll_seconds")} />}
      <SizeField label="Largest event" required min={1} max={MB} units={["KB", "MB"]} example="64 KB" help={outbox ? "A larger one is refused, and its row is deleted too." : "A larger one is refused."} {...number("postgres", "max_payload_bytes")} />
    </>
  );
}

const size = (bytes: number | null | undefined, usual: number) => sayQuantity(bytes ?? usual, SIZE);

/** What holds while the settings are folded away. */
function sayAll(draft: Draft, isNew: boolean, nameOf: (persona: string) => string): string {
  const { config: c } = draft;
  const days = daysOf(draft);
  const persona = c.persona ? `The persona ${nameOf(c.persona)} finds the files.` : "Administrators find the files.";
  const limits = {
    http: `Requests up to ${size(c.max_body_bytes, USUAL.max_body_bytes)}${c.rate_limit_per_minute ? `, ${sayCount(c.rate_limit_per_minute)} in a minute` : ""}.`,
    imap: `Attachments up to ${size(c.imap?.max_attachment_bytes, USUAL_MAILBOX.max_attachment_bytes)}.`,
    postgres: `Events larger than ${size(c.postgres?.max_payload_bytes, USUAL_DATABASE.max_payload_bytes)} are refused.`,
    form: "",
  }[kindOf(draft)];
  const kept = days === 0 ? "for ever" : `for ${plural(days ?? 0, "day")}`;
  return [`A file ${sayEvery(c.compact_every_minutes ?? USUAL.compact_every_minutes).toLowerCase()}. Events are kept ${kept}.`, isNew && persona, limits].filter(Boolean).join(" ");
}

/** Limits, files and how long they are kept. The usual ones are fine for most, so they are folded away. */
export function LimitsCard({ open }: { open?: boolean }) {
  const { draft, isNew, kind } = useSourceEditor();
  const { nameOf } = usePersonas();
  return (
    <Card title={kind === "http" ? "Limits, files, and how long they are kept" : "Files, and how long they are kept"}>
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

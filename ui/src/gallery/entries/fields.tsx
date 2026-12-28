import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { CheckField, ChecksField, ListField, RadioField, RadioMark, RowRadio, SegmentField, SwitchField, TilesField } from "@/components/ui/choice-field";
import { DateField, DateTimeField } from "@/components/ui/date-field";
import { OpenFields, SaveBar } from "@/components/patterns/SaveBar";
import { Form, type OpenField } from "@/components/ui/form";
import { FormFold } from "@/components/ui/form-fold";
import { DurationField, NumberField, SizeField } from "@/components/ui/quantity-field";
import { OnceValue, SecretField } from "@/components/ui/secret-field";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { TickLine } from "@/components/ui/tick-line";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

/** Holds a field's value, as its page would. */
function Held<T>({ start, children }: { start: T; children: (value: T, set: (v: T) => void) => ReactNode }) {
  const [value, set] = useState(start);
  return <div className="w-full max-w-md">{children(value, set)}</div>;
}

const nothing = () => {};
const DAY = 86_400;

function Whole() {
  const [name, setName] = useState("");
  const [mail, setMail] = useState("");
  const [wait, setWait] = useState<number | null>(30);
  const [sent, setSent] = useState(false);
  return (
    <Form className="w-full max-w-md" aria-label="New endpoint" onSubmit={() => setSent(true)}>
      <TextField label="Name" required max={80} example="Weekly sales" help="Others see it in lists." value={name} onChange={setName} />
      <TextField label="Contact" kind="email" required example="team@example.com" value={mail} onChange={setMail} />
      <DurationField label="Longest wait" required min={5} max={300} units={["s", "m"]} value={wait} onChange={setWait} />
      <div className="flex gap-2"><Button type="submit">Save</Button><Button type="button" variant="ghost">Cancel</Button></div>
      {sent && <p role="status">Saved</p>}
    </Form>
  );
}

/** An editor that says at its end what is still missing, with fields that few need folded away. */
function Editor() {
  const [name, setName] = useState("");
  const [line, setLine] = useState("old");
  const [port, setPort] = useState("");
  const [open, setOpen] = useState<OpenField[]>([]);
  const [sent, setSent] = useState(false);
  return (
    <Form className="w-full max-w-md" aria-label="New mail server" onOpenFields={setOpen} onSubmit={() => setSent(true)}>
      <TextField label="Server" required example="mail.example.com" value={name} onChange={setName} />
      <RadioField label="Secure line" value={line} onChange={setLine} check={(v) => (v === "old" ? "Choose a line that the server still answers on." : "")} options={[{ value: "old", label: "The old one" }, { value: "tls", label: "TLS" }]} />
      <FormFold label="More options" about="For a server in your own network."><TextField label="Port" required value={port} onChange={setPort} /></FormFold>
      <OpenFields title="Before you can save:" fields={open} />
      {sent && <p role="status">Added</p>}
      <SaveBar add="Add server" isNew dirty={name !== ""} busy={false} changes={[]} open={open} onCancel={nothing} />
    </Form>
  );
}

function Taking() {
  const [on, setOn] = useState(false);
  const [busy, setBusy] = useState(false);
  const change = (v: boolean) => {
    setOn(v);
    setBusy(true);
    setTimeout(() => setBusy(false), 600);
  };
  return <div className="w-full max-w-md"><SwitchField label="Take requests" help="Works at once. All requests are refused while this is off." value={on} busy={busy} onChange={change} /></div>;
}

function Ticks() {
  const [on, setOn] = useState(["Assets"]);
  return (
    <div className="grid w-full max-w-xs gap-2">
      {["Assets", "Files", "Prompts"].map((l) => (
        <TickLine key={l} label={l} checked={on.includes(l)} onTurn={(v) => setOn(v ? [...on, l] : on.filter((x) => x !== l))} />
      ))}
      <TickLine label="Name" note="always shown" checked disabled />
    </div>
  );
}

export const fields: GalleryEntry = {
  id: "fields",
  title: "Form fields",
  covers: ["form", "form-fold", "field", "text-field", "quantity-field", "choice-field", "date-field", "secret-field", "input", "textarea", "select", "tick-line"],
  use: "Every value a person enters. The help under the label says what to enter and what will happen. An error appears on leaving the field and gives a value that would work.",
  avoid: "What the platform holds many of, such as people, connections or tables, is chosen with a picker. A switch works at once, so in a form with a Save button use a checkbox.",
  specimens: [
    { name: "A whole form", show: () => <Whole /> },
    { name: "A long editor", show: () => <Editor /> },
    { name: "Boxes that work at once", show: () => <Ticks /> },
    {
      name: "Text",
      show: () => (
        <>
          <Held start="Weekly sales">{(v, set) => <TextField label="Title" max={80} help="Others see it in lists." value={v} onChange={set} />}</Held>
          <Held start={LONG_NAME}>{(v, set) => <TextField label="A long title" max={120} value={v} onChange={set} />}</Held>
          <Held start={LONG_WORD}>{(v, set) => <TextField label="Address" prefix="https://portal.example.com/hooks/" value={v} onChange={set} />}</Held>
          <Held start="">{(v, set) => <TextAreaField label="Description" max={400} value={v} onChange={set} />}</Held>
          <Held start={'{\n  "store": "Harbor Street"\n}'}>{(v, set) => <TextAreaField label="Values, as JSON" code rows={4} value={v} onChange={set} />}</Held>
        </>
      ),
    },
    {
      name: "Off, and refused",
      show: () => (
        <>
          <Held start="weekly-sales">{(v, set) => <TextField label="Identifier" reason="It cannot change once other things use it." value={v} onChange={set} />}</Held>
          <Held start="Weekly sales">{(v, set) => <TextField label="Display name" error="Another automation has this name. Choose a different one." value={v} onChange={set} />}</Held>
          <Held start="">{(v, set) => <TextAreaField label="Reason" required missing="Say why. The person who asked reads this." value={v} onChange={set} />}</Held>
        </>
      ),
    },
    {
      name: "Numbers, lengths of time and sizes",
      show: () => (
        <>
          <Held<number | null> start={25}>{(v, set) => <NumberField label="Rows on a page" min={1} max={500} unit="rows" value={v} onChange={set} />}</Held>
          <Held<number | null> start={null}>{(v, set) => <NumberField label="Critical, connections" short="Critical at" empty="Off" min={1} max={100} unit="% of the most allowed" unitBelow also={(n) => (n < 80 ? "Critical has to be higher than the warning, 80%." : "")} value={v} onChange={set} />}</Held>
          <Held<number | null> start={3 * DAY}>{(v, set) => <DurationField label="Keep for" min={3600} max={90 * DAY} units={["h", "d", "w"]} example="30 days" value={v} onChange={set} />}</Held>
          <Held<number | null> start={25 * 1024 ** 2}>{(v, set) => <SizeField label="Largest file" min={1024 ** 2} max={2 * 1024 ** 3} units={["MB", "GB"]} value={v} onChange={set} />}</Held>
        </>
      ),
    },
    {
      name: "Choices",
      show: () => (
        <>
          <Held start={false}>{(v, set) => <CheckField label="Use the newest version" needed="Say yes to the newest version. Only that one can run." value={v} onChange={set} />}</Held>
          <Held start={true}>{(v, set) => <CheckField label="Tell the owner when it fails" help="One message for each failure." value={v} onChange={set} />}</Held>
          <Held<string[]> start={["get"]}>{(v, set) => <ChecksField label="Methods" required options={[{ value: "get", label: "GET" }, { value: "post", label: "POST" }, { value: "delete", label: "DELETE", reason: "The connection only reads." }]} value={v} onChange={set} />}</Held>
          <Held<string[]> start={[]}>{(v, set) => <ChecksField label="Kinds" options={[{ value: "page", label: "Pages", end: 214 }, { value: "table", label: "Tables", end: 1840 }]} value={v} onChange={set} />}</Held>
          <Held<"team" | "all" | "some" | null> start="team">
            {(v, set) => (
              <RadioField
                label="Visible to"
                required
                value={v}
                onChange={set}
                options={[
                  { value: "team", label: "The project’s team", help: "Everyone who can open the project." },
                  { value: "all", label: "Everyone signed in" },
                  { value: "some", label: "Only the people you name" },
                ]}
                under={{ some: <span>A picker for people goes here.</span> }}
              />
            )}
          </Held>
          <Held<"day" | "week"> start="day">{(v, set) => <SegmentField label="Group by" value={v} onChange={set} options={[{ value: "day", label: "Day" }, { value: "week", label: "Week" }]} />}</Held>
          <Held<string | null> start={null}>{(v, set) => <ListField label="First day of the week" value={v} onChange={set} options={["Monday", "Saturday", "Sunday"].map((d) => ({ value: d, label: d }))} />}</Held>
          <Taking />
          <Held<"rows" | "tiles"> start="tiles">{(v, set) => <TilesField label="Shown as" value={v} onChange={set} options={[{ value: "rows", label: "Rows", drawing: <span className="grid w-10 gap-1">{[1, 2, 3].map((n) => <span key={n} className="h-1.5 rounded-sm bg-current" />)}</span> }, { value: "tiles", label: "Pictures", drawing: <span className="grid w-10 grid-cols-2 gap-1">{[1, 2, 3, 4].map((n) => <span key={n} className="h-3 rounded-sm bg-current" />)}</span> }]} />}</Held>
          <Held start="new">{(v, set) => <ul aria-label="Asset to keep" className="divide-y rounded-md border">{[["new", "Weekly sales by store"], ["old", LONG_NAME]].map(([id, name]) => <li key={id} className="flex items-center gap-2 p-2"><RowRadio name="keep" label={`Keep “${name}”`} checked={v === id} onChoose={() => set(id!)} /><span className="min-w-0 wrap-anywhere">{name}</span></li>)}</ul>}</Held>
          <Held<boolean> start>{(v, set) => <div className="flex items-center justify-between gap-3 border-y py-2"><b>Weekly sales</b><SwitchField alone label="Weekly sales, on or off" value={v} onChange={set} /></div>}</Held>
          <Held start="now">{(v, set) => <Table><TableHeader><TableRow><TableHead>Emails</TableHead><TableHead>At once</TableHead><TableHead>No email</TableHead></TableRow></TableHeader><TableBody><TableRow><TableCell>Shares</TableCell>{["now", "off"].map((m) => <TableCell key={m}><RadioMark name="shares" label={`Shares: ${m === "now" ? "At once" : "No email"}`} checked={v === m} onChoose={() => set(m)} /></TableCell>)}</TableRow></TableBody></Table>}</Held>
        </>
      ),
    },
    {
      name: "Days and times",
      show: () => (
        <>
          <Held start="2026-12-24">{(v, set) => <DateField label="Due" value={v} onChange={set} />}</Held>
          <Held start="2026-07-01T09:00">{(v, set) => <DateTimeField label="Starts" required zone="Asia/Kolkata" value={v} onChange={set} />}</Held>
          <Held start="2026-03-08T02:30">{(v, set) => <DateTimeField label="On a night the clocks change" required zone="America/Chicago" value={v} onChange={set} />}</Held>
        </>
      ),
    },
    {
      name: "Secrets",
      show: () => (
        <>
          <Held<string | null> start={null}>{(v, set) => <SecretField label="Password" required min={8} stored="Set by Priya Shah on December 3" value={v} onChange={set} />}</Held>
          <Held<string | null> start="">{(v, set) => <SecretField label="Signing key" required stored={false} value={v} onChange={set} />}</Held>
          <div className="w-full max-w-md"><OnceValue label="New key" value={`example-key-${LONG_WORD}`} help="Give it to the program that calls this address." /></div>
          <Held start="">{() => <SecretField label="Certificate" lines stored={false} reason="Only administrators can change this." value="" onChange={nothing} />}</Held>
        </>
      ),
    },
  ],
};

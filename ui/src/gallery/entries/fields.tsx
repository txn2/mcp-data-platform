import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { CheckField, ChecksField, ListField, RadioField, SegmentField, SwitchField } from "@/components/ui/choice-field";
import { DateField, DateTimeField } from "@/components/ui/date-field";
import { Form } from "@/components/ui/form";
import { DurationField, NumberField, SizeField } from "@/components/ui/quantity-field";
import { OnceValue, SecretField } from "@/components/ui/secret-field";
import { TextAreaField, TextField } from "@/components/ui/text-field";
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

export const fields: GalleryEntry = {
  id: "fields",
  title: "Form fields",
  covers: ["form", "field", "text-field", "quantity-field", "choice-field", "date-field", "secret-field", "input", "textarea", "select"],
  use: "Every value a person enters. The help under the label says what to enter and what will happen. An error appears on leaving the field and gives a value that would work.",
  avoid: "What the platform holds many of, such as people, connections or tables, is chosen with a picker. A switch works at once, so in a form with a Save button use a checkbox.",
  specimens: [
    { name: "A whole form", show: () => <Whole /> },
    {
      name: "Text",
      show: () => (
        <>
          <Held start="Weekly sales">{(v, set) => <TextField label="Title" max={80} help="Others see it in lists." value={v} onChange={set} />}</Held>
          <Held start={LONG_NAME}>{(v, set) => <TextField label="A long title" max={120} value={v} onChange={set} />}</Held>
          <Held start={LONG_WORD}>{(v, set) => <TextField label="Address" prefix="https://portal.example.com/hooks/" value={v} onChange={set} />}</Held>
          <Held start="">{(v, set) => <TextAreaField label="Description" max={400} value={v} onChange={set} />}</Held>
        </>
      ),
    },
    {
      name: "Off, and refused",
      show: () => (
        <>
          <Held start="weekly-sales">{(v, set) => <TextField label="Identifier" reason="It cannot change once other things use it." value={v} onChange={set} />}</Held>
          <Held start="Weekly sales">{(v, set) => <TextField label="Display name" error="Another automation has this name. Choose a different one." value={v} onChange={set} />}</Held>
        </>
      ),
    },
    {
      name: "Numbers, lengths of time and sizes",
      show: () => (
        <>
          <Held<number | null> start={25}>{(v, set) => <NumberField label="Rows on a page" min={1} max={500} unit="rows" value={v} onChange={set} />}</Held>
          <Held<number | null> start={3 * DAY}>{(v, set) => <DurationField label="Keep for" min={3600} max={90 * DAY} units={["h", "d", "w"]} example="30 days" value={v} onChange={set} />}</Held>
          <Held<number | null> start={25 * 1024 ** 2}>{(v, set) => <SizeField label="Largest file" min={1024 ** 2} max={2 * 1024 ** 3} units={["MB", "GB"]} value={v} onChange={set} />}</Held>
        </>
      ),
    },
    {
      name: "Choices",
      show: () => (
        <>
          <Held start={true}>{(v, set) => <CheckField label="Tell the owner when it fails" help="One message for each failure." value={v} onChange={set} />}</Held>
          <Held<string[]> start={["get"]}>{(v, set) => <ChecksField label="Methods" required options={[{ value: "get", label: "GET" }, { value: "post", label: "POST" }, { value: "delete", label: "DELETE", reason: "The connection only reads." }]} value={v} onChange={set} />}</Held>
          <Held<"team" | "all" | "some" | null> start="team">
            {(v, set) => (
              <RadioField
                label="Who can open it"
                required
                value={v}
                onChange={set}
                options={[
                  { value: "team", label: "The project’s team", help: "Everyone who can open the project." },
                  { value: "all", label: "Everyone who signs in" },
                  { value: "some", label: "Only the people you name" },
                ]}
                under={{ some: <span>A picker for people goes here.</span> }}
              />
            )}
          </Held>
          <Held<"day" | "week"> start="day">{(v, set) => <SegmentField label="Group by" value={v} onChange={set} options={[{ value: "day", label: "Day" }, { value: "week", label: "Week" }]} />}</Held>
          <Held<string | null> start={null}>{(v, set) => <ListField label="First day of the week" value={v} onChange={set} options={["Monday", "Saturday", "Sunday"].map((d) => ({ value: d, label: d }))} />}</Held>
          <Taking />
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
          <Held start="">{() => <SecretField label="Certificate" lines stored={false} reason="Only an administrator can change this." value="" onChange={nothing} />}</Held>
        </>
      ),
    },
  ],
};

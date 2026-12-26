import { useState } from "react";

import type { PromptRow, PromptScope } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { RadioField, type Option } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { usePersonaSource } from "@/pages/secrets/sources";
import { plural } from "@/lib/values";
import { quoted, subject, titleOf } from "../parts/words";
import { ReadAgain, ToRead, useReading, versionsRead, type Reading } from "./Reading";
import { useBulk } from "./useBulk";
import { personasOf, sayStopped } from "./words";

function options(rows: PromptRow[]): Option<PromptScope>[] {
  const one = rows.length === 1;
  const leaves = rows.some((r) => r.scope !== "personal");
  return [
    { value: "global", label: "Everyone" },
    { value: "persona", label: "People with certain personas" },
    { value: "personal", label: one ? "Only its owner" : "Only the owner of each", help: leaves && one ? "It leaves the library. Other people can no longer run it." : undefined },
  ];
}

/** Whether giving a prompt to others puts a text in front of them that nobody approved for them: a draft, or one that is its owner's alone. */
const toReadFirst = (p: PromptRow) => p.status === "draft" || p.scope === "personal";

/** Whether giving it to others also approves it: an outdated or replaced one stays that. */
const becomesApproved = (p: PromptRow) => p.status === "draft" || (p.scope === "personal" && p.status === "approved");

const givesToOthers = (scope: PromptScope | "") => scope === "global" || scope === "persona";

/** Which of several prompts stay as they are when the others go to more people. */
function sayStay(rows: PromptRow[]): string {
  const stay = rows.filter(toReadFirst);
  if (stay.length === 0) return "";
  if (stay.length === 1) return `${quoted(titleOf(stay[0]!))} does not change, because its text has to be read first. Change it alone to read it.`;
  return `${plural(stay.length, "prompt")} do not change, because their texts have to be read first. Change each one alone to read it.`;
}

/** What else the choice changes, under the fields. */
function sayEffect(rows: PromptRow[], scope: PromptScope | ""): string {
  if (!givesToOthers(scope)) return "";
  if (rows.length > 1) return sayStay(rows);
  const row = rows[0]!;
  const answers = row.request && row.request.kind !== "text" ? "This also answers the request." : "";
  return [becomesApproved(row) && "It becomes part of the library, approved by you.", answers, sayStopped(row)].filter(Boolean).join(" ");
}

const sameNames = (a: string[], b: string[]) => a.length === b.length && a.every((name) => b.includes(name));

/** Whether a prompt is for these people already. */
const isSame = (p: PromptRow | undefined, scope: PromptScope | "", personas: string[]) => p?.scope === scope && (scope !== "persona" || sameNames(personas, p.personas));

/** Why prompts cannot go to others from here: a text that has to be read first is not here. */
function whyNot(rows: PromptRow[], approves: boolean, read: PromptRow | undefined) {
  if (rows.length > 1) return rows.every(toReadFirst) && "Each of them has to be read first.";
  return approves && !read && "Its text is not here to read yet.";
}

/** What a choice means: whether it changes anything, gives the prompts to others, approves a text by that, and why it cannot be saved. */
function choiceOf(rows: PromptRow[], scope: PromptScope | "", personas: string[], read: PromptRow | undefined) {
  const only = rows.length === 1 ? rows[0] : undefined;
  const same = isSame(only, scope, personas);
  const gives = givesToOthers(scope);
  const approves = gives && only !== undefined && toReadFirst(read ?? only);
  return { same, dirty: !same && scope !== "", gives, approves, not: gives && whyNot(rows, approves, read) };
}

/** What is chosen. Several start without a choice, since they can differ. */
function usePeople(rows: PromptRow[], read: PromptRow | undefined) {
  const only = rows.length === 1 ? rows[0] : undefined;
  const [scope, setScope] = useState<PromptScope | "">(only?.scope ?? "");
  const [personas, setPersonas] = useState<string[]>(only?.personas ?? []);
  return { scope, setScope, personas, setPersonas, ...choiceOf(rows, scope, personas, read) };
}
type People = ReturnType<typeof usePeople>;

/** What is said once it is changed. */
function sayNow(on: PromptRow[], { scope, personas }: People, personaOf: (name: string) => string): string {
  if (scope === "personal") return `Only ${on.length === 1 ? "its owner" : "the owners"} can use ${subject(on)} now`;
  const stopped = on.length === 1 ? sayStopped(on[0]!) : "";
  return `${scope === "global" ? "Everyone" : `People with ${personasOf(personas, personaOf)}`} can use ${subject(on)} now${stopped && `. ${stopped}`}`;
}

const argsOf = ({ scope, personas, gives }: People, rows: PromptRow[], reading: Reading) =>
  ({ scope, personas: scope === "persona" ? personas : [], ...(gives && { versions: versionsRead(rows, reading) }) });

function Fields({ rows, people: { scope, setScope, personas, setPersonas } }: { rows: PromptRow[]; people: People }) {
  const source = usePersonaSource();
  return (
    <>
      <RadioField label="People" required value={scope as PromptScope} onChange={setScope} options={options(rows)} />
      {scope === "persona" && <PickManyField label="Personas" required missing="Choose at least one persona." source={source} value={personas} onChange={setPersonas} />}
      <p role="status" className="text-muted-foreground empty:hidden">{sayEffect(rows, scope)}</p>
    </>
  );
}

/** Says who can use prompts: everyone, some personas, or only the owner. A draft, or a prompt that only its owner has, is read before it goes to others. */
export function PeopleSheet({ rows, personaOf, onClose, onDone }: { rows: PromptRow[]; personaOf: (name: string) => string; onClose: () => void; onDone: () => void }) {
  const { run, busy, error, reset } = useBulk(onDone);
  const only = rows.length === 1 ? rows[0] : undefined;
  const reading = useReading(only);
  const people = usePeople(rows, reading.prompt);
  const save = () => {
    if (people.same) return onClose();
    void run({ action: "people", rows, args: argsOf(people, rows, reading), did: "changed", said: (on) => sayNow(on, people, personaOf) }).catch(() => {});
  };
  const cancel = <Button type="button" variant="outline" onClick={onClose}>Cancel</Button>;
  const sheet = { open: true, kind: "small" as const, title: only ? "Who can use it?" : "Who can use them?", about: subject(rows), onClose, dirty: people.dirty, busy };
  if (people.gives && reading.newer) return <ReadAgain {...sheet} footer={cancel} reading={reading} error={error} onGoOn={reset} />;
  return (
    <Sheet
      {...sheet}
      onSubmit={save}
      failure={error && `It was not saved: ${error.message}`}
      footer={<>{cancel}<Button type="submit" reason={people.not} busy={busy && "Saving…"}>Save</Button></>}
    >
      <Fields rows={rows} people={people} />
      {people.approves && <ToRead reading={reading} />}
    </Sheet>
  );
}

import * as React from "react";
import { IdCard } from "lucide-react";

import { readKey, useChangeKey, useKeyNameTaken, useKeyPersonas, useMakeKey, type ApiKey } from "@/api/admin/hooks/apiKeys";
import { useName } from "@/api/portal/hooks/names";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { Button } from "@/components/ui/button";
import { ListField, RadioField, SegmentField, type Option } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { nameOf, sayUse } from "@/lib/peopleWords";
import type { PickItem, PickSource } from "@/lib/picker";
import { addressItem, usePeopleSource } from "@/lib/pickerPeople";
import { useRoleSource } from "@/lib/pickerRoles";
import { useDebounced } from "@/lib/useDebounced";
import { changesOf, differences, draftOf, endDay, isLater, NEW_KEY, previewOf, wishOf, type EndChoice, type KeyDraft } from "./draft";
import { KeyEffect } from "./KeyEffect";
import { endsText } from "./words";

interface FieldsProps {
  d: KeyDraft;
  set: (part: Partial<KeyDraft>) => void;
}

/** A new key. Its value is shown when it is made. */
export function NewKey({ owner, onClose, onMade }: { /** Whose it is to be, where that is known. */ owner?: string; onClose: () => void; onMade: (made: { key: ApiKey; value: string }) => void }) {
  const [start] = React.useState<KeyDraft>(() => (owner ? { ...NEW_KEY, whose: "person", owner } : NEW_KEY));
  const [d, setD] = React.useState(start);
  const make = useMakeKey();
  const set = (part: Partial<KeyDraft>) => setD({ ...d, ...part });
  return (
    <Sheet
      open
      title="New key"
      onClose={onClose}
      dirty={d !== start}
      busy={make.isPending}
      onSubmit={() => make.mutate(wishOf(d), { onSuccess: onMade })}
      failure={make.error && `The key was not made: ${make.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={make.isPending && "Making…"}>{make.isError ? "Try again" : "Make the key"}</Button></>}
    >
      <NameAndOwner d={d} set={set} />
      <Purpose d={d} set={set} />
      <Rights d={d} set={set} />
      <Ends d={d} set={set} />
    </Sheet>
  );
}

/** Changes a key. Its value, its name and its owner stay. */
export function ChangeKey({ k, onClose }: { k: ApiKey; onClose: () => void }) {
  const [d, setD] = React.useState(() => draftOf(k));
  const change = useChangeKey();
  const first = useSavedFirst({ start: k, read: () => readKey(k.name), differ: differences, onTheirs: (theirs) => setD(draftOf(theirs)) });
  const wish = changesOf(first.based, d);
  const dirty = Object.keys(wish).length > 0;
  const save = () => {
    if (!dirty) return onClose();
    return change.mutate({ key: first.based, wish }, { onSuccess: onClose, onError: (e) => void first.caught(e).then((clash) => clash && change.reset()) });
  };
  return (
    <Sheet
      open
      title="Change the key"
      about={k.label}
      onClose={onClose}
      dirty={dirty}
      busy={change.isPending}
      onSubmit={save}
      failure={first.note ?? (change.error && `The key was not changed: ${change.error.message}`)}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={first.note ? "Choose first which values to keep." : undefined} busy={change.isPending && "Saving…"}>Save</Button></>}
    >
      <Purpose d={d} set={(part) => setD({ ...d, ...part })} />
      <Rights d={d} set={(part) => setD({ ...d, ...part })} k={first.based} />
      <Ends d={d} set={(part) => setD({ ...d, ...part })} k={first.based} />
    </Sheet>
  );
}

/** Somebody who was chosen before the form opened, by name. */
function useKnown(email: string | null): PickItem[] {
  const name = useName(email ?? undefined);
  return email ? [{ id: email, name: name ?? email, email, detail: name && email }] : [];
}

function NameAndOwner({ d, set }: FieldsProps) {
  const taken = useKeyNameTaken(useDebounced(d.name.trim(), 300));
  const people = usePeopleSource({}, { confirmedOnly: true });
  const known = useKnown(d.owner);
  return (
    <>
      <TextField label="Name" required max={100} example="nightly-export" help="Name the program that will use it: letters, numbers, dots, dashes and underscores, no spaces. It cannot be changed later." value={d.name} onChange={(name) => set({ name })} error={taken} />
      <SegmentField
        label="It belongs to"
        value={d.whose}
        onChange={(whose) => set({ whose })}
        options={[{ value: "program", label: "A program" }, { value: "person", label: "A person" }]}
        help={d.whose === "person" ? "What it does counts as done by this person." : "It has access of its own. Right for imports and other automatic work."}
      />
      {d.whose === "person" && <PickOneField label="Person" required source={people} missing="Choose a person." help="Only people who have signed in can have a key." known={known} value={d.owner} onChange={(owner) => set({ owner })} />}
    </>
  );
}

function Purpose({ d, set }: FieldsProps) {
  const people = usePeopleSource({ accept: (text) => addressItem(text, "Not a user here"), placeholder: "Search people, or type an address" });
  const known = useKnown(d.contact);
  return (
    <>
      <TextAreaField label="What it is for" max={500} example="Loads the files of the suppliers at night" value={d.description} onChange={(description) => set({ description })} />
      {d.whose === "program" && <PickOneField label="Who to ask about it" source={people} help="Whom to ask about this key. It does not act for them." known={known} value={d.contact} onChange={(contact) => set({ contact })} />}
    </>
  );
}

function usePersonaSource(): PickSource {
  const { data, isError, refetch } = useKeyPersonas();
  return {
    word: ["persona", "personas"], placeholder: "Search personas", loading: !data && !isError, failed: isError, onRetry: () => void refetch(),
    items: data?.map((p) => ({ id: p.name, name: p.display_name, words: p.name, icon: IdCard, detail: whatItGives(p), reason: p.role ? undefined : "No role gives only this one" })),
  };
}

const whatItGives = ({ role, access }: NonNullable<ReturnType<typeof useKeyPersonas>["data"]>[number]) => {
  if (!role) return undefined;
  return access.nothing ? "It is for external people, so it has no tools" : sayUse(access);
};

function Rights({ d, set, k }: FieldsProps & { k?: ApiKey }) {
  const roles = useRoleSource();
  const personas = usePersonaSource();
  const ask = useDebounced(previewOf(d), 200);
  const effect = <KeyEffect ask={ask} now={k?.access} />;
  const pickRoles = (help?: string) => <PickManyField label="Roles" required source={roles} missing="Choose at least one role." max={50} help={help} value={d.roles} onChange={(next) => set({ roles: next })} />;
  if (d.whose === "person") {
    return (
      <>
        <RadioField
          label="What it can do"
          value={d.as}
          onChange={(as) => set({ as })}
          options={[
            { value: "owner", label: "The same as its owner", help: "It follows them: when they lose something, the key loses it too." },
            { value: "own", label: "Something else", help: "Choose roles only for this key." },
          ]}
          under={{ own: pickRoles(`They replace the roles of ${k?.owner ? nameOf(k.owner) : "its owner"}. The key can then also do things that its owner cannot.`) }}
        />
        {effect}
      </>
    );
  }
  return (
    <>
      <SegmentField label="What it can do" value={d.by} onChange={(by) => set({ by })} options={[{ value: "persona", label: "Like a persona" }, { value: "roles", label: "By roles" }]} />
      {d.by === "persona" ? <PickOneField label="Persona" required source={personas} missing="Choose a persona." value={d.persona} onChange={(persona) => set({ persona })} /> : pickRoles()}
      {effect}
    </>
  );
}

const ENDS: Option<EndChoice>[] = [
  { value: "24h", label: "24 hours" }, { value: "7d", label: "7 days" }, { value: "30d", label: "30 days" }, { value: "90d", label: "90 days" }, { value: "1y", label: "1 year" }, { value: "day", label: "On a day" }, { value: "never", label: "Never" },
];

function Ends({ d, set, k }: FieldsProps & { k?: ApiKey }) {
  const options = k ? [{ value: "keep" as const, label: `No change (${k.expires_at ? endsText(k) : "never"})` }, ...ENDS] : ENDS;
  const day = endDay(d.ends);
  return (
    <>
      <ListField label="Ends" value={d.ends} onChange={(ends) => set({ ends })} options={options} help={day && `On ${day}. After that, the program needs a new key.`} />
      {d.ends === "day" && <DateField label="Last day" required value={d.day} onChange={(next) => set({ day: next })} check={(v) => (isLater(v) ? "" : "Choose a day after today.")} />}
      {d.ends === "never" && <Note tone="warn" title="It works until someone deletes it.">If it is copied by someone else, nothing stops them.</Note>}
    </>
  );
}

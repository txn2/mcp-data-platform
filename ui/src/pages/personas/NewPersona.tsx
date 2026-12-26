import * as React from "react";

import { useAccessRoles } from "@/api/admin/hooks/personaRoles";
import { useCreatePersona, useNameAvailable, type NewPersona as Body, type PersonaFor, type PersonaRow } from "@/api/admin/hooks/personaPages";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { listed, quoted } from "@/lib/peopleWords";
import { useRoleSource } from "@/lib/pickerRoles";
import { toast } from "@/lib/toast";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";
import { usePersonaSource } from "./sources";
import { FOR, FORS, referencesOf, shortNameOf } from "./words";

export const MAX_NAME = 100;
export const MAX_DESCRIPTION = 500;
const MAX_SHORT = 60;

type Like = Pick<PersonaRow, "name" | "display_name" | "description" | "for">;

interface Draft extends Omit<Body, "from" | "name"> {
  /** Typed by the person. Until then it follows the name. */
  short: string | null;
  from: string | null;
}

const EMPTY: Draft = { display_name: "", short: null, description: "", for: "internal", from: null, roles: [] };
const draftOf = (like?: Like): Draft => (like ? { ...EMPTY, display_name: `Copy of ${like.display_name}`.slice(0, MAX_NAME), description: like.description, for: like.for, from: like.name } : EMPTY);

const wrongShort = (name: string) => (/^[a-z0-9][a-z0-9-]*$/.test(name) ? "" : "Use only lowercase letters, numbers and hyphens. Start with a letter or a number.");

function useNewPersona(like: Like | undefined, onMade: (name: string) => void) {
  const [start] = React.useState(() => draftOf(like));
  const [d, setD] = React.useState(start);
  const [fromName, setFromName] = React.useState(like?.display_name ?? "");
  const create = useCreatePersona();
  const set = (part: Partial<Draft>) => { setD({ ...d, ...part }); create.reset(); };
  const name = d.short ?? shortNameOf(d.display_name);
  const from = d.for === "external" ? null : d.from;
  const submit = () => {
    const body: Body = { name, display_name: d.display_name.trim(), description: d.description.trim(), for: d.for, from: from ?? undefined, roles: d.roles };
    create.mutate(body, {
      onSuccess: () => {
        toast({ text: `${quoted(body.display_name)} was created${from ? `, with the rules of ${quoted(fromName)}` : ""}` });
        onMade(name);
      },
    });
  };
  return { d, dirty: d !== start, set, name, from, setFromName, submit, busy: create.isPending, failed: create.error?.message };
}

/** A new persona, empty or with the rules and texts of another one. */
export function NewPersona({ like, onClose, onMade }: { like?: Like; onClose: () => void; onMade: (name: string) => void }) {
  const { d, dirty, set, name, from, setFromName, submit, busy, failed } = useNewPersona(like, onMade);
  return (
    <Sheet
      open
      title="New persona"
      onClose={onClose}
      dirty={dirty}
      busy={busy}
      onSubmit={submit}
      failure={failed && `The persona could not be created: ${failed}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Creating…"}>{failed ? "Try again" : "Create"}</Button></>}
    >
      <TextField label="Name" required max={MAX_NAME} example="Warehouse team" missing="Enter a name." help="Shown to people, for example when they share an item." value={d.display_name} onChange={(display_name) => set({ display_name })} />
      <ShortName name={name} open={d.short !== null || (d.display_name.trim() !== "" && name === "")} onOpen={() => set({ short: name })} onChange={(short) => set({ short })} />
      <LeftBehind name={name} />
      <RadioField<PersonaFor> label="Type" value={d.for} onChange={(f) => set({ for: f })} options={FORS.map((f) => ({ value: f, ...FOR[f] }))} />
      {d.for !== "external" && <StartFrom value={d.from} onChange={(id, shown) => { set({ from: id }); setFromName(shown); }} />}
      <Roles value={d.roles} onChange={(roles) => set({ roles })} />
      <TextAreaField label="Description" max={MAX_DESCRIPTION} rows={2} help="What people with this persona do." value={d.description} onChange={(description) => set({ description })} />
      {d.for === "internal" && !from && <p className="text-muted-foreground">A new persona has no tools or connections. People with it can open the portal.</p>}
    </Sheet>
  );
}

/** Whether a persona may have this short name, asked once the typing pauses. */
function useAnswer(name: string) {
  const asked = useDebounced(name, 300);
  const { data } = useNameAvailable(wrongShort(asked) ? "" : asked);
  return asked === name ? data : undefined;
}

/** What a deleted persona of this name still has. Whoever creates the new one gives it to these people, so it is said first. */
function LeftBehind({ name }: { name: string }) {
  const left = useAnswer(name)?.references;
  if (!left) return null;
  const people = left.people.length;
  const rest = referencesOf(left).map((r) => r.text);
  if (people + rest.length === 0) return null;
  const title = people > 0 ? `${plural(people, "person", "people")} had a persona with this ID and ${people === 1 ? "gets" : "get"} the new one immediately.` : "This ID was used by an earlier persona.";
  return (
    <Note tone="warn" title={title}>
      {rest.length > 0 && <>The new persona also gets what the earlier one had: {listed(rest)}. </>}
      To avoid this, choose another ID.
    </Note>
  );
}

function ShortName({ name, open, onOpen, onChange }: { name: string; open: boolean; onOpen: () => void; onChange: (name: string) => void }) {
  const answer = useAnswer(name);
  const taken = answer?.available === false ? (answer.reason ?? "Another persona already uses this name.") : "";
  if (open || taken) {
    return <TextField label="ID" required max={MAX_SHORT} code missing="Enter an ID." help="Lowercase letters, numbers and hyphens. The ID cannot be changed later." value={name} onChange={onChange} check={(v) => wrongShort(v) || taken} error={taken} />;
  }
  if (!name) return null;
  return (
    <p className="-mt-1 text-muted-foreground wrap-anywhere">
      ID in the configuration and the logs: <code className="font-mono">{name}</code>. <Button type="button" variant="link" size="text" onClick={onOpen}>Change</Button>
    </p>
  );
}

function StartFrom({ value, onChange }: { value: string | null; onChange: (value: string | null, name: string) => void }) {
  const source = usePersonaSource((p) => (p.external ? "This persona is for external people" : undefined));
  return <PickOneField label="Copy from" source={source} help="Copies the rules and instructions, but not the roles. Leave empty to start without tools and connections." value={value} onChange={(id, item) => onChange(id, item?.name ?? id ?? "")} />;
}

function Roles({ value, onChange }: { value: string[]; onChange: (roles: string[]) => void }) {
  const source = useRoleSource();
  const { data = [] } = useAccessRoles();
  const known = value.flatMap((role) => data.find((r) => r.role === role) ?? []);
  const shared = known.filter((r) => r.gives.length > 0);
  const alone = known.filter((r) => r.gives.length === 0 && r.people > 0);
  return (
    <>
      <PickManyField label="Roles" source={source} help="Everyone with one of these roles gets this persona, unless another persona has priority. You can add roles later." value={value} onChange={(roles) => onChange(roles)} />
      {alone.length > 0 && <p role="status">{listed(alone.map((r) => `${plural(r.people, "person has", "people have")} the role ${r.role}`))}.</p>}
      {shared.length > 0 && (
        <Note tone="warn" title={shared.map((r) => `${r.role} also assigns ${listed(r.gives.map((p) => quoted(p.display_name)))}.`).join(" ")}>
          People with this role can open the folder and the prompts of both. Which persona applies is set under Personas in Settings.
        </Note>
      )}
    </>
  );
}

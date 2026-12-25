import * as React from "react";

import { useAccessRoles, type AccessRole } from "@/api/admin/hooks/personaRoles";
import type { PersonaEffect, PersonaFor, PersonaPage } from "@/api/admin/hooks/personaPages";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { andMore, firstOf, listed, quoted } from "@/lib/peopleWords";
import { useRoleSource } from "@/lib/pickerRoles";
import { plural, sayCount } from "@/lib/values";
import { MAX_DESCRIPTION, MAX_NAME } from "./NewPersona";
import { PartSheet } from "./PartSheet";
import { usePersonaSource } from "./sources";
import { sayWho, useFirstPeople } from "./WhoLoses";
import { FOR, FORS } from "./words";

interface FormProps {
  p: PersonaPage;
  onClose: () => void;
}

/** Who gets and who loses it, by name, and what goes with it. */
function WhoChanges({ p, effect }: { p: PersonaPage; effect: PersonaEffect }) {
  if (effect.gain + effect.lose === 0) return <p>Everyone who has the persona keeps it, and nobody new gets it.</p>;
  const use = `${plural(p.use.tools, "tool")} and ${plural(p.use.connections, "connection")}`;
  if (effect.lose === 0) return <p className="wrap-anywhere">{sayWho(effect)} It gives {use}.</p>;
  return <Note tone="warn" title={<span className="wrap-anywhere">{sayWho(effect)}</span>}>It gives {use}. Who loses it keeps only what another persona of theirs allows. It counts from their next request.</Note>;
}

/* ---------- name, description and for whom ---------- */

const aboutOf = (p: PersonaPage) => ({ display_name: p.display_name, description: p.description, for: p.for });

export function ChangeAbout({ p, onClose }: FormProps) {
  const [d, setD] = React.useState(() => aboutOf(p));
  const now = { display_name: d.display_name.trim(), description: d.description.trim(), for: d.for };
  const parts = JSON.stringify(now) === JSON.stringify(aboutOf(p)) ? null : { about: now };
  const fors = p.administrator ? FORS.filter((f) => f === "internal") : FORS;
  return (
    <PartSheet
      p={p}
      title="Change the persona"
      parts={parts}
      asks={d.for === p.for ? null : parts}
      failed="The persona was not saved"
      said={() => "The persona is saved. It counts from each person’s next request."}
      differ={(was, theirs) => [
        ...(was.display_name === theirs.display_name ? [] : [{ label: "Name", theirs: theirs.display_name }]),
        ...(was.description === theirs.description ? [] : [{ label: "Description", theirs: theirs.description || "None" }]),
        ...(was.for === theirs.for ? [] : [{ label: "For", theirs: FOR[theirs.for].label }]),
      ]}
      onTheirs={(theirs) => setD(aboutOf(theirs))}
      onClose={onClose}
      effect={(effect) => <NewKind p={p} to={d.for} effect={effect} />}
    >
      <TextField label="Name" required max={MAX_NAME} missing="Type a name." help="People see it, for example when they share something." value={d.display_name} onChange={(display_name) => setD({ ...d, display_name })} />
      <TextAreaField label="Description" max={MAX_DESCRIPTION} rows={3} help="What these people do here." value={d.description} onChange={(description) => setD({ ...d, description })} />
      <RadioField<PersonaFor> label="For" help={p.administrator ? "The administrator persona is always for internal people." : undefined} value={d.for} onChange={(f) => setD({ ...d, for: f })} options={fors.map((f) => ({ value: f, ...FOR[f] }))} />
    </PartSheet>
  );
}

/** "Dana Reyes and Sam Ortiz become", or how many where the names are not known. */
function theyDo(names: string[], n: number, [one, many]: [string, string]): string {
  if (n === 0) return `Its people ${many}`;
  return `${names.length > 0 ? andMore(names, n) : plural(n, "person", "people")} ${n === 1 ? one : many}`;
}

/** The first of the people it is about, while they are the same as now. */
function useNamed(p: PersonaPage, { people, gain }: PersonaEffect): string[] {
  const first = useFirstPeople(p);
  return people === p.people && gain === 0 ? first : [];
}

/** What it means for its people when the persona is for others than before. */
function NewKind({ p, to, effect }: { p: PersonaPage; to: PersonaFor; effect: PersonaEffect }) {
  const who = <WhoChanges p={p} effect={effect} />;
  const names = useNamed(p, effect);
  if (to === "external") {
    const hand = effect.by_hand;
    return (
      <>
        <Note tone="warn" title={`${theyDo(names, effect.people, ["becomes", "become"])} external.`}>
          They lose every tool, connection and API, and most of the portal. They see only what is shared with them. {hand > 0 && `${plural(hand, "of them was", "of them were")} added by hand, and ${hand === 1 ? "stays" : "stay"}. `}After that, only a role can give it to someone.
        </Note>
        {effect.gain + effect.lose > 0 && who}
      </>
    );
  }
  return (
    <>
      {p.for === "external" && <Note tone="warn" title={`${theyDo(names, effect.people, ["gets", "get"])} the rules that are set for tools and the portal.`}>That is {plural(effect.use.tools, "tool")} and {plural(effect.use.connections, "connection")}. Check them before you save.</Note>}
      {to === "program" && (
        <Note tone="warn" title="This changes what is recorded, not who has it.">
          Its calls are no longer listed in Calls. Those from before are deleted, except where something was made from them.{p.people > 0 && ` The ${plural(p.people, "person", "people")} keep the persona. Give the program a persona of its own.`}
        </Note>
      )}
      {effect.gain + effect.lose > 0 && who}
    </>
  );
}

/* ---------- the roles that give it ---------- */

const sameRoles = (a: string[], b: string[]) => a.length === b.length && a.every((r) => b.includes(r));

/** What each new role gives besides, since its people can then open the folders of both. */
function AlsoGives({ p, added }: { p: PersonaPage; added: string[] }) {
  const { data = [] } = useAccessRoles();
  const others = (r: AccessRole) => r.gives.filter((g) => g.name !== p.name);
  return added.flatMap((role) => data.find((r) => r.role === role) ?? []).filter((r) => others(r).length > 0).map((r) => (
    <Note key={r.role} tone="warn" title={`${r.role} also gives ${listed(others(r).map((g) => quoted(g.display_name)))}.`}>{whichCounts(p)}</Note>
  ));
}

function whichCounts(p: PersonaPage) {
  if (!p.combined) return "Its people get the one that comes first. They can read the folder and the prompts of both.";
  return p.for === "external" ? "Its people then have only the external one." : "Its people will have both, unless one of them is for external people.";
}

export function ChangeRoles({ p, onClose }: FormProps) {
  const [roles, setRoles] = React.useState(p.roles);
  const source = useRoleSource();
  const gone = p.roles.filter((r) => !roles.includes(r));
  return (
    <PartSheet
      p={p}
      title="Roles that give it"
      parts={sameRoles(roles, p.roles) ? null : { roles }}
      failed="The roles were not saved"
      said={() => "The roles are saved"}
      differ={(was, theirs) => (sameRoles(was.roles, theirs.roles) ? [] : [{ label: "Roles", theirs: theirs.roles.join(", ") || "None" }])}
      onTheirs={(theirs) => setRoles(theirs.roles)}
      onClose={onClose}
      effect={(effect) => (
        <>
          {gone.length > 0 && <p className="wrap-anywhere">{firstOf(gone)} no longer {gone.length === 1 ? "gives" : "give"} it.</p>}
          <WhoChanges p={p} effect={effect} />
          <AlsoGives p={p} added={roles.filter((r) => !p.roles.includes(r))} />
        </>
      )}
    >
      <PickManyField label="Roles" source={source} help="Everyone who has one of these roles gets the persona, unless another one comes first." value={roles} onChange={(next) => setRoles(next)} />
    </PartSheet>
  );
}

/* ---------- its place in the order ---------- */

const beforeOf = (p: PersonaPage) => p.order[p.order.findIndex((o) => o.name === p.name) - 1]?.name ?? "";
const nameIn = (p: PersonaPage, name: string) => p.order.find((o) => o.name === name)?.display_name ?? name;

function sayOrder(was: PersonaPage) {
  return (now: PersonaPage) => {
    const more = now.people - was.people;
    if (more === 0) return "The order is saved.";
    const n = sayCount(Math.abs(more));
    const one = Math.abs(more) === 1;
    if (more > 0) return `The order is saved. ${n} more ${one ? "person has" : "people have"} the persona now.`;
    return `The order is saved. ${n} ${one ? "person fewer has" : "people fewer have"} the persona now.`;
  };
}

export function ChangeOrder({ p, onClose }: FormProps) {
  const start = beforeOf(p);
  const [where, setWhere] = React.useState<"first" | "after">(start ? "after" : "first");
  const [after, setAfter] = React.useState<string | null>(start || null);
  const source = usePersonaSource((x) => (x.name === p.name ? "It is this one" : undefined));
  const wish = where === "first" ? "" : after;
  return (
    <PartSheet
      p={p}
      small
      title="Change the order"
      parts={wish === null || wish === start ? null : { order: { after: wish } }}
      failed="The order was not saved"
      said={sayOrder(p)}
      differ={(was, theirs) => (beforeOf(was) === beforeOf(theirs) ? [] : [{ label: "Place", theirs: beforeOf(theirs) ? `After ${quoted(nameIn(theirs, beforeOf(theirs)))}` : "First of all" }])}
      onTheirs={(theirs) => { setWhere(beforeOf(theirs) ? "after" : "first"); setAfter(beforeOf(theirs) || null); }}
      onClose={onClose}
      effect={(effect) => <><WhoChanges p={p} effect={effect} /><Administrators effect={effect} /><FromFile effect={effect} /></>}
    >
      <RadioField
        label={`Where ${quoted(p.display_name)} stands`}
        value={where}
        onChange={setWhere}
        options={[
          { value: "first", label: "First of all", help: "People with one of its roles get it, unless the configuration file maps a role of theirs to another persona." },
          { value: "after", label: "After another persona", help: "People who have both get the other one." },
        ]}
        under={{ after: <PickOneField label="After" required missing="Choose a persona." source={source} value={after} onChange={(id) => setAfter(id)} /> }}
      />
    </PartSheet>
  );
}

function Administrators({ effect: { before_administrator: before, administrators_now: now, administrators_after: after } }: { effect: PersonaEffect }) {
  if (before.length === 0) return null;
  const one = before.length === 1;
  const lose = now - after;
  return (
    <Note tone="warn" title={`${listed(before.map((b) => quoted(b.display_name)))} then ${one ? "comes" : "come"} before Administrator.`}>
      An administrator who also has one of {one ? "its" : "their"} roles stops being an administrator, unless they were added by hand. {lose > 0 ? `Now that is ${sayCount(lose)} of ${sayCount(now)}.` : `Now that is none of the ${sayCount(now)}.`}
    </Note>
  );
}

/** A persona of the file whose place moves is from then on kept by the portal. */
function FromFile({ effect: { from_file: moved } }: { effect: PersonaEffect }) {
  if (moved.length === 0) return null;
  return <p className="text-muted-foreground">{listed(moved.map((m) => quoted(m.display_name)))} {moved.length === 1 ? "comes" : "come"} from the configuration file and {moved.length === 1 ? "moves" : "move"} too. From then on the version of the portal counts for {moved.length === 1 ? "it" : "them"}.</p>;
}

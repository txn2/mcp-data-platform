import * as React from "react";

import { useAccessCheck, useChangeAccess, type AccessChange, type AccessUser } from "@/api/admin/hooks/users";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { useRoleSource } from "@/lib/pickerRoles";
import { firstOf, listed, nameOf } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import { Effect } from "./Effect";
import { PersonasField } from "./PersonasField";
import { countsWhen } from "./words";

interface AddProps {
  onClose: () => void;
  onDone?: () => void;
}

/** A small window that adds something to the access of users, after saying what that does. */
function Adding({ title, about, change, version, dirty, said, onClose, onDone, children }: AddProps & {
  title: string;
  about?: string;
  /** null while nothing is chosen. */
  change: AccessChange | null;
  version?: string;
  dirty: boolean;
  said: () => string;
  children: (check: ReturnType<typeof useAccessCheck>) => React.ReactNode;
}) {
  const check = useAccessCheck(change);
  const save = useChangeAccess(said);
  const submit = () => change && save.mutate({ change, version }, { onSuccess: () => { onDone?.(); onClose(); } });
  return (
    <Sheet
      open
      kind="small"
      title={title}
      about={about}
      onClose={onClose}
      dirty={dirty}
      busy={save.isPending}
      onSubmit={submit}
      failure={save.error && `Nothing was added: ${save.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={check.data?.refused} busy={save.isPending && "Adding…"}>Add</Button></>}
    >
      {children(check)}
    </Sheet>
  );
}

/** Adds personas by hand, for one user or for several at once. */
export function AddPersonas({ users, version, has, ...rest }: AddProps & { users: AccessUser[]; version?: string; has?: string[] }) {
  const [personas, setPersonas] = React.useState<{ id: string; name: string }[]>([]);
  const one = users.length === 1 ? users[0]! : null;
  const names = listed(personas.map((p) => p.name));
  const change = personas.length ? { people: users.map((u) => u.email), add_personas: personas.map((p) => p.id) } : null;
  return (
    <Adding
      {...rest}
      title={one ? "Add personas" : `Add personas for ${plural(users.length, "user")}`}
      about={firstOf(users.map(nameOf), 4)}
      change={change}
      version={version}
      dirty={personas.length > 0}
      said={() => (one ? `${names} added for ${nameOf(one)}. ${countsWhen(one)}` : `${names} added for ${plural(users.length, "user")}`)}
    >
      {(check) => (
        <>
          <PersonasField required value={personas.map((p) => p.id)} onChange={(ids, items) => setPersonas(ids.map((id) => items.find((i) => i.id === id) ?? { id, name: id }))} has={has} help={one ? "Existing personas are kept." : "Added to the existing personas. Applies from the next request."} />
          <Effect check={check} n={users.length} none="No changes: their other personas allow the same." />
        </>
      )}
    </Adding>
  );
}

/** Adds a role as if the sign-in system had sent it. */
export function AddRole({ user, version, roles, here, ...rest }: AddProps & { user: AccessUser; version?: string; /** From the sign-in system. */ roles: string[]; here: string[] }) {
  const [role, setRole] = React.useState<string | null>(null);
  const source = useRoleSource({
    reasonOf: (r) => {
      if (here.includes(r)) return "Already added";
      return roles.includes(r) ? "Already assigned by the sign-in system" : undefined;
    },
  });
  return (
    <Adding {...rest} title="Add role" about={nameOf(user)} change={role ? { people: [user.email], add_roles: [role] } : null} version={version} dirty={role !== null} said={() => `The role was added. ${countsWhen(user)}`}>
      {(check) => (
        <>
          <PickOneField label="Role" required missing="Choose a role or enter one." help="Has the same effect as a role from the sign-in system." source={source} value={role} onChange={(next) => setRole(next)} />
          <Effect check={check} n={1} none="">{(effect) => <RoleGives effect={effect} />}</Effect>
          {check.data && <p className="text-muted-foreground">Keys of this user without their own roles also get this role.</p>}
        </>
      )}
    </Adding>
  );
}

type EffectOf = NonNullable<NonNullable<ReturnType<typeof useAccessCheck>["data"]>["effect"]>;

/** What a role gives, in words: a persona, folders, automations. */
function RoleGives({ effect }: { effect: EffectOf }) {
  const [r] = effect.roles;
  if (!r) return null;
  const quoted = (l: { display_name: string }[]) => listed(l.map((p) => `“${p.display_name}”`));
  const had = effect.before.map((p) => p.name);
  const fresh = effect.after.filter((p) => !had.includes(p.name));
  const lost = effect.before.filter((p) => !effect.after.some((a) => a.name === p.name));
  return (
    <div role="status" className="grid gap-1">
      <p>{sayPersona({ fresh: quoted(fresh), lost: quoted(lost), first: r.first && `“${r.first.display_name}”`, gives: quoted(r.gives) })}</p>
      {r.first && <p>Gives read access to the folder and the prompts of {quoted(r.gives)}.</p>}
      <p>{r.automations.length ? `Gives access to run ${firstOf(r.automations)}.` : "No automations are shared with this role."}</p>
    </div>
  );
}

function sayPersona({ fresh, lost, first, gives }: { fresh: string; lost: string; first?: string; gives: string }): string {
  if (fresh) return `Assigns ${fresh}${lost && `, replacing ${lost}`}.`;
  if (first) return `Assigns no new persona, because ${first} has a higher priority.`;
  return gives ? `Assigns no new persona, because this user already has ${gives}.` : "Assigns no persona.";
}

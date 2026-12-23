import { useEffect, useState } from "react";
import { Loader2 } from "lucide-react";
import { useAddRole, useRemoveRole, useRoleCheck } from "@/api/admin/hooks";
import type { PersonDetail, RoleCheck } from "@/api/admin/types";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { day, displayName, nameList, shortName } from "./peopleText";
import { sentence, Shell } from "./PersonDialogs";

// Roles assigned to a person in the platform (#2902): the Roles card on a
// person's page, and the dialogs that add and remove one. A role is how an
// automation granted to a role reaches someone whose identity provider does
// not send it.

const CHECK_WAIT_MS = 400;
const ROLE_SHAPE = /^[A-Za-z0-9._:-]{1,128}$/;
const RESERVED = "platform-persona:";

export function RolesCard({ person, onAdd, onRemove }: { person: PersonDetail; onAdd: () => void; onRemove: (role: string) => void }) {
  const unverified = person.email_verified === false;
  return (
    <Card className="gap-3 p-5" data-testid="roles-card">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-base font-semibold">Roles</h2>
        <Button type="button" size="sm" variant="outline" className="ml-auto" onClick={onAdd}>
          Add role
        </Button>
      </div>
      <p className="text-sm text-muted-foreground">
        Roles grant what a role names outside personas: automations shared with a role, and anything else that checks one.{" "}
        {rolesPresented(person)}
      </p>
      {person.assigned_roles.length === 0 ? (
        <p className="text-sm text-muted-foreground">No roles assigned here.</p>
      ) : (
        <ul className="divide-y rounded-md border">
          {person.assigned_roles.map((r) => (
            <li key={r.role} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
              <span className="font-mono text-sm">{r.role}</span>
              {unverified && <Badge variant="warning">Not applied</Badge>}
              <span className="text-xs text-muted-foreground">
                Added by {r.assigned_by}
                {r.assigned_at ? `, ${day(r.assigned_at)}` : ""}
              </span>
              <Button type="button" size="sm" variant="ghost" className="ml-auto" onClick={() => onRemove(r.role)}>
                Remove
              </Button>
            </li>
          ))}
        </ul>
      )}
      {person.identity_provider_roles.length > 0 && <IdentityProviderRoles person={person} />}
    </Card>
  );
}

/** rolesPresented says whether the roles on the card are presented. */
function rolesPresented(p: PersonDetail): string {
  const name = shortName(p);
  if (p.source === "no_access") return `${name} is set to No access, so they present no roles.`;
  if (p.email_verified === false && p.assigned_roles.length > 0) {
    return `${name} presents the identity provider's on every request. Roles added here apply once the identity provider says ${p.email} is verified.`;
  }
  return `${name} presents these on every request.`;
}

function IdentityProviderRoles({ person }: { person: PersonDetail }) {
  const name = shortName(person);
  return (
    <div className="flex flex-col gap-2" data-testid="idp-roles">
      <ul className="divide-y rounded-md border">
        {person.identity_provider_roles.map((r) => (
          <li key={r} className="flex flex-wrap items-center gap-x-3 px-3 py-2">
            <span className="font-mono text-sm">{r}</span>
            <span className="text-xs text-muted-foreground">From the identity provider</span>
          </li>
        ))}
      </ul>
      <p className="text-sm text-muted-foreground">
        Identity provider roles change in the identity provider and are seen again at {name}'s next sign-in.
      </p>
    </div>
  );
}

/** AddRoleDialog checks the typed role as typing pauses and adds it once the check answers clean. */
export function AddRoleDialog({ person, onClose }: { person: PersonDetail; onClose: () => void }) {
  const [role, setRole] = useState("");
  const { typed, current, checking, error } = useCheckedRole(person.email, role);
  const add = useAddRole();
  const name = shortName(person);
  const blocked = !current || !!current.refused || add.isPending;
  return (
    <Shell
      title={`Add a role for ${displayName(person)}`}
      onClose={onClose}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="button" disabled={blocked} onClick={() => add.mutate({ email: person.email, role: typed }, { onSuccess: onClose })}>
            {add.isPending ? "Adding..." : "Add role"}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="add-role">Role</Label>
        <Input
          id="add-role"
          className="font-mono"
          value={role}
          aria-invalid={!!current?.refused}
          aria-describedby="add-role-help"
          onChange={(e) => setRole(e.target.value)}
        />
        <p id="add-role-help" className="text-xs text-muted-foreground">
          Spelled as a role your identity provider would send. Letters, digits and . _ - : only.
        </p>
      </div>
      <CheckState checking={checking} error={error ?? add.error?.message} />
      {current && <RoleOutcome check={current} name={name} />}
    </Shell>
  );
}

function CheckState({ checking, error }: { checking: boolean; error?: string }) {
  if (error) return <p className="text-sm text-destructive">{sentence(error)}</p>;
  if (!checking) return null;
  return (
    <p className="flex items-center gap-2 text-sm text-muted-foreground" data-testid="role-checking">
      <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden />
      Checking what this role reaches…
    </p>
  );
}

/** useCheckedRole checks the typed role once typing pauses: current is the answer for what is typed now. */
function useCheckedRole(email: string, role: string) {
  const [checked, setChecked] = useState("");
  const typed = role.trim();
  useEffect(() => {
    const t = setTimeout(() => setChecked(typed), CHECK_WAIT_MS);
    return () => clearTimeout(t);
  }, [typed]);
  const check = useRoleCheck(email, checked);
  const current = check.data?.role === typed && checked === typed && typed !== "" ? check.data : undefined;
  const failed = check.error && checked === typed ? check.error.message : undefined;
  return { typed, current, checking: typed !== "" && !current && !failed, error: failed };
}

/** automationsLine names the automations shared with the role. */
export function automationsLine(names: string[]): string {
  if (names.length === 0) return "No automation is shared with this role.";
  return `${names.length} ${names.length === 1 ? "automation" : "automations"} shared with this role: ${names.join(", ")}`;
}

/** foldersLine names the persona folders the role opens, or "" for none. */
export function foldersLine(check: RoleCheck): string {
  const names = check.persona_folders.map((p) => p.display_name || p.name);
  if (names.length === 0) return "";
  return `Opens the ${names.join(" and ")} persona ${names.length === 1 ? "folder" : "folders"} and prompts: a persona that lists a role shares its folder with everyone holding the role.`;
}

/** refusedRoleText is why a role can't be added, in the dialog's words. */
export function refusedRoleText(check: RoleCheck, name: string): string {
  if (check.refused?.code === "reserved_role" || check.role.startsWith(RESERVED)) {
    return `Roles starting with ${RESERVED} are how the platform marks assigned personas. To give ${name} a persona, use Manage personas.`;
  }
  if (!ROLE_SHAPE.test(check.role)) return "A role is 1 to 128 letters, digits and . _ - : as an identity provider would send it.";
  return sentence(check.refused?.detail ?? "");
}

/** noPersonaLine is why the role adds no persona to those the person holds. */
export function noPersonaLine(check: RoleCheck, name: string): string {
  const names = check.persona_folders.map((p) => p.display_name || p.name);
  if (names.length === 0) return "No persona lists this role.";
  const listed = `${nameList(names)} ${names.length === 1 ? "lists" : "list"} this role`;
  if (check.unverified_address) return `No persona yet: ${listed}, and nothing added here applies to an unverified address.`;
  return `No persona is added: ${listed}, and ${name} already holds it or one with a higher priority.`;
}

function RoleOutcome({ check, name }: { check: RoleCheck; name: string }) {
  if (check.refused) {
    return (
      <Alert variant="destructive" role="alert" data-testid="role-refused">
        <AlertTitle>This role can't be added</AlertTitle>
        <AlertDescription>{refusedRoleText(check, name)}</AlertDescription>
      </Alert>
    );
  }
  if (check.personas.length > 0) {
    const names = check.personas.map((p) => p.display_name || p.name);
    const list = names.join(" and ");
    return (
      <Alert data-testid="role-gives-persona">
        <AlertTitle>This role gives {name} {names.length === 1 ? "a persona" : "personas"}</AlertTitle>
        <AlertDescription>
          <p>
            This role matches the {list} {names.length === 1 ? "persona" : "personas"}. {name} holds {list} from their next request.
          </p>
          <p className="mt-2">{automationsLine(check.automations)}</p>
          {foldersLine(check) && <p className="mt-2">{foldersLine(check)}</p>}
        </AlertDescription>
      </Alert>
    );
  }
  return (
    <div className="flex flex-col gap-2" data-testid="role-reaches">
      <h3 className="text-sm font-medium">What this role reaches</h3>
      <ul className="list-disc space-y-1 pl-4 text-sm">
        <li>{automationsLine(check.automations)}</li>
        {foldersLine(check) && <li>{foldersLine(check)}</li>}
        <li>{noPersonaLine(check, name)}</li>
      </ul>
      <p className="text-xs text-muted-foreground">
        {check.unverified_address
          ? `Does not apply until ${name} signs in with an address the identity provider says is verified.`
          : `Takes effect on ${name}'s next request. Keys bound to ${name} that carry no roles of their own get it too.`}
      </p>
    </div>
  );
}

/** RemoveRoleDialog confirms taking an assigned role away, and shows the refusal when it is the last way to the administrator persona. */
export function RemoveRoleDialog({ person, role, onClose }: { person: PersonDetail; role: string; onClose: () => void }) {
  const remove = useRemoveRole();
  const name = shortName(person);
  const refused = remove.error;
  return (
    <Shell
      title={`Remove ${role} from ${displayName(person)}?`}
      onClose={onClose}
      footer={
        refused ? (
          <Button type="button" variant="outline" onClick={onClose}>
            Close
          </Button>
        ) : (
          <>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="button" variant="destructive" disabled={remove.isPending} onClick={() => remove.mutate({ email: person.email, role }, { onSuccess: onClose })}>
              {remove.isPending ? "Removing..." : "Remove role"}
            </Button>
          </>
        )
      }
    >
      {refused ? (
        <Alert variant="destructive" role="alert" data-testid="role-remove-refused">
          <AlertTitle>This role can't be removed</AlertTitle>
          <AlertDescription>{sentence(refused.message)}</AlertDescription>
        </Alert>
      ) : (
        <p className="text-sm text-muted-foreground">
          {name} stops presenting {role} on their next request, and loses what it reaches. A role from their identity provider is not changed here.
        </p>
      )}
    </Shell>
  );
}

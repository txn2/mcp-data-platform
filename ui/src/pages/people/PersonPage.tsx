import { useState } from "react";
import {
  useMakePrimary,
  usePerson,
  useRemoveAddress,
  useReturnToIdentityProvider,
  useSetNoAccess,
} from "@/api/admin/hooks";
import type { PersonDetail } from "@/api/admin/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { LoadingIndicator } from "@/components/LoadingIndicator";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { AccessReportView } from "./AccessReportView";
import { AddAddressDialog } from "./AddAddressDialog";
import { ManagePersonasDialog, sentence } from "./PersonDialogs";
import { PersonaChips } from "./PersonaChips";
import { AddRoleDialog, RemoveRoleDialog, RolesCard } from "./PersonRoles";
import { day, displayName, lastSignIn, shortName } from "./peopleText";

// PersonPage is one person under Admin > Users (#2269, #2882, #2883, #2902):
// the personas they hold and where those come from, the roles assigned to
// them, the addresses that sign in as them, where their notifications go, and
// No access.

type Pending =
  | { kind: "return" }
  | { kind: "no_access"; on: boolean }
  | { kind: "primary"; address: string }
  | { kind: "remove"; address: string };

export function PersonPage({ email, onBack }: { email: string; onBack: () => void }) {
  const { data, isLoading, error } = usePerson(email);
  if (isLoading) {
    return (
      <div className="flex justify-center py-16">
        <LoadingIndicator />
      </div>
    );
  }
  if (error || !data) {
    return (
      <div className="space-y-4">
        <PageHeader backLabel="Users" onBack={onBack} title={email} />
        <Alert variant="destructive" className="py-2">
          <AlertDescription>This person could not be read.</AlertDescription>
        </Alert>
      </div>
    );
  }
  return <Person person={data} onBack={onBack} />;
}

function Person({ person, onBack }: { person: PersonDetail; onBack: () => void }) {
  const [managing, setManaging] = useState(false);
  const [adding, setAdding] = useState(false);
  const [viewing, setViewing] = useState(false);
  const [addingRole, setAddingRole] = useState(false);
  const [removingRole, setRemovingRole] = useState<string | null>(null);
  const [pending, setPending] = useState<Pending | null>(null);
  const name = shortName(person);
  const title = displayName(person);
  const subtitle = `${person.primary_email} · ${signInLine(person)}`;

  return (
    <div className="space-y-5">
      <PageHeader backLabel="Users" onBack={onBack} title={title} subtitle={subtitle} />
      {managing && <ManagePersonasDialog person={person} onClose={() => setManaging(false)} />}
      {adding && <AddAddressDialog person={person} onClose={() => setAdding(false)} />}
      {pending && <Confirm person={person} pending={pending} onClose={() => setPending(null)} />}
      {addingRole && <AddRoleDialog person={person} onClose={() => setAddingRole(false)} />}
      {removingRole && <RemoveRoleDialog person={person} role={removingRole} onClose={() => setRemovingRole(null)} />}

      <div className="grid gap-5 lg:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)]">
        <div className="flex flex-col gap-5">
          <PersonasCard
            person={person}
            viewing={viewing}
            onView={() => setViewing((v) => !v)}
            onReturn={() => setPending({ kind: "return" })}
            onManage={() => setManaging(true)}
          />
          <RolesCard person={person} onAdd={() => setAddingRole(true)} onRemove={setRemovingRole} />
          <AddressesCard person={person} onAdd={() => setAdding(true)} onPending={setPending} />
        </div>
        <div className="flex flex-col gap-5">
          <Card className="gap-2 p-5">
            <h2 className="text-base font-semibold">Notifications</h2>
            <p className="text-sm text-muted-foreground">
              Sent to <span className="font-mono">{person.notify_to || person.primary_email}</span>. {name}{" "}
              chooses this in their own settings.
            </p>
          </Card>
          <AccessCard person={person} onPending={setPending} />
        </div>
      </div>
      {viewing && <AccessReportView email={person.email} name={name} />}
    </div>
  );
}

function signInLine(p: PersonDetail): string {
  return p.signed_in ? `Last sign-in ${lastSignIn(p.last_seen_at).toLowerCase()}` : "Not signed in yet";
}

function PersonasCard({
  person,
  viewing,
  onView,
  onReturn,
  onManage,
}: {
  person: PersonDetail;
  viewing: boolean;
  onView: () => void;
  onReturn: () => void;
  onManage: () => void;
}) {
  return (
    <Card className="gap-3 p-5">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-base font-semibold">Personas</h2>
        <span className="ml-auto flex flex-wrap gap-2">
          <Button type="button" size="sm" variant="outline" onClick={onView}>
            {viewing ? "Hide access" : "View access"}
          </Button>
          {person.source === "assigned" && (
            <Button type="button" size="sm" variant="outline" onClick={onReturn}>
              Return to identity provider roles
            </Button>
          )}
          <Button type="button" size="sm" variant="outline" onClick={onManage}>
            Manage personas
          </Button>
        </span>
      </div>
      {person.source === "no_access" ? <Badge variant="danger">No access</Badge> : <PersonaChips personas={person.personas} />}
      <p className="text-sm text-muted-foreground">{personasSource(person)}</p>
    </Card>
  );
}

function AddressesCard({
  person,
  onAdd,
  onPending,
}: {
  person: PersonDetail;
  onAdd: () => void;
  onPending: (p: Pending) => void;
}) {
  return (
    <Card className="gap-3 p-5">
      <div className="flex items-center">
        <h2 className="text-base font-semibold">Addresses</h2>
        <Button type="button" size="sm" variant="outline" className="ml-auto" onClick={onAdd}>
          Add address
        </Button>
      </div>
      <p className="text-sm text-muted-foreground">
        Signing in through any of these addresses opens this account. An address is matched only when the identity
        provider says it is verified.
      </p>
      <ul className="divide-y">
        {addressRows(person).map((a) => (
          <AddressLine key={a.address} row={a} person={person} onPending={onPending} />
        ))}
      </ul>
    </Card>
  );
}

function AddressLine({
  row: a,
  person,
  onPending,
}: {
  row: AddressRow;
  person: PersonDetail;
  onPending: (p: Pending) => void;
}) {
  const primary = a.address === person.primary_email;
  return (
    <li className="flex flex-wrap items-center gap-3 py-2 text-sm">
      <span className="font-mono">{a.address}</span>
      {primary && <Badge variant="info">Primary</Badge>}
      {a.addedBy && (
        <span className="text-muted-foreground">
          Added by {a.addedBy}
          {a.addedAt ? `, ${day(a.addedAt)}` : ""}
        </span>
      )}
      <span className="text-muted-foreground">
        {a.signedInAt ? `Signed in ${day(a.signedInAt)}` : "Not signed in through it"}
      </span>
      {!primary && (
        <span className="ml-auto flex gap-1.5">
          <Button type="button" size="xs" variant="outline" onClick={() => onPending({ kind: "primary", address: a.address })}>
            Make primary
          </Button>
          {a.address !== person.email && (
            <Button type="button" size="xs" variant="outline" onClick={() => onPending({ kind: "remove", address: a.address })}>
              Remove
            </Button>
          )}
        </span>
      )}
    </li>
  );
}

function AccessCard({ person, onPending }: { person: PersonDetail; onPending: (p: Pending) => void }) {
  const name = shortName(person);
  const mark = person.no_access;
  return (
    <Card className="gap-3 p-5">
      <div className="flex items-center">
        <h2 className="text-base font-semibold">Access</h2>
        {mark ? (
          <Button type="button" size="sm" variant="outline" className="ml-auto" onClick={() => onPending({ kind: "no_access", on: false })}>
            Clear No access
          </Button>
        ) : (
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="ml-auto border-destructive/40 text-destructive"
            onClick={() => onPending({ kind: "no_access", on: true })}
          >
            Set to No access
          </Button>
        )}
      </div>
      <p className="text-sm text-muted-foreground">
        {mark
          ? `${name} is set to No access${mark.by ? ` by ${mark.by}` : ""}${mark.at ? ` on ${day(mark.at)}` : ""}. Every request from ${name} is refused.`
          : `${name} can sign in. No access refuses every request from ${name}, including keys bound to them and runs of their automations, whatever their identity provider says.`}
      </p>
    </Card>
  );
}

function personasSource(p: PersonDetail): string {
  if (p.source === "no_access") return "No access refuses every request, whatever personas they would hold.";
  if (p.source === "assigned") return "Assigned in the platform. Their identity provider roles do not apply.";
  const grants = p.role_grants.filter((g) => g.persona);
  if (grants.length === 0) {
    return p.identity_provider_roles.length === 0
      ? "Their identity provider sent no roles at the last sign-in."
      : `Their identity provider roles at the last sign-in (${p.identity_provider_roles.join(", ")}) grant no persona.`;
  }
  const label = (n: string) => p.identity_provider_personas.find((r) => r.name === n)?.display_name || n;
  return `From identity provider roles at the last sign-in: ${grants
    .map((g) => `${g.role} gives ${label(g.persona!)}`)
    .join(", ")}.`;
}

interface AddressRow {
  address: string;
  addedBy?: string;
  addedAt?: string;
  signedInAt?: string;
}

/** addressRows are the record address, then each alias, primary first. */
function addressRows(p: PersonDetail): AddressRow[] {
  const rows: AddressRow[] = [
    { address: p.email, signedInAt: p.last_seen_at },
    ...p.addresses.map((a) => ({
      address: a.address,
      addedBy: a.added_by,
      addedAt: a.added_at,
      signedInAt: a.signed_in_at,
    })),
  ];
  return rows.sort((a, b) => Number(b.address === p.primary_email) - Number(a.address === p.primary_email));
}

function Confirm({
  person,
  pending,
  onClose,
}: {
  person: PersonDetail;
  pending: Pending;
  onClose: () => void;
}) {
  const ret = useReturnToIdentityProvider();
  const noAccess = useSetNoAccess();
  const primary = useMakePrimary();
  const remove = useRemoveAddress();
  const name = shortName(person);
  const full = displayName(person);
  const done = { onSuccess: onClose };
  const common = { open: true, onOpenChange: (o: boolean) => !o && onClose() };
  const err = (e: Error | null) => (e ? sentence(e.message) : undefined);

  switch (pending.kind) {
    case "return": {
      const idp = person.identity_provider_personas.map((r) => r.display_name || r.name);
      return (
        <ConfirmDialog
          {...common}
          title={`Return ${full} to identity provider roles?`}
          description={
            <span className="flex flex-col gap-2">
              <span>
                {name}'s assigned personas, {person.personas.map((p) => p.display_name || p.name).join(", ")}, are
                removed.
              </span>
              <span>
                {idp.length > 0
                  ? `At ${name}'s last sign-in their identity provider roles were ${person.identity_provider_roles.join(", ")}, which gives ${idp.join(", ")}. That is what ${name} gets on their next request.`
                  : `At ${name}'s last sign-in their identity provider roles granted no persona, so ${name} will have no access until their roles change.`}
              </span>
              <span className="text-xs">To take {name}'s access away completely, use No access instead.</span>
            </span>
          }
          confirmLabel="Return to identity provider roles"
          loading={ret.isPending}
          error={err(ret.error)}
          onConfirm={() => ret.mutate(person.email, done)}
        />
      );
    }
    case "no_access":
      return pending.on ? (
        <ConfirmDialog
          {...common}
          destructive
          title={`Set ${full} to No access?`}
          description={
            <span className="flex flex-col gap-2">
              <span>Every request from {name} is refused: the portal, agents and the admin API.</span>
              <span>Keys bound to {name} stop working.</span>
              <span>Runs of {name}'s automations fail, saying the owner has no access.</span>
              <span>Nothing {name} owns is deleted or moved, and shares to {name} stay in place.</span>
              <span className="text-xs">
                This takes effect on {name}'s next request, whatever their identity provider says. Clear it from{" "}
                {name}'s page to restore their access.
              </span>
            </span>
          }
          confirmLabel="Set to No access"
          loading={noAccess.isPending}
          error={err(noAccess.error)}
          onConfirm={() => noAccess.mutate({ email: person.email, on: true }, done)}
        />
      ) : (
        <ConfirmDialog
          {...common}
          title={`Clear No access for ${full}?`}
          description={`${name} gets their access back on their next request.`}
          confirmLabel="Clear No access"
          loading={noAccess.isPending}
          error={err(noAccess.error)}
          onConfirm={() => noAccess.mutate({ email: person.email, on: false }, done)}
        />
      );
    case "primary":
      return (
        <ConfirmDialog
          {...common}
          title={`Make ${pending.address} ${name}'s primary address?`}
          description={
            <span className="flex flex-col gap-2">
              <span>{person.primary_email} stays, as an address that signs in to the same account.</span>
              <span>Everything {name} owns and everything shared with them stays with {name}.</span>
              <span>{name}'s notifications go to the new primary, unless {name} chose another address.</span>
            </span>
          }
          confirmLabel="Make primary"
          loading={primary.isPending}
          error={err(primary.error)}
          onConfirm={() => primary.mutate({ email: person.email, address: pending.address }, done)}
        />
      );
    case "remove":
      return (
        <ConfirmDialog
          {...common}
          destructive
          title={`Remove ${pending.address}?`}
          description={`Signing in through ${pending.address} stops opening ${name}'s account.`}
          confirmLabel="Remove"
          loading={remove.isPending}
          error={err(remove.error)}
          onConfirm={() => remove.mutate({ email: person.email, address: pending.address }, done)}
        />
      );
  }
}

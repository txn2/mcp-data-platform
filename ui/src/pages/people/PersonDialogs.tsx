import { useState, type ReactNode } from "react";
import {
  PeopleRefusal,
  useAddAddress,
  useAddPerson,
  useAssignPersonas,
  usePersonas,
} from "@/api/admin/hooks";
import type { PersonDetail, PersonaSummary } from "@/api/admin/types";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { byName, compareOrdinal } from "@/lib/sortByName";
import { displayName, seenLines, shortName } from "./peopleText";

// The dialogs a person's page and the Users list open (#2269, #2883).

/** sentence capitalizes a refusal's message for display. */
export function sentence(s: string): string {
  const t = s.trim();
  if (!t) return t;
  const out = t[0]!.toUpperCase() + t.slice(1);
  return /[.!?]$/.test(out) ? out : `${out}.`;
}

function refusalText(err: unknown): string {
  if (err instanceof Error) return sentence(err.message);
  return "The change failed.";
}

function PersonaChecks({
  personas,
  chosen,
  onToggle,
}: {
  personas: PersonaSummary[];
  chosen: string[];
  onToggle: (name: string) => void;
}) {
  return (
    <fieldset className="flex flex-col gap-2.5">
      <legend className="mb-1 text-sm font-medium">Personas</legend>
      {[...personas].sort(byName((p) => p.display_name || p.name)).map((p) => (
        <label key={p.name} className="flex items-start gap-2 text-sm">
          <input
            type="checkbox"
            className="mt-0.5"
            checked={chosen.includes(p.name)}
            disabled={p.external}
            onChange={() => onToggle(p.name)}
          />
          <span className="flex flex-col">
            <span className={p.external ? "text-muted-foreground" : undefined}>
              {p.display_name || p.name}
            </span>
            {p.external && (
              <span className="text-xs text-muted-foreground">
                External personas come only from identity provider roles.
              </span>
            )}
          </span>
        </label>
      ))}
    </fieldset>
  );
}

function toggle(list: string[], name: string): string[] {
  return list.includes(name) ? list.filter((n) => n !== name) : [...list, name];
}

function Shell({
  title,
  description,
  children,
  footer,
  onClose,
}: {
  title: string;
  description?: string;
  children: ReactNode;
  footer: ReactNode;
  onClose: () => void;
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          {description && <DialogDescription>{description}</DialogDescription>}
        </DialogHeader>
        <div className="flex flex-col gap-4">{children}</div>
        <DialogFooter>{footer}</DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function ManagePersonasDialog({
  person,
  onClose,
}: {
  person: PersonDetail;
  onClose: () => void;
}) {
  const { data } = usePersonas();
  const [chosen, setChosen] = useState<string[]>(
    person.personas.filter((p) => !p.external).map((p) => p.name),
  );
  const [refusedFor, setRefusedFor] = useState<string | null>(null);
  const assign = useAssignPersonas();
  const name = shortName(person);
  const key = [...chosen].sort(compareOrdinal).join(",");

  return (
    <Shell
      title={`Manage ${displayName(person)}'s personas`}
      description={`Choose one or more. They take effect on ${name}'s next request, with no new sign-in.`}
      onClose={onClose}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button
            type="button"
            disabled={chosen.length === 0 || assign.isPending || refusedFor === key}
            onClick={() =>
              assign.mutate(
                { email: person.email, personas: chosen },
                { onSuccess: onClose, onError: () => setRefusedFor(key) },
              )
            }
          >
            {assign.isPending ? "Saving..." : "Save"}
          </Button>
        </>
      }
    >
      <PersonaChecks
        personas={data?.personas ?? []}
        chosen={chosen}
        onToggle={(n) => setChosen((c) => toggle(c, n))}
      />
      <AssignNotice person={person} refusal={refusedFor === key ? assign.error : null} />
    </Shell>
  );
}

function AssignNotice({ person, refusal }: { person: PersonDetail; refusal: PeopleRefusal | null }) {
  const name = shortName(person);
  if (refusal) {
    return (
      <Alert variant="destructive">
        <AlertTitle>
          {refusal.code === "last_administrator" ? "Can't remove the administrator persona" : "Can't save"}
        </AlertTitle>
        <AlertDescription>{refusalText(refusal)}</AlertDescription>
      </Alert>
    );
  }
  if (person.source === "assigned") return null;
  const grants = person.role_grants.filter((g) => g.persona);
  return (
    <Alert variant="warning">
      <AlertTitle>Saving assigns these personas in the platform</AlertTitle>
      <AlertDescription>
        <ul className="list-disc space-y-1 pl-4">
          <li>
            {name}'s identity provider roles stop applying.
            {grants.length > 0 &&
              ` Today ${grants.map((g) => `${g.role} gives ${personaLabel(person, g.persona!)}`).join(" and ")}.`}
          </li>
          <li>Assigned personas always combine: {name} gets everything any of them allows.</li>
          <li>Return to identity provider roles from {name}'s page at any time.</li>
        </ul>
      </AlertDescription>
    </Alert>
  );
}

function personaLabel(person: PersonDetail, name: string): string {
  const ref = [...person.identity_provider_personas, ...person.personas].find((p) => p.name === name);
  return ref?.display_name || name;
}

export function AddPersonDialog({
  onClose,
  onAdded,
}: {
  onClose: () => void;
  onAdded: (email: string) => void;
}) {
  const { data } = usePersonas();
  const [email, setEmail] = useState("");
  const [first, setFirst] = useState("");
  const [last, setLast] = useState("");
  const [chosen, setChosen] = useState<string[]>([]);
  const add = useAddPerson();
  const who = first || "They";

  return (
    <Shell
      title="Add person"
      description="For someone who has not signed in yet."
      onClose={onClose}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button
            type="button"
            disabled={!email.trim() || add.isPending}
            onClick={() =>
              add.mutate(
                { email: email.trim(), first_name: first, last_name: last, personas: chosen },
                { onSuccess: (p) => { onClose(); onAdded(p.email); } },
              )
            }
          >
            {add.isPending ? "Adding..." : "Add person"}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="add-person-email">Email address</Label>
        <Input id="add-person-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
      </div>
      <div className="flex gap-3">
        <div className="flex flex-1 flex-col gap-1.5">
          <Label htmlFor="add-person-first">First name</Label>
          <Input id="add-person-first" value={first} onChange={(e) => setFirst(e.target.value)} />
        </div>
        <div className="flex flex-1 flex-col gap-1.5">
          <Label htmlFor="add-person-last">Last name</Label>
          <Input id="add-person-last" value={last} onChange={(e) => setLast(e.target.value)} />
        </div>
      </div>
      <PersonaChecks
        personas={data?.personas ?? []}
        chosen={chosen}
        onToggle={(n) => setChosen((c) => toggle(c, n))}
      />
      <p className="text-sm text-muted-foreground">
        {who} gets these personas on their first sign-in through this address, once the identity
        provider says it is verified. Until then the row shows Not signed in yet.
      </p>
      <p className="text-sm text-muted-foreground">
        Leave personas empty to add {first || "them"} only so people can share with them.
      </p>
      {add.error && (
        <Alert variant="destructive">
          <AlertDescription>
            {refusalText(add.error)}
            {add.error.seen && (
              <ul className="mt-1 list-disc pl-4">
                {seenLines(add.error.seen).map((l) => (
                  <li key={l}>{l}</li>
                ))}
              </ul>
            )}
          </AlertDescription>
        </Alert>
      )}
    </Shell>
  );
}

export function AddAddressDialog({
  person,
  onClose,
}: {
  person: PersonDetail;
  onClose: () => void;
}) {
  const [address, setAddress] = useState("");
  const [refusedFor, setRefusedFor] = useState<string | null>(null);
  const add = useAddAddress();
  const name = shortName(person);
  const refused = add.error && refusedFor === address ? add.error : null;

  return (
    <Shell
      title={`Add an address for ${displayName(person)}`}
      onClose={onClose}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button
            type="button"
            disabled={!address.trim() || add.isPending || !!refused}
            onClick={() =>
              add.mutate(
                { email: person.email, address: address.trim() },
                { onSuccess: onClose, onError: () => setRefusedFor(address) },
              )
            }
          >
            {add.isPending ? "Adding..." : "Add address"}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="add-address">Address</Label>
        <Input
          id="add-address"
          type="email"
          value={address}
          aria-invalid={!!refused}
          aria-describedby={refused ? "add-address-error" : undefined}
          onChange={(e) => setAddress(e.target.value)}
        />
        {refused && (
          <p id="add-address-error" className="text-sm text-destructive">
            {refusalText(refused)}
          </p>
        )}
      </div>
      {refused?.seen ? (
        <>
          <Alert variant="destructive">
            <AlertTitle>Found</AlertTitle>
            <AlertDescription>
              <ul className="list-disc pl-4">
                {seenLines(refused.seen).map((l) => (
                  <li key={l}>{l}</li>
                ))}
              </ul>
            </AlertDescription>
          </Alert>
          <p className="text-sm text-muted-foreground">
            Only an address the platform has never seen can sign in as another person.
          </p>
        </>
      ) : (
        <Alert variant="warning">
          <AlertTitle>This address signs in as {name}</AlertTitle>
          <AlertDescription>
            <ul className="list-disc space-y-1 pl-4">
              <li>
                Whoever controls this address reaches {name}'s whole account: what {name} owns, what
                is shared with them and every persona they hold.
              </li>
              <li>It is matched only when the identity provider says it is verified.</li>
              <li>
                {name} is emailed at {person.primary_email}, their primary address, when it is added.
              </li>
            </ul>
          </AlertDescription>
        </Alert>
      )}
    </Shell>
  );
}

import { useState, type ReactNode } from "react";
import {
  PeopleRefusal,
  useAddPerson,
  useAssignPersonas,
  usePersonas,
} from "@/api/admin/hooks";
import type { PersonDetail, PersonaRef, PersonaSummary } from "@/api/admin/types";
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
import { PersonaChips } from "./PersonaChips";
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
  legend = "Personas",
  hint,
}: {
  personas: PersonaSummary[];
  chosen: string[];
  onToggle: (name: string) => void;
  legend?: string;
  /** What to say under a persona, if anything. */
  hint?: (name: string) => string | undefined;
}) {
  return (
    <fieldset className="flex flex-col gap-2.5">
      <legend className="mb-1 text-sm font-medium">{legend}</legend>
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
            {!p.external && hint?.(p.name) && <span className="text-xs text-muted-foreground">{hint(p.name)}</span>}
          </span>
        </label>
      ))}
    </fieldset>
  );
}

function toggle(list: string[], name: string): string[] {
  return list.includes(name) ? list.filter((n) => n !== name) : [...list, name];
}

export function Shell({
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
  const [chosen, setChosen] = useState<string[]>(person.assigned_personas.map((p) => p.name));
  const [refusedFor, setRefusedFor] = useState<string | null>(null);
  const assign = useAssignPersonas();
  const name = shortName(person);
  const key = [...chosen].sort(compareOrdinal).join(",");
  // A persona deleted since it was assigned is not one that can be saved.
  const known = data?.personas.map((p) => p.name) ?? [];
  const saved = chosen.filter((n) => known.includes(n));
  const idp = person.identity_provider_personas;

  return (
    <Shell
      title={`Manage ${displayName(person)}'s personas`}
      description={`They take effect on ${name}'s next request, with no new sign-in.`}
      onClose={onClose}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button
            type="button"
            disabled={saved.length === 0 || assign.isPending || refusedFor === key}
            onClick={() =>
              assign.mutate(
                { email: person.email, personas: saved },
                { onSuccess: onClose, onError: () => setRefusedFor(key) },
              )
            }
          >
            {assign.isPending ? "Saving..." : "Save"}
          </Button>
        </>
      }
    >
      <FromIdentityProvider personas={idp} />
      <PersonaChecks
        legend="Assigned here"
        personas={data?.personas ?? []}
        chosen={chosen}
        onToggle={(n) => setChosen((c) => toggle(c, n))}
        hint={(n) => (idp.some((r) => r.name === n) ? `${name} already has it from the identity provider.` : undefined)}
      />
      <NoneChosen person={person} shown={saved.length === 0} />
      <AssignNotice refusal={refusedFor === key ? assign.error : null} />
    </Shell>
  );
}

/** NoneChosen says how every assigned persona is taken away: Save needs one. */
function NoneChosen({ person, shown }: { person: PersonDetail; shown: boolean }) {
  if (!shown || person.assigned_personas.length === 0) return null;
  return (
    <p className="text-sm text-muted-foreground">
      To take every assigned persona away, use Remove assigned personas on {shortName(person)}'s page.
    </p>
  );
}

/** FromIdentityProvider are the personas an administrator cannot change here. */
function FromIdentityProvider({ personas }: { personas: PersonaRef[] }) {
  return (
    <div className="flex flex-col gap-1.5">
      <h3 className="text-sm font-medium">From the identity provider</h3>
      <div className="flex flex-wrap items-center gap-2 rounded-md bg-muted px-3 py-2 text-sm" data-testid="from-identity-provider">
        {personas.length === 0 ? (
          <span className="text-muted-foreground">No persona</span>
        ) : (
          <>
            <PersonaChips personas={personas} />
            <span className="text-muted-foreground">Changed in the identity provider</span>
          </>
        )}
      </div>
    </div>
  );
}

function AssignNotice({ refusal }: { refusal: PeopleRefusal | null }) {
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
  return (
    <Alert>
      <AlertTitle>Assigned personas are added to what the identity provider grants</AlertTitle>
      <AlertDescription>To take access away from someone, use No access on their page.</AlertDescription>
    </Alert>
  );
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
        provider says it is verified, added to what the identity provider grants. Until then the row shows Not signed in
        yet.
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

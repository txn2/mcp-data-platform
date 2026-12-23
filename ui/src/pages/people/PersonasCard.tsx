import type { PersonDetail } from "@/api/admin/types";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { heldAlone, notApplied, personaLines, type PersonaLine } from "./personaSources";
import { nameList, shortName } from "./peopleText";

// The Personas card on a person's page (#3561): every persona from their
// identity provider and every one assigned here, each saying where it came
// from, and which assigned ones do not apply and why.

export function PersonasCard({
  person,
  viewing,
  onView,
  onRemoveAssigned,
  onManage,
}: {
  person: PersonDetail;
  viewing: boolean;
  onView: () => void;
  onRemoveAssigned: () => void;
  onManage: () => void;
}) {
  return (
    <Card className="gap-3 p-5" data-testid="personas-card">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-base font-semibold">Personas</h2>
        <span className="ml-auto flex flex-wrap gap-2">
          <Button type="button" size="sm" variant="outline" onClick={onView}>
            {viewing ? "Hide access" : "View access"}
          </Button>
          {person.assigned_personas.length > 0 && (
            <Button type="button" size="sm" variant="outline" onClick={onRemoveAssigned}>
              Remove assigned personas
            </Button>
          )}
          <Button type="button" size="sm" variant="outline" onClick={onManage}>
            Manage personas
          </Button>
        </span>
      </div>
      {person.source === "no_access" ? <NoAccess /> : <Held person={person} />}
    </Card>
  );
}

function NoAccess() {
  return (
    <>
      <Badge variant="danger">No access</Badge>
      <p className="text-sm text-muted-foreground">
        No access refuses every request, whatever the identity provider grants or is assigned here.
      </p>
    </>
  );
}

function Held({ person }: { person: PersonDetail }) {
  const lines = personaLines(person);
  if (lines.length === 0) {
    return (
      <>
        <span className="text-sm text-muted-foreground">None</span>
        <p className="text-sm text-muted-foreground">{whyNone(person)}</p>
      </>
    );
  }
  return (
    <>
      <ul className="divide-y rounded-md border">
        {lines.map((l) => (
          <Line key={l.name} line={l} />
        ))}
      </ul>
      {person.personas.length > 1 && (
        <p className="text-sm text-muted-foreground">{shortName(person)} has everything any of these allows.</p>
      )}
      <NotApplied person={person} />
    </>
  );
}

function Line({ line: l }: { line: PersonaLine }) {
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2 text-sm">
      <span className="flex items-center gap-1.5">
        <Badge variant="secondary">{l.label}</Badge>
        {l.external && <Badge variant="warning">External</Badge>}
        {!l.applied && <Badge variant="warning">Not applied</Badge>}
      </span>
      <span className="ml-auto text-right text-xs text-muted-foreground">
        {l.from.map((f, i) => (
          <span key={f.role ?? f.text}>
            {i > 0 && ". "}
            {f.text}
            {f.role && <span className="font-mono"> {f.role}</span>}
          </span>
        ))}
      </span>
    </li>
  );
}

/** NotApplied says why assigned personas are not among those held. */
function NotApplied({ person }: { person: PersonDetail }) {
  const missing = notApplied(person);
  if (missing.length === 0) return null;
  const name = shortName(person);
  if (person.email_verified === false) {
    return (
      <Alert variant="warning" data-testid="assigned-not-applied">
        <AlertTitle>Assigned personas do not apply yet</AlertTitle>
        <AlertDescription>
          At the last sign-in the identity provider did not say that {person.email} is verified. {name} keeps what the
          identity provider grants. The assigned personas are added at the first sign-in with a verified address.
        </AlertDescription>
      </Alert>
    );
  }
  const external = heldAlone(person);
  return (
    <Alert variant="warning" data-testid="assigned-not-applied">
      <AlertTitle>{external ? "Assigned personas do not apply" : "Some assigned personas do not apply"}</AlertTitle>
      <AlertDescription>
        {external
          ? `${external} is an external persona, and a person who holds one holds it alone.`
          : `${nameList(missing)} ${missing.length === 1 ? "is" : "are"} no longer a persona on this platform.`}
      </AlertDescription>
    </Alert>
  );
}

function whyNone(p: PersonDetail): string {
  if (p.identity_provider_roles.length === 0) {
    return p.signed_in
      ? "Their identity provider sent no roles at the last sign-in."
      : "Their identity provider roles are read at their first sign-in.";
  }
  return `Their identity provider roles at the last sign-in (${p.identity_provider_roles.join(", ")}) grant no persona.`;
}

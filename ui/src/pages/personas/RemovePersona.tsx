import { usePersonaRemoval, useRemovePersona, type PersonaRemoval, type PersonaRow } from "@/api/admin/hooks/personaPages";
import { changedSince } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { andMore, firstOf, listed, quoted } from "@/lib/peopleWords";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { WhoLoses } from "./WhoLoses";
import { LOSE, referencesOf } from "./words";

const code = (roles: string[]) => `${roles.length === 1 ? "role" : "roles"} ${firstOf(roles, 6)}`;

function whoLoses({ people, lose_first: first, no_other: none }: PersonaRemoval): string {
  if (people === 0) return "No one has this persona.";
  const have = `${andMore(first.map((x) => x.name), people)} ${people === 1 ? "loses" : "lose"} this persona.`;
  if (none === 0) return `${have} ${people === 1 ? "This person still has" : "All of them still have"} another persona.`;
  if (none === people) return `${have} They have no other persona, so they ${LOSE}.`;
  return `${have} ${sayCount(none)} of them ${none === 1 ? "has" : "have"} no other persona, so they ${LOSE}. The others keep access through another persona.`;
}

/** What comes back when somebody makes a persona with the same short name. */
function whatReturns(r: PersonaRemoval, still: boolean): string {
  const hand = r.by_hand > 0 && `the ${plural(r.by_hand, "person", "people")} who ${r.by_hand === 1 ? "was" : "were"} added individually ${r.by_hand === 1 ? "gets" : "get"} it again immediately`;
  return listed([hand, still && "everything that still refers to it applies to the new persona"].filter(Boolean) as string[]);
}

function Deleting({ p, r }: { p: PersonaRow; r: PersonaRemoval }) {
  const named = referencesOf(r.references);
  const [stop, stay] = [named.filter((l) => l.byRole), named.filter((l) => !l.byRole)];
  const returns = whatReturns(r, stay.length > 0);
  const { script_versions: automations, api_keys: keys } = r.references;
  const stops = listed([automations > 0 && plural(automations, "automation"), keys > 0 && plural(keys, "API key")].filter(Boolean) as string[]);
  return (
    <div className="grid gap-2">
      <div>
        <p>{whoLoses(r)}</p>
        {r.no_other > 0 && <WhoLoses name={p.name} count={r.no_other} loses={(m) => m.instead.length === 0} />}
      </div>
      {stop.length > 0 && <p>{stops} {automations + keys === 1 ? "loses" : "lose"} access and may stop working.</p>}
      {stay.length > 0 && <p>These items refer to it and are not deleted: {listed(stay.map((l) => l.text))}.</p>}
      {returns && <p>If someone later creates a persona with the ID <code className="font-mono">{p.name}</code>, {returns}.</p>}
      <p>This cannot be undone. You can duplicate the persona first.</p>
    </div>
  );
}

function whoChanges({ people, lose, gain, ...who }: PersonaRemoval): string {
  if (people + gain === 0) return "No one has this persona.";
  const keep = people - lose;
  const parts = [lose > 0 && `${andMore(who.lose_first.map((x) => x.name), lose)} ${lose === 1 ? "loses" : "lose"} the persona`, gain > 0 && `${andMore(who.gain_first.map((x) => x.name), gain)} ${gain === 1 ? "gets" : "get"} it`, keep > 0 && (lose + gain > 0 ? `${sayCount(keep)} keep it` : `${plural(keep, "person keeps", "people keep")} it`)];
  return `${listed(parts.filter(Boolean) as string[])}.`;
}

function GoingBack({ p, r }: { p: PersonaRow; r: PersonaRemoval }) {
  const roles = [r.roles_gone.length > 0 && `The configuration file does not include the ${code(r.roles_gone)}.`, r.roles_back.length > 0 && `It also includes the ${code(r.roles_back)}.`].filter(Boolean).join(" ") || "The roles are the same.";
  return (
    <div className="grid gap-2">
      <p>All changes made in the portal are lost. The name, rules, instructions, roles and priority are reset to the configuration file.</p>
      <p>{roles} {r.for && r.for !== p.for && `The type is reset to ${{ external: "external people", internal: "internal people", program: "program" }[r.for]}. `}{whoChanges(r)}</p>
      <p>This cannot be undone.</p>
    </div>
  );
}

/** Asks before a persona is deleted, or goes back to what the configuration file says, with who loses what. */
export function RemovePersona({ p, onClose, onDone }: { p: PersonaRow; onClose: () => void; onDone: (deleted: boolean) => void }) {
  const removal = usePersonaRemoval(p.name);
  const remove = useRemovePersona();
  const r = removal.data;
  const back = p.set_in === "both";
  const title = back ? `Reset ${nameInTitle(p.display_name, "persona")} to the configuration file?` : `Delete ${nameInTitle(p.display_name, "persona")}?`;
  if (r?.refused) return <ConfirmDialog open onOpenChange={onClose} blocked title={title} name={p.display_name} description={r.refused} />;
  if (!r && removal.isError) return <ConfirmDialog open onOpenChange={onClose} blocked title={title} name={p.display_name} description={<NotKnown onAgain={() => void removal.refetch()} />} />;
  const run = async () => {
    await remove.mutateAsync({ name: p.name, version: p.version }).catch((e: Error) => {
      throw new Error(changedSince(e) ? "Someone else just changed this persona. Close this, review the changes, then try again." : `The persona could not be changed: ${e.message}`);
    });
    toast({ text: back ? `${quoted(p.display_name)} was reset to the configuration file` : `${quoted(p.display_name)} was deleted` });
    onDone(!back);
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={title}
      name={p.display_name}
      description={r ? <Said p={p} r={r} /> : <p role="status">Checking who loses access…</p>}
      checking={!r}
      confirmLabel={back ? "Reset" : "Delete"}
      busyLabel={back ? "Resetting…" : undefined}
      cancelLabel="Cancel"
      destructive
      onConfirm={run}
    />
  );
}

const Said = ({ p, r }: { p: PersonaRow; r: PersonaRemoval }) => (p.set_in === "both" ? <GoingBack p={p} r={r} /> : <Deleting p={p} r={r} />);

/** Without the answer nobody knows who would lose access, so it cannot be done yet. */
const NotKnown = ({ onAgain }: { onAgain: () => void }) => (
  <Note tone="error" title="The people who would lose access could not be determined.">The server did not respond. You can delete the persona when this check succeeds. <Button type="button" variant="link" size="text" onClick={onAgain}>Try again</Button></Note>
);

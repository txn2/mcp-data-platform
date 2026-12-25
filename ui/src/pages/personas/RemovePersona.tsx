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
  if (people === 0) return "Nobody has it now.";
  const have = `${andMore(first.map((x) => x.name), people)} ${people === 1 ? "loses" : "lose"} it.`;
  if (none === 0) return `${have} ${people === 1 ? "They have or get" : "All of them have or get"} another one.`;
  if (none === people) return `${have} They have no other, so they ${LOSE}.`;
  return `${have} ${sayCount(none)} of them ${none === 1 ? "has" : "have"} no other, so they ${LOSE}. The others have or get another one.`;
}

/** What comes back when somebody makes a persona with the same short name. */
function whatReturns(r: PersonaRemoval, still: boolean): string {
  const hand = r.by_hand > 0 && `the ${plural(r.by_hand, "person", "people")} who ${r.by_hand === 1 ? "was" : "were"} added by hand ${r.by_hand === 1 ? "has" : "have"} it again at once`;
  return listed([hand, still && "its people get everything that still names it"].filter(Boolean) as string[]);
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
      {stop.length > 0 && <p>{stops} {automations + keys === 1 ? "loses" : "lose"} its access and may stop working.</p>}
      {stay.length > 0 && <p>These still name it, and stay: {listed(stay.map((l) => l.text))}.</p>}
      {returns && <p>If someone later adds a persona named <code className="font-mono">{p.name}</code>, {returns}.</p>}
      <p>This cannot be undone. You can make a copy first.</p>
    </div>
  );
}

function whoChanges({ people, lose, gain, ...who }: PersonaRemoval): string {
  if (people + gain === 0) return "Nobody has it now.";
  const keep = people - lose;
  const parts = [lose > 0 && `${andMore(who.lose_first.map((x) => x.name), lose)} ${lose === 1 ? "loses" : "lose"} the persona`, gain > 0 && `${andMore(who.gain_first.map((x) => x.name), gain)} ${gain === 1 ? "gets" : "get"} it`, keep > 0 && (lose + gain > 0 ? `${sayCount(keep)} keep it` : `${plural(keep, "person keeps", "people keep")} it`)];
  return `${listed(parts.filter(Boolean) as string[])}.`;
}

function GoingBack({ p, r }: { p: PersonaRow; r: PersonaRemoval }) {
  const roles = [r.roles_gone.length > 0 && `The file does not have the ${code(r.roles_gone)}.`, r.roles_back.length > 0 && `It has the ${code(r.roles_back)} too.`].filter(Boolean).join(" ") || "The roles are the same.";
  return (
    <div className="grid gap-2">
      <p>What was changed here in the portal is lost. The persona is then as the configuration file says: its name, rules, instructions, roles and place in the order.</p>
      <p>{roles} {r.for && r.for !== p.for && `It is for ${{ external: "external people", internal: "internal people", program: "a program" }[r.for]} again. `}{whoChanges(r)}</p>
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
  const title = back ? `Go back to the file for ${nameInTitle(p.display_name, "persona")}?` : `Delete ${nameInTitle(p.display_name, "persona")}?`;
  if (r?.refused) return <ConfirmDialog open onOpenChange={onClose} blocked title={title} name={p.display_name} description={r.refused} />;
  if (!r && removal.isError) return <ConfirmDialog open onOpenChange={onClose} blocked title={title} name={p.display_name} description={<NotKnown onAgain={() => void removal.refetch()} />} />;
  const run = async () => {
    await remove.mutateAsync({ name: p.name, version: p.version }).catch((e: Error) => {
      throw new Error(changedSince(e) ? "Somebody changed this persona a moment ago. Close this, look at it again, and then decide." : `It was not changed: ${e.message}`);
    });
    toast({ text: back ? `${quoted(p.display_name)} is as in the configuration file again` : `${quoted(p.display_name)} was deleted` });
    onDone(!back);
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={title}
      name={p.display_name}
      description={r ? <Said p={p} r={r} /> : <p role="status">Working out who loses access…</p>}
      checking={!r}
      confirmLabel={back ? "Use the file" : "Delete"}
      busyLabel={back ? "Going back…" : undefined}
      cancelLabel={back ? "Keep the changes" : "Keep it"}
      destructive
      onConfirm={run}
    />
  );
}

const Said = ({ p, r }: { p: PersonaRow; r: PersonaRemoval }) => (p.set_in === "both" ? <GoingBack p={p} r={r} /> : <Deleting p={p} r={r} />);

/** Without the answer nobody knows who would lose access, so it cannot be done yet. */
const NotKnown = ({ onAgain }: { onAgain: () => void }) => (
  <Note tone="error" title="Who would lose access is not known.">The server did not answer, so nothing can be deleted now. <Button type="button" variant="link" size="text" onClick={onAgain}>Try again</Button></Note>
);

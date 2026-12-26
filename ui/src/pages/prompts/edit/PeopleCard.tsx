import { useName } from "@/api/portal/hooks/names";
import type { PromptScope } from "@/api/prompts/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { CheckField, RadioField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { usePeopleSource } from "@/lib/pickerPeople";
import { usePersonaSource } from "@/pages/secrets/sources";
import type { About, PromptWriting } from "./usePromptWriting";

const WHO: { value: PromptScope; label: string }[] = [
  { value: "global", label: "Everyone" },
  { value: "persona", label: "People with specific personas" },
  { value: "personal", label: "Only its owner" },
];

/** What a change of who can use it leads to. */
function sayMove({ saved }: About, { value }: PromptWriting, both: string): string {
  const was = saved?.library ?? false;
  if (value.scope !== "personal") return was ? "" : "It is approved by you and added to the library.";
  if (!was) return "";
  return `It is removed from the library. ${both ? `${both} can use it.` : "Other people can no longer run it."}`;
}

/** For an administrator: who can use the prompt, and who looks after it. */
export function PeopleCard({ about, writing }: { about: About; writing: PromptWriting }) {
  const { value, change, refused } = writing;
  const personas = usePersonaSource();
  return (
    <SectionCard title="Availability">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
        <RadioField label="Available to" value={value.scope} onChange={(scope) => change({ scope })} options={WHO} error={refused("scope")} />
        {value.scope === "persona" && <PickManyField label="Personas" required missing="Select at least one persona." source={personas} value={value.personas} onChange={(chosen) => change({ personas: chosen })} error={refused("personas")} />}
        <Owner about={about} writing={writing} />
        <CheckField label="Turned on" help="When turned off, the prompt cannot be run." value={value.enabled} onChange={(enabled) => change({ enabled })} />
      </div>
    </SectionCard>
  );
}

const isMoved = (from: string, to: string) => from !== "" && to !== "" && from !== to;
const useNameOf = (email: string) => useName(email) ?? email;

function Owner({ about, writing }: { about: About; writing: PromptWriting }) {
  const { value: { owner, scope, keep }, change, refused } = writing;
  const people = usePeopleSource();
  const before = about.saved?.owner ?? "";
  const [name, was] = [useNameOf(owner), useNameOf(before)];
  // One for only its owner is shared with the earlier one, or lost to them.
  const moved = scope === "personal" && isMoved(before, owner);
  const said = sayMove(about, writing, moved && keep ? `${name} and ${was}` : "");
  return (
    <>
      {said && <p className="text-muted-foreground">{said}</p>}
      <PickOneField label="Owner" required missing="Select the owner." help="The owner can edit the prompt." source={people} value={owner || null} known={owner ? [{ id: owner, name, email: owner }] : []} onChange={(to) => change({ owner: to ?? "" })} error={refused("owner")} />
      {moved && <CheckField label={`${was} can still run it`} help="Otherwise they lose access." value={keep} onChange={(on) => change({ keep: on })} />}
    </>
  );
}

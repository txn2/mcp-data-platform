import { useAttributeSwitches, useTurnAttributes, type AttributeSwitch } from "@/api/portal/hooks/attributes";
import { refusalText } from "@/components/attributes/attributeFormat";
import { Badge } from "@/components/ui/badge";
import { SwitchField } from "@/components/ui/choice-field";
import { NotLoaded } from "@/components/ui/say";
import { toast } from "@/lib/toast";
import { PartCard } from "../parts";
import type { PartProps } from "../words";

const WHERE = { work_item: "on every work item of this project", epic: "on every epic of this project" } as const;
const WORK = { work_item: "work items", epic: "epics" } as const;
const FEW = 4;

/** "Priority and Department", "A, B, C, D and 3 more"; a group can have none left in use. */
function namesOf({ attributes }: AttributeSwitch): string {
  const names = attributes.map((a) => a.label);
  if (names.length === 0) return "No attributes";
  const [shown, last] = names.length > FEW ? [names.slice(0, FEW), `${names.length - FEW} more`] : [names.slice(0, -1), names[names.length - 1]!];
  return shown.length > 0 ? `${shown.join(", ")} and ${last}` : last;
}

/** Which groups of attributes the work items and the epics of a project have (#3711). */
export function WorkAttributesCard({ project, may }: PartProps) {
  const { data, isError, refetch } = useAttributeSwitches(project.id);
  if (isError && !data) return <NotLoaded small what="The attributes of work items and epics" onRetry={() => void refetch()} />;
  // One with no attributes left has nothing to turn on.
  const groups = (data ?? []).filter((s) => s.on || s.attributes.length > 0);
  if (groups.length === 0) return null;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <PartCard title="Attributes of work items and epics">
        <ul className="grid divide-y border-t">{groups.map((s) => <Group key={`${s.kind}:${s.group}`} of={s} project={project.id} may={may.lead} />)}</ul>
      </PartCard>
      {may.lead && <p className="text-xs text-muted-foreground">Sub-projects follow these settings unless they change them. Turning a group off hides it here and keeps its values.</p>}
    </div>
  );
}

function Group({ of: s, project, may }: { of: AttributeSwitch; project: string; may: boolean }) {
  const turn = useTurnAttributes(project);
  const send = (on: boolean) => turn.mutate({ group: s.group, kind: s.kind, on }, { onSuccess: () => toast({ text: `${s.label} is ${on ? "on" : "off"} for the ${WORK[s.kind]}` }) });
  const about = `${namesOf(s)}, ${WHERE[s.kind]}.`;
  if (may && !s.everywhere) {
    return (
      <li className="py-2">
        <SwitchField label={s.label} help={about} value={turn.isPending ? turn.variables.on : s.on} busy={turn.isPending} error={turn.isError ? refusalText(turn.error, "Try again.") : undefined} onChange={send} />
      </li>
    );
  }
  return (
    <li className="flex items-center gap-3 py-2">
      <div className="min-w-0 flex-1"><span className="font-semibold">{s.label}</span><div className="text-xs text-muted-foreground">{about}</div></div>
      {s.everywhere ? <Badge variant="outline">All projects</Badge> : <span className="text-muted-foreground">{s.on ? "On" : "Off"}</span>}
    </li>
  );
}

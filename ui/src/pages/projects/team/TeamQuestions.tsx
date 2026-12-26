import { toastWithUndo } from "@/api/changes";
import { setTeam, useTakeOff, useTeamChange, useTeamRefresh, type TeamChange, type TeamLine } from "@/api/portal/hooks/projectTeam";
import type { ProjectRole } from "@/api/portal/hooks/projects";
import { LoadingRows } from "@/components/ui/say";
import { plural } from "@/lib/values";
import { AskSheet } from "../frame/AskSheet";
import { roleName } from "../words";
import { aRole, losesLead, names, sayFrom, shiftName } from "./teamWords";

interface Asked {
  project: string;
  line: TeamLine;
  /** How the line is called in a sentence. */
  name: string;
  personaName: (p: string) => string;
  onClose: () => void;
}

/** Asks before somebody is taken off the team, and says what they lose. */
export function RemoveQuestion({ project, line, name, personaName, onClose, onRemoved }: Asked & { onRemoved: () => void }) {
  const ref = { email: line.email, persona: line.persona };
  const change = useTeamChange(project, { remove: [ref] }, !line.unknown_persona);
  const off = useTakeOff(project);
  const refresh = useTeamRefresh(project);
  const go = () => off.mutate(ref, {
    onSuccess: () => {
      onRemoved();
      toastWithUndo(`${name} removed`, losesLead(change.data?.you) ? undefined : () => setTeam(project, [{ ...ref, role: line.role }]), () => void refresh(), `${name} ${line.persona ? "are" : "is"} on the team again`);
    },
  });
  return (
    <AskSheet title={`Remove ${line.persona ? name.replace(/^E/, "e") : name}?`} act="Remove" danger busy={off.isPending && "Removing…"} failure={off.error && `${name} was not removed. ${off.error.message}`} onClose={onClose} onAct={go}>
      {line.unknown_persona ? <p>The persona was deleted, so nobody loses anything.</p> : change.data ? <Loss change={change.data} line={line} project={project} personaName={personaName} /> : change.isError ? <p>What it changes for others could not be worked out. You can still go on.</p> : <LoadingRows rows={2} />}
    </AskSheet>
  );
}

function Loss({ change, line, project, personaName }: { change: TeamChange; line: TeamLine; project: string; personaName: (p: string) => string }) {
  const lead = losesLead(change.you) && <li><b>You are a Lead only through this line.</b> Without it you could no longer change the team.</li>;
  if (line.persona) return <ul className="grid list-disc gap-1 pl-4.5"><PersonaLoses change={change} />{lead}</ul>;
  const still = stillHas(change, line);
  const from = still && sayFrom(still, project, personaName);
  return (
    <ul className="grid list-disc gap-1 pl-4.5">
      {still
        ? <li>They still see it as {roleName(still.role ?? "")}{from && `, ${from}`}.</li>
        : <><li>They no longer see the project, its work, pages and files.</li><li>They can no longer open sites that are shared with this team.</li></>}
      {lead}
      <li>Work items that are assigned to them keep their name.</li>
      <li>What they made stays.</li>
    </ul>
  );
}

/** What a person can do without this line. Without a shift of their own, another line gives them the same role. */
function stillHas({ shifts }: TeamChange, line: TeamLine) {
  const theirs = shifts.find((s) => s.email.toLowerCase() === line.email?.toLowerCase());
  if (theirs) return theirs.then.role ? theirs.then : undefined;
  return line.counts ?? { role: line.role };
}

function PersonaLoses({ change: { drops, shifts } }: { change: TeamChange }) {
  const less = shifts.filter((s) => s.less && s.then.role);
  return (
    <>
      {drops > 0 && <li>This way in ends for {plural(drops, "person", "people")}. They no longer see the project, its work, pages and files, or sites that are shared with this team.</li>}
      <li>Whoever is on the team another way stays: named here, in another persona, or in a project above.{less.length > 0 && ` ${names(less.map(shiftName))} can do less then.`}</li>
    </>
  );
}

/** Asks before the reader gives up being a Lead. */
export function LowerQuestion({ line, name, role, then, mine, onClose, onAct }: Pick<Asked, "line" | "name" | "onClose"> & { role: ProjectRole; /** What the reader would be. */ then?: string; mine: boolean; onAct: () => void }) {
  const left = then ? aRole(then) : "";
  return (
    <AskSheet title={mine ? `Make yourself ${left}?` : `Make ${line.persona ? name.replace(/^E/, "e") : name} ${aRole(role)}?`} act={mine ? `Become ${left}` : `Make them ${roleName(role)}s`} no="Stay a Lead" onClose={onClose} onAct={onAct}>
      <p>{!mine && <><b>You are a Lead only through this line.</b> {left ? `You would be ${left}. ` : ""}</>}You could no longer change the team{then === "viewer" ? ", add work or write pages" : " or the project’s name"}. Only another Lead can change this back.</p>
    </AskSheet>
  );
}

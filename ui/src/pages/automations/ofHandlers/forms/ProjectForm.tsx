import { useState } from "react";

import type { OfHandler } from "@/api/automations/of";
import { CheckField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import type { PickItem } from "@/lib/picker";
import { useProjectSource } from "@/pages/projects/projectSource";
import { sayEvents, sayOnlyWhen } from "../projectEvents";
import type { FormProps } from "./HandlerForm";
import { CannotStart, EnvironmentField, environmentOf, HandlerWindow, whyNotStart } from "./HandlerWindow";
import { EventFields } from "./ProjectFields";
import { useSaveHandler, type Said } from "./useSaveHandler";

// Something that happens in a project starts the automation (#3740).

const PARTS: Said = [
  ["Project", (h) => h.project_name ?? ""],
  ["Sub-projects", (h) => (h.sub_projects ? "Included" : "Not included")],
  ["Start it when", (h) => sayEvents(h.events)],
  ["Only when", sayOnlyWhen],
  ["Environment", (h) => h.environment ?? ""],
];

const draftOf = (environments: string[], h?: OfHandler) => ({
  project: h?.project ? ({ id: h.project, name: h.project_name || h.project } as PickItem) : null, sub_projects: h?.sub_projects ?? true, events: h?.events ?? [], only_when: h?.only_when ?? [], environment: environmentOf(environments, h),
});

export function ProjectForm({ one, of, type, now, onClose }: FormProps) {
  const [start] = useState(() => draftOf(of.environments, now));
  const [draft, setDraft] = useState(start);
  const source = useProjectSource();
  const change = (next: Partial<typeof draft>) => setDraft({ ...draft, ...next });
  const { save, busy, failure, clash } = useSaveHandler({
    automation: one.id, now, parts: PARTS, onClose,
    onTheirs: (theirs) => setDraft(draftOf(of.environments, theirs)),
    say: () => (now ? "Saved" : "The project event is added"),
  });
  const send = () => {
    if (whyNotStart(one)) return;
    const { project, environment, ...settings } = draft;
    save({ ...(!now && { kind: "project" as const }), ...settings, project: project?.id ?? "", ...(environment && { environment }) });
  };
  return (
    <HandlerWindow one={one} type={type} now={now} dirty={draft !== start} busy={busy} failure={failure} clash={clash} onClose={onClose} onSave={send}>
      <CannotStart one={one} type={type} what="A project event" />
      <PickOneField label="Project" required={!one.admin} missing="Select a project." help={one.admin ? "Leave empty for every project." : "A project that you lead."} source={source} known={draft.project ? [draft.project] : []} value={draft.project?.id ?? null} onChange={(_, project) => change({ project })} />
      {draft.project && <CheckField label="Also in its sub-projects" value={draft.sub_projects} onChange={(sub_projects) => change({ sub_projects })} />}
      <EventFields value={draft} onChange={change} />
      <EnvironmentField environments={of.environments} value={draft.environment} onChange={(environment) => change({ environment })} />
      <p className="text-xs text-muted-foreground">The code reads what happened, who did it and the values before and after from run.project_event. Changes that this automation makes do not start it again.</p>
    </HandlerWindow>
  );
}

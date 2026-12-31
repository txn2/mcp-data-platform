import { useState } from "react";
import { Plus } from "lucide-react";

import { useLogged, useLogs } from "@/api/portal/hooks/logs";
import { isLogged } from "@/components/logs/logWords";
import { Button } from "@/components/ui/button";
import { LogSheet } from "./LogSheet";
import { ofProject, type Target } from "./targets";

/** Whether the reader records entries on something. */
export function useRecords({ kind, id }: Pick<Target, "kind" | "id">): boolean {
  const any = useLogs().length > 0;
  const { data } = useLogged(kind, id, any);
  return any && (data?.recordable.length ?? 0) > 0;
}

interface Props {
  /** Where the form looks for something else to record on. */
  project?: string;
  main?: boolean;
}

/** "Add Sign-off" where there is one logbook to record in, "Add entry" where the form asks for it. */
function useWord(on?: Target): string {
  const logs = useLogs();
  const { data } = useLogged(on?.kind ?? "project", on?.id ?? "", on !== undefined);
  const [only, ...others] = data?.recordable ?? [];
  const name = others.length === 0 && logs.find((l) => l.key === only)?.label;
  return `Add ${name || "entry"}`;
}

function Opens({ on, project, main = false }: Props & { on?: Target }) {
  const word = useWord(on);
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button type="button" variant={main ? "default" : "outline"} onClick={() => setOpen(true)}><Plus aria-hidden /><span className="max-w-60 truncate">{word}</span></Button>
      {open && <LogSheet start={{ on }} project={project} onClose={() => setOpen(false)} />}
    </>
  );
}

/** Opens the entry form for a project, an epic or a work item, where the reader can record on it. */
export const LogButton = (props: Props & { on: Target }) => useRecords(props.on) && <Opens {...props} />;

/** Opens the entry form on a page about no single thing: it asks for that first. */
export const LogAnything = (props: Props) => useLogs().length > 0 && <Opens {...props} />;

/** The button of a project's page: for the project itself, or for something in it where its logs are only for that. */
export function ProjectLogButton({ project: p, write }: { project: { id: string; name: string; status: string }; write: boolean }) {
  const { here, on } = useProjectLogs(p);
  return write && here && <Opens on={on} project={p.id} />;
}

/** Whether entries are recorded in a project, and what the form starts with. */
export function useProjectLogs(p: { id: string; name: string; status: string }): { here: boolean; on?: Target } {
  const here = useLogs().filter((l) => l.on.some((kind) => isLogged(l, kind, p.id)));
  return { here: p.status !== "archived" && here.length > 0, on: here.some((l) => l.on.includes("project")) ? ofProject(p) : undefined };
}

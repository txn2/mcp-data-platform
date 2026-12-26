import type { ReactNode } from "react";

import { useAutomationsChanged } from "@/api/automations/list";
import { sayWhen } from "@/lib/values";
import { DeleteQuestion } from "../access/DeleteQuestion";
import { OwnerSheet } from "../access/OwnerSheet";
import { NewAutomationSheet } from "../list/NewAutomationSheet";
import { ProjectSheet } from "../parts/ProjectSheet";
import { RunSheet } from "../run/RunSheet";
import { StopQuestion } from "../runs/useRunDoing";
import { toAutomation } from "../routes";
import { titleOf } from "../words";
import { RenameSheet } from "./RenameSheet";
import { TurnOff } from "./TurnOff";
import type { One, Over } from "./useOne";

type Opened = (one: One, onClose: () => void, after: () => void) => ReactNode;

/** The overview shows the run that starts, with the way to it. */
const showsRun = ({ id, base, currentPath }: One) => currentPath.replace(/[?#].*$/, "") === toAutomation(id, "overview", base);

const again: Opened = (one, onClose) => {
  const { row, base, go } = one;
  const last = row.last_run;
  return last && <RunSheet automation={row} earlier={{ id: last.id, when: sayWhen(new Date(last.started_at ?? last.created_at)) }} base={base} onClose={onClose} onNavigate={go} shown={showsRun(one)} />;
};

const stop: Opened = ({ row }, onClose) => {
  const last = row.last_run;
  return last && <StopQuestion list={[{ id: last.id, automation: row, result: last.started_at ? "running" : "queued" }]} onClose={onClose} />;
};

const WINDOWS: Record<NonNullable<Over>, Opened> = {
  run: (one, onClose) => <RunSheet automation={one.row} base={one.base} onClose={onClose} onNavigate={one.go} shown={showsRun(one)} />,
  again,
  stop,
  rename: (one, onClose) => <RenameSheet one={one} onClose={onClose} />,
  project: ({ id, row }, onClose, after) => <ProjectSheet ids={[id]} about={titleOf(row)} onClose={onClose} onAdded={after} />,
  copy: ({ row, base, go }, onClose) => <NewAutomationSheet copyOf={row} base={base} onClose={onClose} onNavigate={go} />,
  owner: (one, onClose) => <OwnerSheet one={one} onClose={onClose} />,
  off: (one, onClose) => <TurnOff one={one} onClose={onClose} />,
  delete: (one, onClose) => <DeleteQuestion one={one} onClose={onClose} />,
};

/** The window or the question that is open over the page. */
export function OverPage({ over, one, onClose }: { over: Over; one: One; onClose: () => void }) {
  const after = useAutomationsChanged();
  return over && WINDOWS[over](one, onClose, after);
}

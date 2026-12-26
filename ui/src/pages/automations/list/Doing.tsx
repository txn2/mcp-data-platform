import { useAutomationsChanged } from "@/api/automations/list";
import { bulkLooked, markLooked } from "@/api/automations/runs";
import type { ListedAutomation } from "@/api/automations/types";
import { sayBulk } from "@/api/changes";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { LookedSheet } from "../parts/LookedSheet";
import { ProjectSheet } from "../parts/ProjectSheet";
import { toAutomation, type Base } from "../routes";
import { quoted, titleOf, type Navigate } from "../words";
import { NewAutomationSheet } from "./NewAutomationSheet";
import { RunNow } from "./RunNow";

export type Doing = { kind: "new" } | { kind: "run"; a: ListedAutomation } | { kind: "look" | "project"; list: ListedAutomation[] } | null;

const about = (list: ListedAutomation[], one: string, many: string) => (list.length === 1 ? `${one}${quoted(titleOf(list[0]!))}` : plural(list.length, many));

function Look({ list, onClose }: { list: ListedAutomation[]; onClose: () => void }) {
  const after = useAutomationsChanged();
  const [first] = list;
  const save = async (note: string) => {
    if (list.length === 1) {
      await markLooked(first!.id, first!.failed_run_id!, note);
      toast({ text: "The failed run is marked as looked at" });
    } else toast({ text: sayBulk(await bulkLooked(list.map((a) => a.failed_run_id!), note), ["failed run", "failed runs"], "marked as looked at") });
    after();
  };
  return <LookedSheet about={about(list, "The last run of ", "failed run")} note={list.length === 1 ? first!.last_run?.note : undefined} onSave={save} onClose={onClose} />;
}

/** The sheet or question that is open over the list. */
export function Over({ doing, base, onClose, onNavigate }: { doing: Doing; base: Base; onClose: () => void; onNavigate: Navigate }) {
  const after = useAutomationsChanged();
  if (!doing) return null;
  switch (doing.kind) {
    case "new":
      return <NewAutomationSheet base={base} onClose={onClose} onNavigate={onNavigate} />;
    case "run":
      return <RunNow automation={doing.a} onClose={onClose} onOpen={() => onNavigate(`${toAutomation(doing.a.id, undefined, base)}?run=new`)} />;
    case "look":
      return <Look list={doing.list} onClose={onClose} />;
    case "project":
      return <ProjectSheet ids={doing.list.map((a) => a.id)} about={about(doing.list, "", "automation")} onClose={onClose} onAdded={after} />;
  }
}

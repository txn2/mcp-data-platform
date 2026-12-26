import { AccessPart } from "../access/AccessPart";
import { RunsPart } from "../ofRuns/RunsPart";
import { CodePart } from "../code/CodePart";
import { FlowPart } from "../flow/FlowPart";
import { FilesPart } from "../files/FilesPart";
import { HandlersPart } from "../ofHandlers/HandlersPart";
import { UsedByPart } from "../libraries/UsedByPart";
import { RunPart } from "../runPage/RunPart";
import { SubmissionsPart } from "../submissions/SubmissionsPart";
import { Overview } from "./overview/Overview";
import type { Tab } from "./tabs";
import type { One } from "./useOne";

interface Props {
  tab: Tab;
  /** The part in the address, which is more exact than the tab. */
  part?: string;
  /** The run in the address. */
  run?: string;
  one: One;
  onEdit: () => void;
}

/** What the chosen part of the page shows. */
export function PartOf({ tab, part, run, one, onEdit }: Props) {
  if (tab === "runs") return run ? <RunPart one={one} run={run} /> : <RunsPart one={one} />;
  if (tab === "handlers") return <HandlersPart one={one} />;
  if (tab === "used-by") return <UsedByPart one={one} />;
  if (tab === "access") return <AccessPart one={one} />;
  if (tab === "submissions") return <SubmissionsPart one={one} />;
  if (tab === "files") return <FilesPart one={one} />;
  if (tab === "flow") return <FlowPart one={one} />;
  if (tab === "code") return <CodePart one={one} part={part} />;
  return <Overview one={one} onEdit={onEdit} />;
}

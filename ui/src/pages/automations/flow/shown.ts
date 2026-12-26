import type { FlowStep, StepWords } from "@/api/automations/flow";
import type { Mark } from "./runOnSteps";
import type { Item } from "./tree";

/** What the steps are drawn with, as a list and as a drawing. */
export interface Shown {
  names: Record<string, StepWords> | undefined;
  /** How the chosen run went at a step. */
  mark: (step: FlowStep) => Mark | null;
  /** The run came to nothing in it. */
  missed: (item: Item) => boolean;
  /** The run failed at this place. */
  failed: (id: string) => boolean;
  /** What is said of a place that the run did not reach. */
  notReached: string;
  chosen?: string;
  onChoose: (step: string) => void;
  closed: ReadonlySet<string>;
  onFold: (id: string) => void;
  onLine: (line: number) => void;
  /** Under the chosen step, where there is no room beside the steps. */
  detail?: React.ReactNode;
}

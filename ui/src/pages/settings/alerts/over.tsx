import { When } from "@/components/ui/values";
import { Beside, Lines } from "../section/Section";
import type { Readings } from "../section/Levels";

/** Something an alert has reported, and has not yet reported as over. */
export interface OverLevel {
  key: string;
  level: string;
  title: string;
  since: string;
}

export interface LevelFacts {
  now?: Readings;
  over?: OverLevel[];
}

/** What is over a level now. `fine` says how things are when nothing is. */
export function OverNow({ over, fine, failed }: { over?: OverLevel[]; fine: string; failed: boolean }) {
  return (
    <Beside title="Over a level now" failed={failed}>
      {!over?.length && <p>{fine}</p>}
      <Lines label="What is over a level" lines={(over ?? []).map((o) => ({ id: o.key, title: o.title, text: <>{o.level === "critical" ? "Critical" : "Warning"}, since <When at={o.since} /></> }))} />
    </Beside>
  );
}

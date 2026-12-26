import { useOverview } from "@/api/automations/one";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import type { One } from "../useOne";
import { AboutCard } from "./AboutCard";
import { ChangedCard } from "./ChangedCard";
import { DetailsCard, UsedByCard } from "./DetailsCard";
import { LastRunTile } from "./LastRunTile";
import { FilesTile, SubmissionsTile } from "./MadeTile";
import { StartsTile } from "./StartsTile";
import { ValuesCard } from "./ValuesCard";

const COLUMN = "grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-3";

/** Whether it works, when it runs next, what it made, and what it is. */
export function Overview({ one, onEdit }: { one: One; onEdit: () => void }) {
  const overview = useOverview(one.id).data;
  const { row, can } = one;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      {!row.library && (
        <div className={`grid grid-cols-[minmax(0,1fr)] gap-3 md:grid-cols-2 ${can ? "xl:grid-cols-3" : ""}`}>
          <LastRunTile one={one} overview={overview} />
          <StartsTile one={one} />
          {can && (row.form ? <SubmissionsTile one={one} /> : <FilesTile one={one} overview={overview} />)}
        </div>
      )}
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,3fr)_minmax(16rem,1fr)]">
        <div className={COLUMN}>
          <AboutCard one={one} onEdit={onEdit} />
          <ChangedCard one={one} />
          <ValuesCard one={one} />
        </div>
        <div className={COLUMN}>
          {row.library && <UsedByCard one={one} overview={overview} />}
          <DetailsCard one={one} overview={overview} />
          <AttributesCard kind="automation" id={one.id} onNavigate={one.go} />
        </div>
      </div>
    </div>
  );
}

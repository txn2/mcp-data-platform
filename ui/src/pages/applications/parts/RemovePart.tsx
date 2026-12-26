import { partKey, useParts } from "@/api/applications/parts";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { neverReleased, type AppPage } from "../page/asks";
import { sentence } from "../words";
import type { PartRow } from "./partRows";

/** Which version of an automation runs once no release holds it. */
function sayNext({ part: { latest_version }, change }: PartRow, detail: AppPage["detail"]): string {
  if (change?.from) return `From now on its newest version, ${latest_version}, runs instead of version ${change.from} from the release. `;
  return neverReleased(detail) || change ? "" : "From now on each saved change runs at once, without a release. ";
}

/** What becomes of a part once it is not in the application any more. */
function Consequence({ row, detail }: { row: PartRow } & Pick<AppPage, "detail">) {
  const { part: { kind, state, latest_version }, change } = row;
  const from = change?.from;
  if (state === "deleted") return <p>The part is deleted already. Only its entry in this list is removed.</p>;
  switch (kind) {
    case "script": return <p>The automation is kept. {sayNext(row, detail)}It can no longer use the tables and variables of this application.</p>;
    case "site": return <p>The site is kept and stays online, but its pages can no longer reach the automations of this application, so its forms and sign-in stop working. Releases no longer update it.</p>;
    case "schema": return <p><b>Automations of this application can no longer use these tables,</b> so they fail. The tables and their data are kept.</p>;
    case "asset": return <p>The asset is kept.{from ? ` People then see its newest version, ${latest_version}.` : ""} <b>It cannot be added to the application again.</b></p>;
    default: return <p>The webhook source is kept and continues to receive events.</p>;
  }
}

/** Takes a part out of the application. The part itself stays. */
export function RemovePart({ id, detail, row, onClose }: AppPage & { row: PartRow; onClose: () => void }) {
  const parts = useParts(id);
  const named = row.part.state !== "closed";
  const run = async () => {
    const { skipped } = await parts.mutateAsync({ action: "remove", ids: [partKey(row.part.kind, row.part.id)], name: named ? row.name : "The part" });
    if (skipped.length) throw new Error(sentence(skipped[0]!.reason));
    onClose();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={named ? `Remove “${row.name}” from the application?` : "Remove this part from the application?"}
      description={<Consequence row={row} detail={detail} />}
      confirmLabel="Remove part"
      cancelLabel="Cancel"
      destructive
      onConfirm={run}
    />
  );
}

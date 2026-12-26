import { FileX2 } from "lucide-react";

import { useEndedShare, type EndedShare } from "@/api/portal/hooks/fileActions";
import { useName } from "@/api/portal/hooks/names";
import { AskForAccess } from "@/components/access/AskForAccess";
import { Loading, Say } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import type { Navigate } from "@/pages/assets/parts/AssetsFrame";
import { NoAccess } from "@/pages/gate/ItemNoAccess";

/** A file the reader cannot open: one that was shared with them says so, and can be asked for again. */
export function Closed({ id, onNavigate }: { id: string; onNavigate: Navigate }) {
  const ended = useEndedShare(id, true);
  if (ended.isPending) return <Loading label="Looking whether you can open this" />;
  return ended.data ? <Ended id={id} share={ended.data} /> : <NoAccess type="resource" id={id} onNavigate={onNavigate} />;
}

function Ended({ id, share }: { id: string; share: EndedShare }) {
  const name = useName(share.ended_by) || share.ended_by;
  return (
    <Say icon={FileX2} title={`“${share.name}” is no longer shared with you`}>
      <div className="grid gap-4 text-left">
        <p>{name ? <><bdi>{name}</bdi> stopped sharing the file</> : "It is not shared any more"} <When at={share.ended_at} />.</p>
        <AskForAccess target={{ type: "resource", id }} />
      </div>
    </Say>
  );
}

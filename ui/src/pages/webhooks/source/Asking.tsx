import type { SourcePage } from "@/api/admin/hooks/webhookList";
import { isRereading } from "@/api/admin/hooks/webhookSource";
import type { WebhookReread, WebhookSourceDetail } from "@/api/admin/types";
import { SilenceSheet } from "../shared/SilenceSheet";
import { TurnOff } from "../shared/TurnOff";
import { foldersOf } from "./FoldersCard";
import { DeleteSource, FindMissing } from "./Questions";
import { RereadSheet } from "./RereadSheet";
import type { Asked } from "./SourceHead";

interface Props {
  asked: Asked;
  source: SourcePage;
  detail?: WebhookSourceDetail;
  onClose: () => void;
  onDeleted: () => void;
}

/** Where to go on: from the day it stopped at, or the same day again after a failure. */
const goOn = (last: WebhookReread) => ({ folder: last.folder, since: last.continue_from ?? (last.state === "failed" ? last.since : undefined) });

function Again({ source, detail, onClose }: Pick<Props, "source" | "detail" | "onClose">) {
  if (!detail) return null;
  return <RereadSheet source={source.name} folders={foldersOf(detail).map((f) => f.folder)} start={detail.reread ? goOn(detail.reread) : undefined} onClose={onClose} />;
}

/** The sheet or the question of what was chosen in the menu. */
export function Asking({ asked, source, detail, onClose, onDeleted }: Props) {
  switch (asked) {
    case "off": return <TurnOff source={source} more={isRereading(detail?.reread) && <p>The import from the folder stops.</p>} onClose={onClose} />;
    case "silence": return <SilenceSheet source={source} onClose={onClose} />;
    case "missing": return <FindMissing name={source.name} onClose={onClose} />;
    case "delete": return <DeleteSource source={source} onClose={onClose} onDeleted={onDeleted} />;
    case "again": return <Again source={source} detail={detail} onClose={onClose} />;
  }
}

import type { ReactNode } from "react";

import type { FileApprovalState } from "@/api/portal/hooks/approvals";
import { useName } from "@/api/portal/hooks/names";
import { TopNote } from "@/components/reading/TopNote";
import { Button } from "@/components/ui/button";
import { When } from "@/components/ui/values";
import type { ComparePair } from "@/lib/documentVersions";
import { truncationOf } from "@/lib/truncation";
import { sayCount } from "@/lib/values";
import { siteState, siteTime } from "../parts/siteTimesFormat";
import type { FileThing } from "./thing";

interface Props {
  thing: FileThing;
  /** The earlier version that is shown. */
  old?: number;
  approvals: Map<number, FileApprovalState>;
  onCurrent: () => void;
  onCompare: (pair: ComparePair) => void;
  onGoBack: (version: number) => void;
  onNavigate: (path: string) => void;
}

const Act = ({ children, onClick }: { children: ReactNode; onClick: () => void }) => <Button type="button" variant="link" className="px-0" onClick={() => onClick()}>{children}</Button>;

/** What to know before reading the file, the most important first. */
export function Notes(props: Props) {
  const { thing, old, approvals } = props;
  const waiting = [...approvals.values()].find((a) => a.status === "pending");
  return (
    <div className="grid gap-2 empty:hidden">
      {old !== undefined && <Earlier {...props} old={old} />}
      {waiting && <Waiting {...props} state={waiting} />}
      <Incomplete {...props} />
      <NotOnSites thing={thing} />
    </div>
  );
}

function Earlier({ thing, old, onCurrent, onCompare, onGoBack }: Props & { old: number }) {
  const { versions, current, can } = thing;
  const version = versions?.find((v) => v.version === old);
  const who = useName(version?.created_by) || version?.created_by;
  return (
    <TopNote
      title={`You are viewing version ${old}${version ? "," : "."}`}
      actions={
        <>
          <Act onClick={onCurrent}>Back to the current version</Act>
          {can && version && <Act onClick={() => onGoBack(old)}>Go back to version {old}…</Act>}
          {version && <Act onClick={() => onCompare({ from: old, to: current! })}>Compare</Act>}
        </>
      }
    >
      {version && <>made by {who} <When at={version.created_at} />.</>}
    </TopNote>
  );
}

function Waiting({ thing: { versions }, state, onCompare, onNavigate }: Props & { state: FileApprovalState }) {
  const n = state.version;
  const version = versions?.find((v) => v.version === n);
  const who = useName(version?.created_by) || version?.created_by;
  return (
    <TopNote
      title={`An automation is waiting for approval of version ${n}.`}
      actions={
        <>
          {version && versions!.some((v) => v.version === n - 1) && <Act onClick={() => onCompare({ from: n - 1, to: n })}>See the changes</Act>}
          {state.request_id && <Act onClick={() => onNavigate(`/approvals/${encodeURIComponent(state.request_id!)}`)}>Decide in the Inbox</Act>}
        </>
      }
    >
      {version && <>{who} made this version <When at={version.created_at} />. </>}The automation reads it after someone approves it. People already see it.
    </TopNote>
  );
}

/** Said of the version that is shown: an export that stopped at a limit was kept as far as it went. */
function Incomplete({ thing: { versions, current }, old }: Props) {
  const cut = truncationOf(versions?.find((v) => v.version === (old ?? current))?.metadata);
  if (!cut) return null;
  return (
    <TopNote tone="warn" title="This file is not complete.">
      The export stopped at {cut.limit > 0 ? `the limit of ${sayCount(cut.limit)} ${cut.unit}` : "a limit"}. What comes after the end is missing.
    </TopNote>
  );
}

function NotOnSites({ thing: { file } }: Pick<Props, "thing">) {
  if (!file.visible_from || siteState(file)?.kind !== "waiting") return null;
  return <TopNote title="Not on any site yet.">Nobody can see this file’s page, title or address on a site before {siteTime(file.visible_from)}. People who can open the folder see it here.</TopNote>;
}

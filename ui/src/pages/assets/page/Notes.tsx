import type { ReactNode } from "react";

import type { NewerVersion } from "@/api/changes";
import { useAsset } from "@/api/portal/hooks";
import type { FileApprovalState } from "@/api/portal/hooks/approvals";
import { useName } from "@/api/portal/hooks/names";
import { TopNote } from "@/components/reading/TopNote";
import { Button } from "@/components/ui/button";
import { When } from "@/components/ui/values";
import type { ComparePair } from "@/lib/documentVersions";
import { isTruncated, truncationOf } from "@/lib/truncation";
import { plural, sayCount } from "@/lib/values";
import type { AssetDoingHere } from "./Head";
import type { AssetThing } from "./thing";

interface Props {
  thing: AssetThing;
  old?: number;
  approvals: Map<number, FileApprovalState>;
  busy: boolean;
  /** Readers were not shown the version on the page, because another one was saved meanwhile. */
  newer: NewerVersion | null;
  /** Brings that one to the page. */
  onLook: () => void;
  onDo: (what: AssetDoingHere) => void;
  onCurrent: () => void;
  onCompare: (pair: ComparePair) => void;
  onGoBack: (version: number) => void;
  onReaders: (version: number) => void;
  onNavigate: (path: string) => void;
}

const Act = ({ children, busy, onClick }: { children: ReactNode; busy?: false | string; onClick: () => void }) => <Button type="button" variant="link" className="px-0" busy={busy} onClick={() => onClick()}>{children}</Button>;

/** What to know before reading the asset, the most important first. */
export function Notes(props: Props) {
  const { thing, old, approvals } = props;
  const { asset, can, pinned } = thing;
  const waiting = [...approvals.values()].find((a) => a.status === "pending");
  return (
    <div className="grid gap-2 empty:hidden">
      {asset.status?.value === "deprecated" && <Outdated {...props} />}
      {old !== undefined && <Earlier {...props} old={old} />}
      {can && waiting && <Waiting {...props} state={waiting} />}
      {can && pinned !== undefined && pinned < asset.current_version && <Kept {...props} pinned={pinned} />}
      <Checked {...props} />
      <Incomplete {...props} />
    </div>
  );
}

function Outdated({ thing, onNavigate }: Props) {
  const { note, replaced_by: to } = thing.asset.status!;
  const next = useAsset(to ?? "").data;
  return (
    <TopNote tone="warn" title="This asset is outdated." actions={next && <Act onClick={() => onNavigate(`/assets/${encodeURIComponent(next.id)}`)}>Open “{next.name}”</Act>}>{note}</TopNote>
  );
}

function Earlier({ thing, old, onCurrent, onCompare, onGoBack }: Props & { old: number }) {
  const version = thing.versions?.find((v) => v.version === old);
  const who = useName(version?.created_by) || version?.created_by;
  return (
    <TopNote
      title={`You are viewing version ${old}${version ? "," : "."}`}
      actions={
        <>
          <Act onClick={onCurrent}>Back to current version</Act>
          {thing.can && version && <Act onClick={() => onGoBack(old)}>Restore version {old}…</Act>}
          {version && <Act onClick={() => onCompare({ from: old, to: thing.asset.current_version })}>Compare</Act>}
        </>
      }
    >
      {version && <>saved by {who} <When at={version.created_at} />.</>}
    </TopNote>
  );
}

function Waiting({ thing, state, onCompare, onNavigate }: Props & { state: FileApprovalState }) {
  const n = state.version;
  const version = thing.versions?.find((v) => v.version === n);
  const who = useName(version?.created_by) || version?.created_by;
  return (
    <TopNote
      title={`An automation is waiting for approval of version ${n}.`}
      actions={
        <>
          {version && n > 1 && <Act onClick={() => onCompare({ from: n - 1, to: n })}>See the changes</Act>}
          {state.request_id && <Act onClick={() => onNavigate(`/approvals/${encodeURIComponent(state.request_id!)}`)}>Review in Inbox</Act>}
        </>
      }
    >
      {version && <>{who} saved the version <When at={version.created_at} />. </>}The automation uses it after approval. Readers already see version {n}.
    </TopNote>
  );
}

function Saver({ newer: { changed_by: by, changed_at: at } }: { newer: NewerVersion }) {
  const who = useName(by) || by;
  return who ? <>{who} saved it{at && <> <When at={at} /></>}.</> : null;
}

/** Somebody saved a version after the one that was to be shown to readers. It is drawn and read before it is decided on. */
function Refused({ thing, pinned, newer, onLook, actions }: Props & { pinned: number; newer: NewerVersion; actions: ReactNode }) {
  const now = thing.asset.current_version;
  const last = Math.max(now, newer.latest_version);
  return (
    <div role="alert">
      <TopNote tone="warn" title={`Nothing was changed, because version ${last} was saved in the meantime. You were viewing version ${newer.version}.`} actions={now === last ? actions : <Act onClick={onLook}>View version {last}</Act>}>
        {last === newer.latest_version && <Saver newer={newer} />} Readers currently see version {pinned}.
      </TopNote>
    </div>
  );
}

function Kept(props: Props & { pinned: number }) {
  const { thing, old, pinned, busy, newer, onDo, onReaders } = props;
  const now = thing.asset.current_version;
  if (thing.released) return <TopNote title={`Readers see version ${thing.asset.released_version}.`}>The version is set by the application’s release. The latest version is {now}.</TopNote>;
  // Only the version on the page is offered: nobody publishes what they have not seen.
  const show = !old && <Act busy={busy && "Changing…"} onClick={() => onReaders(now)}>Show version {now} to readers</Act>;
  const change = <Act onClick={() => onDo("readers")}>Change…</Act>;
  if (newer) return <Refused {...props} newer={newer} actions={<><Act onClick={() => props.onCompare({ from: newer.version, to: now })}>See the changes</Act>{show}{change}</>} />;
  return <TopNote title={`Readers see version ${pinned}.`} actions={<>{show}{change}</>}>The latest version is {now}.</TopNote>;
}

const DAY = 24 * 60 * 60 * 1000;
const SOON_DAYS = 7;

const daysLeft = (end?: string) => (end ? Math.ceil((Date.parse(end) - Date.now()) / DAY) : Infinity);

function Checked(props: Props) {
  const { asset, can, mayVerify } = props.thing;
  return asset.verification && (can || mayVerify) ? <CheckedNote {...props} check={asset.verification} /> : null;
}

function CheckedNote({ thing, onDo, onCompare, check }: Props & { check: NonNullable<AssetThing["asset"]["verification"]> }) {
  const { asset, mayVerify } = thing;
  const who = useName(check.verified_by) || check.verified_by;
  const again = mayVerify && <Act onClick={() => onDo("verify")}>Verify again…</Act>;
  if (check.changed_since_verified) {
    return (
      <TopNote title="This asset changed after it was verified." actions={<>{thing.history && <Act onClick={() => onCompare({ from: check.verified_version, to: asset.current_version })}>See the changes</Act>}{again}</>}>
        {who} verified version {check.verified_version}. {!mayVerify && "An administrator or a person with permission to verify assets can verify it again."}
      </TopNote>
    );
  }
  const left = daysLeft(check.expires_at);
  if (left > SOON_DAYS) return null;
  return <TopNote title={left <= 1 ? "The verification expires today." : `The verification expires in ${plural(left, "day")}.`} actions={again} />;
}

function Incomplete({ thing }: Props) {
  const { asset, versions } = thing;
  if (!isTruncated(asset.tags)) return null;
  const cut = truncationOf(versions?.find((v) => v.version === asset.current_version)?.metadata);
  return (
    <TopNote tone="warn" title="This asset is incomplete.">
      The export stopped at {cut && cut.limit > 0 ? `the limit of ${sayCount(cut.limit)} ${cut.unit}` : "a limit"}.
    </TopNote>
  );
}

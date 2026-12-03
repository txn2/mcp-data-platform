import { type ReactNode, useState } from "react";
import { Check, ChevronDown } from "lucide-react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Button } from "@/components/ui/button";
import {
  newerThanPublished,
  usePublishLatest,
  usePublishVersion,
  useStopPinning,
} from "@/api/portal/hooks/publishedVersion";
import type { Asset, AssetResponse } from "@/api/portal/types";
import { MarkDialog, errorText } from "./MarkDialog";

/** The fields of an asset the published-version controls read. */
export type PublishedAsset = Pick<Asset, "id" | "current_version" | "published_version" | "released_version" | "status">;

/** What the last publish asked for, for the line that reports it. */
type Attempt = { kind: "publish"; version: number } | { kind: "latest"; version: number } | { kind: "stop" };

/**
 * The Published version menu the owner, an editor and an administrator choose
 * the version readers see from (#2510): Publish this version, Publish latest
 * and Stop pinning. Readers are never shown it; the server refuses a viewer's
 * publish whatever the page shows. An asset in a released application is
 * served its release's version, so the menu says so and offers nothing.
 */
export function PublishedVersionMenu({
  asset,
  viewing,
}: {
  asset: PublishedAsset;
  /** The version on screen: the one Publish this version publishes. */
  viewing: number;
}) {
  const publish = usePublishVersion();
  const latest = usePublishLatest();
  const stop = useStopPinning();
  const [attempt, setAttempt] = useState<Attempt | null>(null);
  const [before, setBefore] = useState<PublishedAsset | null>(null);
  const [answer, setAnswer] = useState<AssetResponse | null>(null);
  const [confirmStop, setConfirmStop] = useState(false);
  const pending = publish.isPending || latest.isPending || stop.isPending;

  function run(a: Attempt) {
    setAttempt(a);
    setBefore(asset);
    setAnswer(null);
    publish.reset();
    latest.reset();
    stop.reset();
    const done = { onSuccess: (r: AssetResponse) => setAnswer(r) };
    if (a.kind === "publish") publish.mutate({ id: asset.id, version: a.version }, done);
    else if (a.kind === "latest") latest.mutate(asset.id, done);
    else stop.mutate(asset.id, { onSuccess: (r) => { setAnswer(r); setConfirmStop(false); } });
  }

  const failed = publish.error ?? latest.error ?? stop.error;

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="sm" data-testid="asset-published-menu" disabled={pending}>
            {triggerLabel(asset)}
            <ChevronDown className="size-3.5" aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-80">
          {(asset.released_version ?? 0) > 0 ? (
            <ReleasedNote released={asset.released_version ?? 0} />
          ) : (
            <MenuItems asset={asset} viewing={viewing} onRun={run} onStop={() => { stop.reset(); setConfirmStop(true); }} />
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      <PublishResult
        attempt={attempt}
        before={before}
        answer={answer}
        pending={pending}
        failed={!confirmStop && !!failed}
        onRetry={() => attempt && run(attempt)}
      />
      <MarkDialog
        open={confirmStop}
        onOpenChange={setConfirmStop}
        title={`Stop pinning version ${asset.published_version ?? 0}?`}
        description={`Readers will see version ${asset.current_version} now, and every version saved after it.`}
        action="Stop pinning"
        pending={stop.isPending}
        error={errorText(stop.error)}
        onAction={() => run({ kind: "stop" })}
      />
    </>
  );
}

/** The menu's trigger: the published version when one is pinned. */
function triggerLabel(asset: PublishedAsset): string {
  const published = asset.published_version ?? 0;
  return published > 0 && !asset.released_version ? `Published: v${published}` : "Published version";
}

/** Publish this version, Publish latest, Stop pinning, and what readers see now. */
function MenuItems({
  asset,
  viewing,
  onRun,
  onStop,
}: {
  asset: PublishedAsset;
  viewing: number;
  onRun: (a: Attempt) => void;
  onStop: () => void;
}) {
  const published = asset.published_version ?? 0;
  const current = asset.current_version;
  return (
    <>
      {viewing !== current && (
        <DropdownMenuItem
          disabled={viewing === published}
          onSelect={() => onRun({ kind: "publish", version: viewing })}
          className="flex-col items-start gap-0"
        >
          <ItemTitle chosen={viewing === published}>Publish version {viewing}</ItemTitle>
          <span className="text-xs text-muted-foreground">The version you are viewing</span>
        </DropdownMenuItem>
      )}
      <DropdownMenuItem
        disabled={published === current}
        onSelect={() => onRun({ kind: "latest", version: current })}
        className="flex-col items-start gap-0"
      >
        <ItemTitle chosen={published === current}>Publish latest</ItemTitle>
        <span className="text-xs text-muted-foreground">Version {current}, the newest</span>
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <DropdownMenuItem disabled={published === 0} onSelect={onStop} className="flex-col items-start gap-0">
        <span className="font-semibold">Stop pinning</span>
        <span className="text-xs text-muted-foreground">Readers see each new version as soon as it is saved</span>
      </DropdownMenuItem>
      <p className="px-2 pt-1 pb-1.5 text-xs text-muted-foreground" data-testid="asset-published-summary">
        {published > 0
          ? `Readers see version ${published}. You and other editors keep working on newer versions.`
          : "Not pinned: readers see the newest version."}
      </p>
    </>
  );
}

/** An item's first line, checked when it is what readers see already. */
function ItemTitle({ chosen, children }: { chosen: boolean; children: ReactNode }) {
  return (
    <span className="flex w-full items-center justify-between font-semibold">
      {children}
      {chosen && <Check className="size-4" aria-label="published" />}
    </span>
  );
}

/**
 * The published-version menu and note the asset page shows (#2510): both for
 * the owner, an editor and an administrator, neither for a reader, who is
 * served the published version as the newest. onSelect opens a version, where
 * the page shows earlier ones.
 */
export function publishedControls({
  asset,
  canEdit,
  selected,
  onSelect,
}: {
  asset: PublishedAsset | undefined;
  canEdit: boolean;
  selected: number | null;
  onSelect?: (version: number | null) => void;
}): { menu: ReactNode; note: ReactNode } {
  if (!asset || !canEdit) return { menu: null, note: null };
  const viewing = selected ?? asset.current_version;
  const open = onSelect && ((v: number | null) => onSelect(v === asset.current_version ? null : v));
  return {
    menu: <PublishedVersionMenu asset={asset} viewing={viewing} />,
    note: <PublishedVersionNote asset={asset} viewing={viewing} onViewVersion={open} />,
  };
}

/** What the menu says on an asset whose application release sets its version. */
function ReleasedNote({ released }: { released: number }) {
  return (
    <div className="space-y-1 px-2 py-1.5 text-sm" data-testid="asset-published-released">
      <p className="font-semibold">Version {released}, set by the application's release</p>
      <p className="text-xs text-muted-foreground">
        This asset's version is set by its application's release. Readers see version {released} until the
        application's next release.
      </p>
    </div>
  );
}

/**
 * The line beside the menu reporting the last publish: in progress, done (and
 * the status it set, #2510: publishing an asset with no status or a Draft one
 * marks it Published), or failed with what readers still see.
 */
function PublishResult({
  attempt,
  before,
  answer,
  pending,
  failed,
  onRetry,
}: {
  attempt: Attempt | null;
  before: PublishedAsset | null;
  answer: AssetResponse | null;
  pending: boolean;
  failed: boolean;
  onRetry: () => void;
}) {
  if (!attempt || !before) return null;
  if (pending) {
    return (
      <span role="status" className="text-xs text-muted-foreground">
        {attempt.kind === "stop" ? "Stopping the pin…" : `Publishing version ${attempt.version}…`}
      </span>
    );
  }
  if (failed) {
    const was = before.published_version ?? 0;
    const still = was > 0 ? `Readers still see version ${was}.` : "Readers still see the newest version.";
    const what =
      attempt.kind === "stop" ? "The pin could not be removed." : `Version ${attempt.version} could not be published.`;
    return (
      <span role="alert" className="flex items-center gap-1.5 text-xs text-destructive">
        {what} {still}
        <Button variant="link" size="xs" className="h-auto px-0" onClick={onRetry}>
          Try again
        </Button>
      </span>
    );
  }
  if (!answer) return null;
  return (
    <span role="status" className="text-xs text-muted-foreground" data-testid="asset-published-result">
      {publishedSentence(before, answer)}
    </span>
  );
}

/** What a finished publish or stop changed, in the reader's words. */
export function publishedSentence(before: Pick<Asset, "status">, after: Pick<Asset, "current_version" | "published_version" | "status">): string {
  const published = after.published_version ?? 0;
  const readers = published > 0 ? `Readers now see version ${published}.` : "Readers now see each new version as soon as it is saved.";
  const statusSet = before.status?.value !== "published" && after.status?.value === "published";
  return statusSet ? `${readers} Status set to Published.` : readers;
}

/**
 * What the owner, an editor and an administrator are told above the content
 * when readers are served an older version than the newest (#2510): which one
 * they are viewing, which one readers see, and the way to the other. It shows
 * beside the Verified note; each names the version it is about. Nothing on an
 * asset that is not pinned behind its newest, and never to a reader.
 */
export function PublishedVersionNote({
  asset,
  viewing,
  onViewVersion,
}: {
  asset: PublishedAsset;
  viewing: number;
  /** Opens a version; null opens the newest. */
  onViewVersion?: (version: number | null) => void;
}) {
  const latest = usePublishLatest();
  if (!newerThanPublished(asset)) return null;
  const published = asset.published_version ?? 0;
  const current = asset.current_version;
  const link = "text-primary hover:underline";
  if (viewing === published) {
    const newer = current - published;
    return (
      <p data-testid="asset-published-note" className="text-sm text-muted-foreground">
        You are viewing version {published}, the published version. There {newer === 1 ? "is 1 newer version" : `are ${newer} newer versions`}.{" "}
        {onViewVersion && (
          <button type="button" className={link} onClick={() => onViewVersion(null)}>
            View latest
          </button>
        )}
      </p>
    );
  }
  return (
    <p data-testid="asset-published-note" className="text-sm text-muted-foreground">
      You are viewing version {viewing}. Readers see version {published}, the published version.{" "}
      {onViewVersion && (
        <button type="button" className={link} onClick={() => onViewVersion(published)}>
          View version {published}
        </button>
      )}
      {viewing === current && (
        <>
          {onViewVersion && " · "}
          <button type="button" className={link} disabled={latest.isPending} onClick={() => latest.mutate(asset.id)}>
            Publish latest
          </button>
        </>
      )}
      {latest.error && (
        <span role="alert" className="block text-xs text-destructive">
          Version {current} could not be published. Readers still see version {published}.
        </span>
      )}
    </p>
  );
}

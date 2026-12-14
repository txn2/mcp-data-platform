import { useCallback, useMemo } from "react";
import { RefreshCw, ShieldCheck } from "lucide-react";
import { useFileScannerSettings, useSetFileScanner } from "@/api/admin/hooks";
import type { FileScannerStatus } from "@/api/admin/types";
import { StatusBadge } from "@/components/cards/StatusBadge";
import { Button } from "@/components/ui/button";
import { ConfigField } from "./connections/fields";
import { SettingsCard } from "./panels";
import { ErrorBanner, SaveButton, SaveFeedbackBanners, UpdatedByMeta } from "./settingsChrome";
import { useSettingsDraft } from "./useSettingsDraft";

const MIB = 1 << 20;

interface Draft {
  address: string;
  timeout: string;
  maxMiB: string;
}

// FileScannerSettingsCard is where files are sent to be checked for viruses
// (#3032), and whether the scanner there answers. A save applies to the next
// scan.
export function FileScannerSettingsCard({ isReadOnly }: { isReadOnly: boolean }) {
  const { data, isLoading, isFetching, error, refetch } = useFileScannerSettings();
  const save = useSetFileScanner();
  const { address, timeout_seconds: timeout, max_bytes: maxBytes } = data ?? {};
  // Made from the settings and not the status, so checking again keeps an
  // edit in progress.
  const server = useMemo<Draft | undefined>(
    () =>
      address === undefined
        ? undefined
        : { address, timeout: String(timeout), maxMiB: String((maxBytes ?? 0) / MIB) },
    [address, timeout, maxBytes],
  );
  const s = useSettingsDraft<Draft>(server);
  const { draft } = s;

  const handleSave = useCallback(() => {
    if (!draft) return;
    s.clearError();
    save.mutate(
      {
        address: draft.address.trim(),
        timeout_seconds: Number(draft.timeout),
        max_bytes: Math.round(Number(draft.maxMiB) * MIB),
      },
      { onSuccess: s.saved, onError: s.failed },
    );
  }, [draft, save, s]);
  const set = (k: keyof Draft) => (v: string) => draft && !isReadOnly && s.edit({ ...draft, [k]: v });

  return (
    <SettingsCard
      icon={ShieldCheck}
      title="File scanner"
      description="The ClamAV server that scripts, forms and messages have files checked for viruses by."
      feedback={<SaveFeedbackBanners saveError={s.saveError} dirty={s.dirty} />}
      action={
        <div className="flex items-center gap-3">
          <UpdatedByMeta updatedBy={data?.updated_by} updatedAt={data?.updated_at} />
          {!isReadOnly && (
            <SaveButton dirty={s.dirty} saving={save.isPending} saveSuccess={s.saveSuccess} onSave={handleSave} />
          )}
        </div>
      }
    >
      {error && <ErrorBanner message={error.message} onRetry={() => void refetch()} />}
      {isLoading || !draft || !data ? (
        !error && <p className="text-sm text-muted-foreground">Loading...</p>
      ) : (
        <div className="max-w-xl space-y-4">
          <ScannerStatus data={data} checking={isFetching} onCheck={() => void refetch()} />
          <fieldset disabled={isReadOnly} className="space-y-4">
            <ConfigField
              label="Address"
              value={draft.address}
              onChange={set("address")}
              placeholder="clamd:3310"
              mono
              help="The host and port clamd listens on. Empty turns scanning off: forms and messages then take files unscanned."
            />
            <div className="grid gap-4 sm:grid-cols-2">
              <ConfigField
                label="Timeout (seconds)"
                type="number"
                value={draft.timeout}
                onChange={set("timeout")}
                help="From 1 to 60. A file with no answer by then counts as not scanned."
              />
              <ConfigField
                label="Largest file (MiB)"
                type="number"
                value={draft.maxMiB}
                onChange={set("maxMiB")}
                help="At most 100, and no more than clamd's StreamMaxLength."
              />
            </div>
          </fieldset>
        </div>
      )}
    </SettingsCard>
  );
}

// ScannerStatus is the saved address and whether clamd answers there now.
function ScannerStatus({ data, checking, onCheck }: { data: FileScannerStatus; checking: boolean; onCheck: () => void }) {
  if (data.status === "not_set") {
    return (
      <div data-testid="scanner-status">
        <StatusBadge variant="neutral">Not set</StatusBadge>
      </div>
    );
  }
  const answering = data.status === "answering";
  return (
    <div className="space-y-1" data-testid="scanner-status">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <span className="font-mono">{data.address}</span>
        <StatusBadge variant={answering ? "success" : "error"}>{answering ? "Answering" : "Unreachable"}</StatusBadge>
        <Button type="button" variant="ghost" size="xs" disabled={checking} onClick={onCheck}>
          <RefreshCw />
          {checking ? "Checking..." : "Check again"}
        </Button>
      </div>
      {!answering && (
        <p className="text-xs text-muted-foreground">
          <span className="break-words font-mono">{data.status_message}</span>. Forms with scanning on are refusing files.
        </p>
      )}
    </div>
  );
}

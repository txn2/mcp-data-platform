import { useCallback, useMemo } from "react";
import { FolderArchive } from "lucide-react";
import { useResourceSettings, useSetResourceSettings, type ResourceSettingsResponse } from "@/api/admin/hooks";
import { ConfigField } from "./connections/fields";
import { SettingsCard } from "./panels";
import { ErrorBanner, SaveButton, SaveFeedbackBanners, UpdatedByMeta } from "./settingsChrome";
import { useSettingsDraft } from "./useSettingsDraft";

const GIB = 1 << 30;

interface Draft {
  zipGiB: string;
}

/** gib is bytes as a number of GB a person types, without trailing zeros. */
function gib(bytes: number): string {
  return String(Math.round((bytes / GIB) * 100) / 100);
}

/** zipValid is a draft whose size is a positive, finite number of GB. */
function zipValid(draft: Draft | undefined): draft is Draft {
  return !!draft && Number(draft.zipGiB) > 0 && Number.isFinite(Number(draft.zipGiB));
}

// ResourcesSettingsCard is how large a zip of a folder may be (#3153): a
// folder's Download and Copy link hold every file beneath it up to this size.
export function ResourcesSettingsCard({ isReadOnly }: { isReadOnly: boolean }) {
  const { data, isLoading, error, refetch } = useResourceSettings();
  const save = useSetResourceSettings();
  const zip = data?.zip_max_bytes;
  const fallback = data?.default_zip_max_bytes;
  const server = useMemo<Draft | undefined>(
    () => (zip === undefined || fallback === undefined ? undefined : { zipGiB: gib(zip || fallback) }),
    [zip, fallback],
  );
  const s = useSettingsDraft<Draft>(server);
  const { draft } = s;
  const valid = zipValid(draft);

  const handleSave = useCallback(() => {
    if (!draft || !valid) return;
    s.clearError();
    save.mutate({ zip_max_bytes: Math.round(Number(draft.zipGiB) * GIB) }, { onSuccess: s.saved, onError: s.failed });
  }, [draft, valid, save, s]);

  return (
    <SettingsCard
      icon={FolderArchive}
      title="Resources"
      description="How large a download of a whole folder can be."
      feedback={<SaveFeedbackBanners saveError={s.saveError} dirty={s.dirty} />}
      action={
        <div className="flex items-center gap-3">
          <UpdatedByMeta updatedBy={data?.updated_by} updatedAt={data?.updated_at} />
          {!isReadOnly && <SaveButton dirty={s.dirty && valid} saving={save.isPending} saveSuccess={s.saveSuccess} onSave={handleSave} />}
        </div>
      }
    >
      <ResourcesSettingsBody
        data={data}
        draft={draft}
        isLoading={isLoading}
        error={error}
        onRetry={() => void refetch()}
        isReadOnly={isReadOnly}
        onEdit={s.edit}
      />
    </SettingsCard>
  );
}

// ResourcesSettingsBody is the card's field, or why it is not shown yet.
function ResourcesSettingsBody({
  data,
  draft,
  isLoading,
  error,
  onRetry,
  isReadOnly,
  onEdit,
}: {
  data: ResourceSettingsResponse | undefined;
  draft: Draft | undefined;
  isLoading: boolean;
  error: Error | null;
  onRetry: () => void;
  isReadOnly: boolean;
  onEdit: (next: Draft) => void;
}) {
  return (
    <>
      {error && <ErrorBanner message={error.message} onRetry={onRetry} />}
      {isLoading || !draft || !data ? (
        !error && <p className="text-sm text-muted-foreground">Loading...</p>
      ) : (
        <fieldset disabled={isReadOnly} className="max-w-xl">
          <ConfigField
            label="Largest folder zip (GB)"
            type="number"
            value={draft.zipGiB}
            onChange={(v) => !isReadOnly && onEdit({ zipGiB: v })}
            help={`A folder's Download or Copy link is refused past this size. The zip is streamed, so its size does not use server memory. The default is ${gib(data.default_zip_max_bytes)} GB.`}
          />
        </fieldset>
      )}
    </>
  );
}

import { useCallback, useMemo } from "react";
import { FolderArchive } from "lucide-react";
import { useResourceSettings, useSetResourceSettings, type ResourceSettingsResponse } from "@/api/admin/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { ConfigField } from "./connections/fields";
import { SettingsCard } from "./panels";
import { LIMIT_GROUPS, changesOf, draftOf, draftValid, limitError, sourceWords, words, type LimitDraft, type LimitField } from "./resourceLimits";
import { ErrorBanner, SaveButton, SaveFeedbackBanners, UpdatedByMeta } from "./settingsChrome";
import { useSettingsDraft } from "./useSettingsDraft";

// ResourcesSettingsCard is how large an upload, an extracted archive and a zip
// of a folder may be (#3153, #3572): each limit, where the one in force comes
// from, and what applies once it is cleared.
export function ResourcesSettingsCard({ isReadOnly }: { isReadOnly: boolean }) {
  const { data, isLoading, error, refetch } = useResourceSettings();
  const save = useSetResourceSettings();
  const server = useMemo(() => draftOf(data), [data]);
  const s = useSettingsDraft<LimitDraft>(server);
  const { draft } = s;
  const valid = draftValid(draft, data);

  const handleSave = useCallback(() => {
    if (!draft || !server || !valid) return;
    s.clearError();
    save.mutate(changesOf(draft, server), { onSuccess: s.saved, onError: s.failed });
  }, [draft, server, valid, save, s]);

  return (
    <SettingsCard
      icon={FolderArchive}
      title="Resources"
      description="How large an upload, an extracted archive and a folder download can be."
      feedback={<SaveFeedbackBanners saveError={s.saveError} dirty={s.dirty} />}
      action={
        <div className="flex items-center gap-3">
          <SavedBy data={data} />
          {!isReadOnly && <SaveButton dirty={s.dirty && valid} saving={save.isPending} saveSuccess={s.saveSuccess} onSave={handleSave} />}
        </div>
      }
    >
      {error && <ErrorBanner message={error.message} onRetry={() => void refetch()} />}
      {isLoading && <p className="text-sm text-muted-foreground">Loading...</p>}
      {draft && data && <Limits data={data} draft={draft} isReadOnly={isReadOnly} onEdit={s.edit} />}
    </SettingsCard>
  );
}

// SavedBy is who last saved the section, and when.
function SavedBy({ data }: { data: ResourceSettingsResponse | undefined }) {
  return <UpdatedByMeta updatedBy={data?.updated_by} updatedAt={data?.updated_at} />;
}

// Limits is the card's fields by what they limit.
function Limits({
  data,
  draft,
  isReadOnly,
  onEdit,
}: {
  data: ResourceSettingsResponse;
  draft: LimitDraft;
  isReadOnly: boolean;
  onEdit: (next: LimitDraft) => void;
}) {
  return (
    <fieldset disabled={isReadOnly} className="max-w-3xl space-y-6">
      {LIMIT_GROUPS.map((group) => (
        <section key={group.title} className="space-y-3" aria-label={group.title}>
          <h4 className="text-sm font-medium">{group.title}</h4>
          <div className="grid gap-4 sm:grid-cols-2">
            {group.fields.map((f) => (
              <Limit key={f.name} field={f} data={data} value={draft[f.name]} onChange={(v) => !isReadOnly && onEdit({ ...draft, [f.name]: v })} />
            ))}
          </div>
          {group.title === "Uploads" && (
            <Alert>
              <AlertDescription>
                A proxy in front of the platform has an upload limit of its own. If a file under the limit here is still refused, raise the
                proxy's limit too.
              </AlertDescription>
            </Alert>
          )}
        </section>
      ))}
    </fieldset>
  );
}

// Limit is one field: the value typed, and which one is in force.
function Limit({ field, data, value, onChange }: { field: LimitField; data: ResourceSettingsResponse; value: string; onChange: (v: string) => void }) {
  const limit = data.limits[field.name];
  return (
    <div className="space-y-1.5">
      <ConfigField
        label={field.label}
        type="number"
        value={value}
        placeholder={`Not set: ${words(field, limit.unset_value)}`}
        onChange={onChange}
        error={limitError(field, limit, value)}
        help={field.help}
      />
      <p className="text-xs break-words">{sourceWords(field, limit)}</p>
    </div>
  );
}

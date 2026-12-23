import { useCallback, useMemo } from "react";
import { CalendarX } from "lucide-react";
import {
  recipientsOf,
  useScriptRunAlert,
  useSetScriptRunAlert,
  type AlertRecipients,
} from "@/api/admin/hooks";
import { WhoIsTold } from "./WhoIsTold";
import { SettingsCard } from "./panels";
import { SaveButton, SaveFeedbackBanners, SettingsWait, UpdatedByMeta } from "./settingsChrome";
import { useSettingsDraft } from "./useSettingsDraft";

// The scheduled-run failure alert (#1724, #2909). A failed scheduled run
// always tells its automation's owner, who can fix it; this card names who
// else hears of it, for every automation at once: an operations persona, a
// person, the channels a team watches.
export function ScriptRunAlertCard({ isReadOnly }: { isReadOnly: boolean }) {
  const { data: settings, isLoading, error, refetch } = useScriptRunAlert();
  const save = useSetScriptRunAlert();
  const server = useMemo(() => (settings ? recipientsOf(settings.recipients) : undefined), [settings]);
  const s = useSettingsDraft<AlertRecipients>(server);
  const recipients = s.draft;

  const handleSave = useCallback(() => {
    if (!recipients) return;
    s.clearError();
    save.mutate({ recipients }, { onSuccess: s.saved, onError: s.failed });
  }, [recipients, save, s]);

  return (
    <SettingsCard
      icon={CalendarX}
      title="Run failures"
      description="When a scheduled run of an automation fails. An automation that keeps failing posts to a channel once per its repeat window, and the next post says how many failures were held back."
      feedback={<SaveFeedbackBanners saveError={s.saveError} dirty={s.dirty} />}
      action={
        <>
          <UpdatedByMeta updatedBy={settings?.updated_by} updatedAt={settings?.updated_at} />
          {!isReadOnly && recipients && (
            <SaveButton dirty={s.dirty} saving={save.isPending} saveSuccess={s.saveSuccess} onSave={handleSave} />
          )}
        </>
      }
    >
      {isLoading || !recipients ? (
        <SettingsWait what="The people to tell" failed={!!error} onRetry={() => void refetch()} />
      ) : (
        <WhoIsTold
          value={recipients}
          disabled={isReadOnly}
          kind="Automations"
          ownerNote="The automation's owner is always told. Anyone added here is told as well."
          onChange={s.edit}
        />
      )}
    </SettingsCard>
  );
}

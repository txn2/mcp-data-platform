import { useCallback, useMemo } from "react";
import { BellRing } from "lucide-react";

import {
  recipientsOf,
  useAPIChangeSettings,
  useSaveAPIChangeSettings,
  type AlertRecipients,
} from "@/api/admin/hooks";
import { WhoIsTold } from "../WhoIsTold";
import { SettingsCard } from "../panels";
import { SaveButton, SaveFeedbackBanners, SettingsWait } from "../settingsChrome";
import { useSettingsDraft } from "../useSettingsDraft";

// API changes (#2483, #2486, #2909), Admin > Settings > Alerts: who is told
// of an API spec's change report and an upstream's warning about an
// operation. One setting for every catalog and connection, as Run failures is
// one for every automation.
export function ChangeNotificationsCard({ isReadOnly }: { isReadOnly: boolean }) {
  const { data: settings, isLoading, error, refetch } = useAPIChangeSettings();
  const save = useSaveAPIChangeSettings();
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
      icon={BellRing}
      title="API changes"
      description="Who is told when a check finds a catalog's upstream spec changed, and when an upstream first marks an operation deprecated, sunset or removed. Each report names the operations that changed and the scripts, endpoints and prompts that use them."
      feedback={<SaveFeedbackBanners saveError={s.saveError} dirty={s.dirty} />}
      action={
        !isReadOnly && recipients && (
          <SaveButton dirty={s.dirty} saving={save.isPending} saveSuccess={s.saveSuccess} onSave={handleSave} />
        )
      }
    >
      {isLoading || !recipients ? (
        <SettingsWait what="The people to tell" failed={!!error} onRetry={() => void refetch()} />
      ) : (
        <WhoIsTold value={recipients} disabled={isReadOnly} onChange={s.edit} />
      )}
    </SettingsCard>
  );
}

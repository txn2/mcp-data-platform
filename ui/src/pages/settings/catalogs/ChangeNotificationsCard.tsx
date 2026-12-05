import { useCallback, useEffect, useState } from "react";
import { BellRing } from "lucide-react";

import {
  NO_RECIPIENTS,
  recipientsOf,
  useAPIChangeSettings,
  useSaveAPIChangeSettings,
  type AlertRecipients,
} from "@/api/admin/hooks";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { WhoIsTold } from "../WhoIsTold";
import { SettingsCard } from "../panels";
import { SaveButton, SaveFeedbackBanners } from "../settingsChrome";

// API changes (#2483, #2486, #2909), Admin > Settings > Alerts: who is told
// of an API spec's change report and an upstream's warning about an
// operation. One setting for every catalog and connection, as Run failures is
// one for every automation.
export function ChangeNotificationsCard({ isReadOnly }: { isReadOnly: boolean }) {
  const { data: settings, isLoading } = useAPIChangeSettings();
  const save = useSaveAPIChangeSettings();
  const [recipients, setRecipients] = useState<AlertRecipients>(NO_RECIPIENTS);
  const [dirty, setDirty] = useState(false);
  useUnsavedChangesGuard(dirty);
  const [saveSuccess, setSaveSuccess] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);

  useEffect(() => {
    if (!settings) return;
    setRecipients(recipientsOf(settings.recipients));
    setDirty(false);
  }, [settings]);

  const handleChange = useCallback((next: AlertRecipients) => {
    setRecipients(next);
    setDirty(true);
    setSaveSuccess(false);
    setSaveError(null);
  }, []);

  const handleSave = useCallback(() => {
    setSaveError(null);
    save.mutate(
      { recipients },
      {
        onSuccess: () => {
          setDirty(false);
          setSaveSuccess(true);
          setTimeout(() => setSaveSuccess(false), 2500);
        },
        onError: (err) => setSaveError(err instanceof Error ? err.message : "Failed to save"),
      },
    );
  }, [recipients, save]);

  return (
    <SettingsCard
      icon={BellRing}
      title="API changes"
      description="Who is told when a check finds a catalog's upstream spec changed, and when an upstream first marks an operation deprecated, sunset or removed. Each report names the operations that changed and the scripts, endpoints and prompts that use them."
      feedback={<SaveFeedbackBanners saveError={saveError} dirty={dirty} />}
      action={
        !isReadOnly && (
          <SaveButton dirty={dirty} saving={save.isPending} saveSuccess={saveSuccess} onSave={handleSave} />
        )
      }
    >
      {isLoading ? (
        <p className="text-sm text-muted-foreground">Loading...</p>
      ) : (
        <WhoIsTold value={recipients} disabled={isReadOnly} onChange={handleChange} />
      )}
    </SettingsCard>
  );
}

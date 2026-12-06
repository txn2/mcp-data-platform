import { useState, useEffect, useCallback } from "react";
import { CalendarX } from "lucide-react";
import {
  NO_RECIPIENTS,
  recipientsOf,
  useScriptRunAlert,
  useSetScriptRunAlert,
  type AlertRecipients,
} from "@/api/admin/hooks";
import { WhoIsTold } from "./WhoIsTold";
import { SettingsCard } from "./panels";
import { SaveButton, SaveFeedbackBanners, UpdatedByMeta } from "./settingsChrome";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";

// The scheduled-run failure alert (#1724, #2909). A failed scheduled run
// always tells its automation's owner, who can fix it; this card names who
// else hears of it, for every automation at once: an operations persona, a
// person, the channels a team watches.
export function ScriptRunAlertCard({ isReadOnly }: { isReadOnly: boolean }) {
  const { data: settings, isLoading } = useScriptRunAlert();
  const save = useSetScriptRunAlert();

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
      icon={CalendarX}
      title="Run failures"
      description="When a scheduled run of an automation fails. An automation that keeps failing posts to a channel once per its repeat window, and the next post says how many failures were held back."
      feedback={<SaveFeedbackBanners saveError={saveError} dirty={dirty} />}
      action={
        <>
          <UpdatedByMeta updatedBy={settings?.updated_by} updatedAt={settings?.updated_at} />
          {!isReadOnly && (
            <SaveButton dirty={dirty} saving={save.isPending} saveSuccess={saveSuccess} onSave={handleSave} />
          )}
        </>
      }
    >
      {isLoading ? (
        <p className="text-sm text-muted-foreground">Loading...</p>
      ) : (
        <WhoIsTold
          value={recipients}
          disabled={isReadOnly}
          kind="Automations"
          ownerNote="The automation's owner is always told. Anyone added here is told as well."
          onChange={handleChange}
        />
      )}
    </SettingsCard>
  );
}

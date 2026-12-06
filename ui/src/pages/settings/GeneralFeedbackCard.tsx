import { useCallback, useEffect, useState } from "react";
import { Megaphone } from "lucide-react";
import { NO_RECIPIENTS, recipientsOf, useGeneralFeedback, useSetGeneralFeedback } from "@/api/admin/hooks";
import type {
  GeneralFeedbackSettings,
  GeneralFeedbackView,
} from "@/api/admin/types";
import { Label } from "@/components/ui/label";
import { SettingsCard } from "./panels";
import { WhoIsTold } from "./WhoIsTold";
import {
  ErrorBanner,
  ReadOnlyBanner,
  SaveButton,
  SaveFeedbackBanners,
  UpdatedByMeta,
  WarningBanner,
} from "./settingsChrome";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";

// GeneralFeedbackCard is who is told when someone posts to the General
// feedback channel (#2603): a thread there has no item, so no owner and nobody
// it is shared with, and without this list a post reached nobody.

const EMPTY: GeneralFeedbackSettings = {
  recipients: NO_RECIPIENTS,
  acknowledge_author: false,
};

function formFrom(v: GeneralFeedbackView): GeneralFeedbackSettings {
  return {
    recipients: recipientsOf(v.recipients),
    acknowledge_author: v.acknowledge_author,
  };
}

// NobodyWarning names why the saved list reaches nobody: the chosen personas
// that have no people with an address, when that is the reason.
function NobodyWarning({ view }: { view: GeneralFeedbackView }) {
  const empty = view.persona_options
    .filter((p) => recipientsOf(view.recipients).personas.includes(p.name) && p.people === 0)
    .map((p) => p.display_name || p.name);
  return (
    <WarningBanner>
      <strong>A new post reaches nobody.</strong>{" "}
      {empty.length > 0 &&
        `${empty.join(", ")} ${empty.length === 1 ? "has" : "have"} no people with an address: nobody whose roles map to ${empty.length === 1 ? "it" : "them"} has signed in. `}
      Choose another persona, add an address, or choose a channel.
    </WarningBanner>
  );
}

// useListDraft is the card's edit state: the form seeded from the saved list,
// whether it changed, and the outcome of the last save.
function useListDraft(view: GeneralFeedbackView | undefined) {
  const save = useSetGeneralFeedback();
  const [form, setForm] = useState<GeneralFeedbackSettings>(EMPTY);
  const [dirty, setDirty] = useState(false);
  useUnsavedChangesGuard(dirty);
  const [saveSuccess, setSaveSuccess] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);

  useEffect(() => {
    if (!view) return;
    setForm(formFrom(view));
    setDirty(false);
  }, [view]);

  const edit = useCallback((patch: Partial<GeneralFeedbackSettings>) => {
    setForm((prev) => ({ ...prev, ...patch }));
    setDirty(true);
    setSaveSuccess(false);
    setSaveError(null);
  }, []);

  const handleSave = useCallback(() => {
    setSaveError(null);
    save.mutate(form, {
      onSuccess: () => {
        setDirty(false);
        setSaveSuccess(true);
        setTimeout(() => setSaveSuccess(false), 2500);
      },
      onError: (err) =>
        setSaveError(err instanceof Error ? err.message : "Failed to save"),
    });
  }, [form, save]);

  return {
    form,
    dirty,
    saveSuccess,
    saveError,
    saving: save.isPending,
    edit,
    handleSave,
  };
}

// ListNotices states why the section cannot do its job: the saved list
// reaches nobody, the settings are read-only, or the list did not load.
function ListNotices({
  view,
  isReadOnly,
  loadFailed,
  onRetry,
}: {
  view: GeneralFeedbackView | undefined;
  isReadOnly: boolean;
  loadFailed: boolean;
  onRetry: () => void;
}) {
  return (
    <>
      {view?.warnings.includes("reaches_nobody") && (
        <NobodyWarning view={view} />
      )}
      {isReadOnly && <ReadOnlyBanner />}
      {loadFailed && (
        <ErrorBanner
          message="Failed to load the General feedback list."
          onRetry={onRetry}
        />
      )}
    </>
  );
}

export function GeneralFeedbackCard({ isReadOnly }: { isReadOnly: boolean }) {
  const {
    data: view,
    isLoading,
    error: loadError,
    refetch,
  } = useGeneralFeedback();
  const d = useListDraft(view);
  return (
    <SettingsCard
      icon={Megaphone}
      title="General feedback"
      description="Who is told when someone posts to General feedback in the Inbox. These people also hear about every reply, as an item's owner does, and can change a General thread's status."
      notices={
        <ListNotices
          view={view}
          isReadOnly={isReadOnly}
          loadFailed={!!loadError}
          onRetry={() => void refetch()}
        />
      }
      feedback={<SaveFeedbackBanners saveError={d.saveError} dirty={d.dirty} />}
      action={
        <>
          {view && !view.updated_by && (
            <span className="text-xs text-muted-foreground">Default</span>
          )}
          <UpdatedByMeta
            updatedBy={view?.updated_by}
            updatedAt={view?.updated_at}
          />
          {!isReadOnly && (
            <SaveButton
              dirty={d.dirty}
              saving={d.saving}
              saveSuccess={d.saveSuccess}
              onSave={d.handleSave}
            />
          )}
        </>
      }
    >
      {isLoading || !view ? (
        <p className="text-sm text-muted-foreground">Loading...</p>
      ) : (
        <ListForm
          form={d.form}
          isReadOnly={isReadOnly}
          onEdit={d.edit}
        />
      )}
    </SettingsCard>
  );
}

// ListForm edits the list: who is told (#2909) and the acknowledgement.
function ListForm({
  form,
  isReadOnly,
  onEdit: edit,
}: {
  form: GeneralFeedbackSettings;
  isReadOnly: boolean;
  onEdit: (patch: Partial<GeneralFeedbackSettings>) => void;
}) {
  return (
    <div className="max-w-2xl space-y-5">
      <WhoIsTold
        value={form.recipients}
        disabled={isReadOnly}
        kind="Feedback"
        channelsHelp="A new post is also sent to each channel chosen here. Replies are not."
        onChange={(recipients) => edit({ recipients })}
      />
      <div className="flex items-start gap-2">
        <input
          id="general-feedback-ack"
          type="checkbox"
          className="mt-1"
          checked={form.acknowledge_author}
          disabled={isReadOnly}
          onChange={(e) => edit({ acknowledge_author: e.target.checked })}
        />
        <Label
          htmlFor="general-feedback-ack"
          className="block text-sm font-normal"
        >
          Tell the author it was received
          <span className="block text-xs text-muted-foreground">
            Sends the person who posted an email saying their post went to the
            people who handle feedback. It does not name them.
          </span>
        </Label>
      </div>
    </div>
  );
}

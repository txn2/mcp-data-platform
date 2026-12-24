import { Button } from "@/components/ui/button";
import { Loading, Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { LoadFailed } from "@/components/patterns/LoadFailed";
import { cn } from "@/lib/utils";

// Chrome shared by the cards on the platform settings page: the banners that
// explain why a section cannot act, the save button, and the last-write meta.
// Every section states those things the same way, so they are written once
// here rather than per card.

// A banner spans the full width of the card it sits in.
const bannerClass = "rounded-none px-5";

export function ErrorBanner({
  message,
  onRetry,
}: {
  message: string;
  onRetry?: () => void;
}) {
  return (
    <Note tone="error" className={bannerClass}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 flex-1">{message}</span>
        {onRetry && <Button type="button" variant="outline" onClick={onRetry}>Try again</Button>}
      </div>
    </Note>
  );
}

// WarningBanner states a condition that is saved and accepted but leaves the
// section unable to do its job. It never blocks an edit.
export function WarningBanner({ children, className, ...props }: React.ComponentProps<"div">) {
  return (
    <div {...props}>
      <Note tone="warn" className={cn(bannerClass, className)}>{children}</Note>
    </div>
  );
}

// ReadOnlyBanner explains why the section cannot be edited, and who can change
// that -- never a bare refusal.
export function ReadOnlyBanner() {
  return (
    <Note className={bannerClass}>
      <b>Nothing here can be changed.</b> This platform has no database to save settings in. The person who installed it can add one with <code className="font-mono text-code">database.dsn</code> in the configuration file.
    </Note>
  );
}

export function SaveButton({
  dirty,
  saving,
  saveSuccess,
  onSave,
  disabled,
}: {
  dirty: boolean;
  saving: boolean;
  saveSuccess: boolean;
  onSave: () => void;
  // disabled blocks a save the server would refuse anyway, so the refusal is
  // visible on the button rather than arriving as an error after the click.
  disabled?: boolean;
}) {
  return (
    <Button type="button" onClick={onSave} disabled={!dirty || saving || disabled} busy={saving && "Saving…"} done={saveSuccess && "Saved"}>
      Save
    </Button>
  );
}

// UpdatedByMeta names who last wrote the section, so a surprising setting has
// an author to ask.
export function UpdatedByMeta({
  updatedBy,
  updatedAt,
}: {
  updatedBy?: string;
  updatedAt?: string;
}) {
  if (!updatedBy) return null;
  return (
    <span className="text-xs text-muted-foreground wrap-anywhere">
      Last saved by {updatedBy}
      {updatedAt && <>, <When at={updatedAt} /></>}
    </span>
  );
}

// UnsavedChangesBanner is the standing reminder that the form differs from
// what the server holds.
export function UnsavedChangesBanner() {
  return <WarningBanner>You have unsaved changes</WarningBanner>;
}

// SettingsWait stands where a section's form will be until its saved value has
// arrived: loading, or why it did not load. A section renders its form only
// over a value the server sent, so nothing can be saved over one nobody has
// seen (#3541).
export function SettingsWait({
  what = "These settings",
  failed,
  onRetry,
}: {
  // what is plural: "The people to tell".
  what?: string;
  failed: boolean;
  onRetry: () => void;
}) {
  if (!failed) return <Loading />;
  return (
    <LoadFailed title={`${what} could not be loaded`} onRetry={onRetry}>
      Nothing here can be changed until they are.
    </LoadFailed>
  );
}

// AlertStatusBanners states why an alert settings section cannot act, before
// the form that configures it: warnings the server raised against the SAVED
// configuration, and file-config mode.
//
// Shared by every operator-alert card (#803, #1287, #1694) so the three report
// the same states in the same order.
export function AlertStatusBanners({
  warnings,
  isReadOnly,
}: {
  warnings: string[];
  isReadOnly: boolean;
}) {
  return (
    <>
      {warnings.map((warning) => (
        <WarningBanner key={warning}>{warning}</WarningBanner>
      ))}
      {isReadOnly && <ReadOnlyBanner />}
    </>
  );
}

// SaveFeedbackBanners reports the outcome of the last save attempt and the
// standing unsaved-changes state.
export function SaveFeedbackBanners({
  saveError,
  dirty,
}: {
  saveError: string | null;
  dirty: boolean;
}) {
  return (
    <>
      {saveError && <ErrorBanner message={saveError} />}
      {dirty && !saveError && <UnsavedChangesBanner />}
    </>
  );
}

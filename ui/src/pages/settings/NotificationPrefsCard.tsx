import { useCallback, useState } from "react";
import { Bell, Check, Settings } from "lucide-react";
import {
  EMAIL_CATEGORIES,
  useNotificationPrefs,
  useSetNotificationPrefs,
  type EmailCategory,
  type NotificationMode,
  type NotificationPrefs,
} from "@/api/portal/hooks";
import { useAuthStore } from "@/stores/auth";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { SettingsCard } from "./panels";
import { ErrorBanner, WarningBanner } from "./settingsChrome";

// NotificationPrefsCard is Settings > Notifications (#631, #2906): for each
// kind of notification, whether it is also emailed, and when. Everything a
// person is told reaches their Inbox whatever they choose here. Each change
// saves at once and names what it changed when it fails.

const MODES: { value: NotificationMode; label: string }[] = [
  { value: "immediate", label: "Immediately" },
  { value: "daily", label: "Daily digest" },
  { value: "off", label: "Off" },
];

const modeLabel = (m: NotificationMode) => MODES.find((x) => x.value === m)?.label ?? m;

/** What each kind is, as Settings lists it. */
export const CATEGORY_TEXT: Record<EmailCategory, { label: string; help: string }> = {
  share: { label: "Shares", help: "Something is shared with you, or with a persona you are in." },
  comment: {
    label: "Feedback",
    help: "Replies, status changes and validation requests on feedback you raised or on what you own.",
  },
  mention: { label: "Mentions", help: "Someone names you with @." },
  approval: {
    label: "Approvals",
    help: "Requests waiting on your decision, access requests included, and the answers to yours.",
  },
  alert: {
    label: "Alerts",
    help: "Storage, webhook, application database, API change and platform feedback alerts an administrator sends you.",
  },
  script_run: {
    label: "Automations",
    help: "A scheduled run of an automation you own fails, or a library it loads is no longer trusted.",
  },
  connection_auth: { label: "Connections", help: "A connection you signed in to needs you to sign in again." },
  review_queue: {
    label: "Knowledge review",
    help: "The knowledge review queue has waited too long, when an administrator sends it to you.",
  },
  verification: { label: "Verification", help: "A Verified badge you put or own expires within a week." },
  channel: { label: "Channels", help: "Messages sent to an email channel that lists your address." },
  message: { label: "Messages", help: "Someone, or their automation, sends you a message or a report." },
};

/** sharedMode is the mode every kind has, or null when they differ. */
export function sharedMode(prefs: NotificationPrefs): NotificationMode | null {
  const modes = new Set(EMAIL_CATEGORIES.map((c) => prefs.categories[c]));
  return modes.size === 1 ? [...modes][0]! : null;
}

function Modes({
  name,
  mode,
  disabled,
  onSelect,
}: {
  name: string;
  mode: NotificationMode | null;
  disabled: boolean;
  onSelect: (mode: NotificationMode) => void;
}) {
  return (
    <div role="radiogroup" aria-label={name} className="flex flex-wrap gap-1.5">
      {MODES.map((m) => (
        <Button
          key={m.value}
          type="button"
          role="radio"
          variant="ghost"
          size="xs"
          aria-checked={mode === m.value}
          disabled={disabled}
          onClick={() => mode !== m.value && onSelect(m.value)}
          className={cn(
            "border",
            mode === m.value
              ? "border-primary/30 bg-primary/10 text-primary hover:bg-primary/10 hover:text-primary"
              : "text-muted-foreground",
          )}
        >
          {m.label}
        </Button>
      ))}
    </div>
  );
}

function Row({ label, help, children }: { label: string; help?: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-2 border-b py-3 last:border-b-0 sm:flex-row sm:items-center sm:justify-between">
      <div className="min-w-0">
        <p className="text-sm font-medium">{label}</p>
        {help && <p className="text-xs text-muted-foreground">{help}</p>}
      </div>
      <div className="shrink-0">{children}</div>
    </div>
  );
}

// NoMailServer says nothing is emailed: there is no mail server. The choices
// stay visible, greyed; an administrator gets the way to set one up (#1099).
function NoMailServer({ onNavigate }: { onNavigate?: (path: string) => void }) {
  const isAdmin = useAuthStore((s) => s.isAdmin());
  return (
    <WarningBanner data-testid="no-delivery-notice">
      <p className="font-medium">No mail server on this platform</p>
      <p>Email is not set up on this platform, so nothing is emailed. Everything still reaches your Inbox.</p>
      <p>The choices below stay visible and greyed. An administrator sets up email in Admin &gt; Settings &gt; Email.</p>
      {isAdmin && (
        <Button
          type="button"
          variant="link"
          size="xs"
          onClick={() => onNavigate?.("/admin/settings/email")}
          className="mt-1 h-auto px-0 text-current underline underline-offset-2"
        >
          <Settings />
          Set up email
        </Button>
      )}
    </WarningBanner>
  );
}

/** keptText says how long the Inbox keeps what the person is told. */
function keptText(days: number | undefined): string {
  return days && days > 0 ? `stays in your Inbox for ${days} days` : "reaches your Inbox";
}

/** Choices is each kind's email choice, every kind at once, and Account, which is always emailed. */
function Choices({
  prefs,
  noDelivery,
  pending,
  save,
}: {
  prefs: NotificationPrefs;
  noDelivery: boolean;
  pending: boolean;
  save: (changes: Partial<Record<EmailCategory, NotificationMode>>, what: string, was: string) => void;
}) {
  const disabled = noDelivery || pending;
  const modeOf = (c: EmailCategory) => prefs.categories[c] ?? "immediate";
  return (
    <div
      data-testid="notification-categories"
      className={cn(noDelivery && "pointer-events-none opacity-50")}
      aria-disabled={noDelivery}
    >
      <Row label="Every kind">
        <Modes
          name="Every kind"
          mode={sharedMode(prefs)}
          disabled={disabled}
          onSelect={(mode) => {
            const all = Object.fromEntries(EMAIL_CATEGORIES.map((c) => [c, mode]));
            const was = sharedMode(prefs);
            save(all, "every kind", was ? modeLabel(was) : "what each kind had");
          }}
        />
      </Row>
      {EMAIL_CATEGORIES.map((c) => (
        <Row key={c} label={CATEGORY_TEXT[c].label} help={CATEGORY_TEXT[c].help}>
          <Modes
            name={CATEGORY_TEXT[c].label}
            mode={modeOf(c)}
            disabled={disabled}
            onSelect={(mode) => save({ [c]: mode }, CATEGORY_TEXT[c].label, modeLabel(modeOf(c)))}
          />
        </Row>
      ))}
      <Row
        label="Account"
        help="An administrator changes how you sign in, such as adding an address. Always emailed, so a change you did not make reaches you."
      >
        <span className="inline-flex rounded-md border px-2 py-1 text-xs text-muted-foreground">Immediately</span>
      </Row>
    </div>
  );
}

export function NotificationPrefsCard({ onNavigate }: { onNavigate?: (path: string) => void }) {
  const { data: prefs, isLoading, error: loadError, refetch } = useNotificationPrefs();
  const setPrefs = useSetNotificationPrefs();
  const [saved, setSaved] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);

  const save = useCallback(
    (changes: Partial<Record<EmailCategory, NotificationMode>>, what: string, was: string) => {
      setSaveError(null);
      setSaved(false);
      setPrefs.mutate(
        { categories: changes },
        {
          onSuccess: () => {
            setSaved(true);
            setTimeout(() => setSaved(false), 2500);
          },
          onError: () => setSaveError(`Your change to ${what} was not saved. It is back to ${was}. Try again.`),
        },
      );
    },
    [setPrefs],
  );

  // A false flag is the only signal that delivery is unavailable: an absent
  // field (an older server) must leave the controls live.
  const noDelivery = prefs?.delivery_available === false;
  const keep = keptText(prefs?.inbox_retention_days);

  return (
    <SettingsCard
      icon={Bell}
      title="Notifications"
      description={`Everything you are told ${keep}, whatever you choose here. These choose which kinds are also emailed, and when.`}
      notices={
        loadError && (
          <ErrorBanner message="Notification settings could not be loaded." onRetry={() => void refetch()} />
        )
      }
      feedback={
        <>
          {saveError && <ErrorBanner message={saveError} />}
          {noDelivery && <NoMailServer onNavigate={onNavigate} />}
        </>
      }
      action={
        saved && (
          <Badge variant="success">
            <Check />
            Saved
          </Badge>
        )
      }
    >
      {isLoading || !prefs ? (
        <p className="text-sm text-muted-foreground">Loading...</p>
      ) : (
        <Choices prefs={prefs} noDelivery={noDelivery} pending={setPrefs.isPending} save={save} />
      )}
    </SettingsCard>
  );
}

import { useState, useCallback, useMemo } from "react";
import { Send, Plus, AlertTriangle } from "lucide-react";
import {
  useNotificationChannels,
  useSetNotificationChannel,
  useDeleteNotificationChannel,
  useTestNotificationChannel,
  useNotificationChannelStatus,
  type NotificationChannel,
} from "@/api/admin/hooks";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { NotificationChannelEditor, type TestOutcome } from "./NotificationChannelEditor";
import {
  type ChannelFormState,
  blankChannelForm,
  channelFormFrom,
  channelInputFrom,
  kindLabel,
} from "./notificationChannelForm";
import { SettingsCard } from "./panels";
import { SettingsWait } from "./settingsChrome";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { useFormInView } from "@/lib/useFormInView";

// The notification-channels section (#1720).
//
// A channel is a destination a report or an alert is sent to: a Mattermost
// channel, an incoming webhook, or a named list of addresses. It holds no
// credential of its own — the two HTTP kinds name an api connection, and the
// bot token lives there, encrypted, with every other upstream credential —
// which is why the editor asks for a connection rather than for a token.

export function NotificationChannelsCard({ isReadOnly }: { isReadOnly: boolean }) {
  const { data, isLoading, error: loadError, refetch } = useNotificationChannels();
  const save = useSetNotificationChannel();
  const remove = useDeleteNotificationChannel();
  const test = useTestNotificationChannel();

  // editing is the channel name open in the editor, "" for a new one, and
  // null for none. A new channel is distinguishable from an edit so its name
  // field stays writable and no test is offered for it.
  const [editing, setEditing] = useState<string | null>(null);
  const [form, setForm] = useState<ChannelFormState>(blankChannelForm);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [testResult, setTestResult] = useState<TestOutcome | null>(null);
  // changed is whether the open editor holds an edit not yet saved.
  const [changed, setChanged] = useState(false);
  useUnsavedChangesGuard(editing !== null && changed);
  const editorRef = useFormInView(editing !== null);

  const channels = data?.channels ?? [];
  const kinds = useMemo(() => data?.kinds ?? Object.keys(kindLabel), [data]);

  const openNew = useCallback(() => {
    setEditing("");
    setChanged(false);
    setForm(blankChannelForm);
    setSaveError(null);
    setTestResult(null);
  }, []);

  const openExisting = useCallback((ch: NotificationChannel) => {
    setEditing(ch.name);
    setChanged(false);
    setForm(channelFormFrom(ch));
    setSaveError(null);
    setTestResult(null);
  }, []);

  const close = useCallback(() => {
    setEditing(null);
    setChanged(false);
    setTestResult(null);
  }, []);

  const change = useCallback((patch: Partial<ChannelFormState>) => {
    setForm((prev) => ({ ...prev, ...patch }));
    setChanged(true);
    setSaveError(null);
    setTestResult(null);
  }, []);

  const handleSave = useCallback(() => {
    setSaveError(null);
    save.mutate(
      { name: form.name, input: channelInputFrom(form) },
      {
        onSuccess: () => close(),
        onError: (err: Error) => setSaveError(err.message),
      },
    );
  }, [form, save, close]);

  const handleTest = useCallback(() => {
    setTestResult(null);
    test.mutate(form.name, {
      onSuccess: (res) => setTestResult({ ok: res.delivered, detail: res.detail }),
      // The transport's own words: "not_in_channel" is the only thing that
      // tells the administrator what to fix.
      onError: (err: Error) => setTestResult({ ok: false, detail: err.message }),
    });
  }, [form.name, test]);

  const handleDelete = useCallback(() => {
    if (editing) {
      remove.mutate(editing, { onSuccess: () => close() });
    }
  }, [editing, remove, close]);

  return (
    <SettingsCard
      icon={Send}
      title="Notification Channels"
      description="Where reports and alerts are sent: a Slack channel, a Mattermost channel, an incoming webhook, or a list of email addresses. A channel holds no credential — the chat and webhook kinds name an api connection, and the token lives there. A channel is for people who use this platform or run what is built on it. An application or a site emails its own customers through a connection to its own email service."
      action={
        !isReadOnly && (
          <Button size="sm" variant="outline" onClick={openNew} data-testid="channel-new">
            <Plus className="mr-1 h-4 w-4" />
            Add channel
          </Button>
        )
      }
    >
      <ChannelList
        channels={channels}
        isLoading={isLoading}
        loadFailed={Boolean(loadError) && !data}
        onRetry={() => void refetch()}
        editorOpen={editing !== null}
        onOpen={openExisting}
      />

      {editing !== null && (
        <div ref={editorRef} className="scroll-mt-4">
          <NotificationChannelEditor
            form={form}
            kinds={kinds}
            isNew={editing === ""}
            isReadOnly={isReadOnly}
            saving={save.isPending}
            testing={test.isPending}
            deleting={remove.isPending}
            saveError={saveError}
            testResult={testResult}
            onChange={change}
            onSave={handleSave}
            onTest={handleTest}
            onDelete={handleDelete}
            onCancel={close}
          />
        </div>
      )}
    </SettingsCard>
  );
}

// ChannelList is the card's list: what is configured, or the reason nothing
// is shown.
function ChannelList({
  channels,
  isLoading,
  loadFailed,
  onRetry,
  editorOpen,
  onOpen,
}: {
  channels: NotificationChannel[];
  isLoading: boolean;
  loadFailed: boolean;
  onRetry: () => void;
  // editorOpen suppresses the empty-state line while a first channel is being
  // created: "no channels are configured" under the form creating one reads
  // as a refusal.
  editorOpen: boolean;
  onOpen: (ch: NotificationChannel) => void;
}) {
  if (isLoading) {
    return <p className="text-sm text-muted-foreground">Loading channels…</p>;
  }
  if (loadFailed) {
    return <SettingsWait what="The channels" failed onRetry={onRetry} />;
  }
  if (channels.length === 0) {
    if (editorOpen) return null;
    return (
      <p className="text-sm text-muted-foreground">
        No channels are configured. Until one is, nothing can be posted to a chat channel or a
        mailing list from a script, a session or an asset page.
      </p>
    );
  }
  return (
    <ul className="divide-y rounded-md border" data-testid="channel-list">
      {channels.map((ch) => (
        <ChannelRow key={ch.name} channel={ch} onOpen={onOpen} />
      ))}
    </ul>
  );
}

// ChannelRow is one channel in the list. Row click opens the editor, as every
// portal list does.
function ChannelRow({
  channel: ch,
  onOpen,
}: {
  channel: NotificationChannel;
  onOpen: (ch: NotificationChannel) => void;
}) {
  return (
    <li className="flex flex-col items-stretch hover:bg-muted/50 sm:flex-row sm:items-start">
      <button
        type="button"
        onClick={() => onOpen(ch)}
        className="flex min-w-0 flex-1 flex-col items-stretch gap-x-3 px-3 py-2 text-left sm:flex-row sm:items-start sm:justify-between"
        data-testid={`channel-row-${ch.name}`}
      >
        <span className="min-w-0">
          <span className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
            <span className="truncate font-medium">{ch.name}</span>
            <ChannelBadges channel={ch} />
          </span>
          {ch.description && (
            <span className="mt-0.5 block truncate text-sm text-muted-foreground">
              {ch.description}
            </span>
          )}
          <ChannelStatusLine name={ch.name} />
          <OptedOutLine addresses={ch.opted_out ?? []} name={ch.name} />
          {ch.warnings?.map((w) => (
            <span
              key={w}
              className="mt-1 flex items-start gap-1 text-sm text-amber-600 dark:text-amber-500"
            >
              <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
              {w}
            </span>
          ))}
        </span>
        <span className="shrink-0 text-sm text-muted-foreground">
          {ch.connection || recipientCount(ch.recipients?.length ?? 0)}
        </span>
      </button>
      {/* What this channel delivered and what failed, on the Dashboard (#2906). */}
      <a
        href={deliveryHistoryHref(ch.name)}
        className="shrink-0 px-3 pb-2 text-sm font-medium text-primary hover:underline sm:pt-2"
        data-testid={`channel-history-${ch.name}`}
      >
        Delivery history
      </a>
    </li>
  );
}

/** deliveryHistoryHref is the Dashboard's Delivery history filtered to one channel. */
export function deliveryHistoryHref(channel: string): string {
  const base = (import.meta.env.BASE_URL || "/").replace(/\/$/, "");
  return `${base}/admin/audit?channel=${encodeURIComponent(channel)}#delivery`;
}

// ChannelStatusLine is what the channel has done recently: when it last
// delivered, how close it is to its hourly cap, what is waiting, what its keys
// are holding back, and the last failure still recorded against it.
function ChannelStatusLine({ name }: { name: string }) {
  const { data } = useNotificationChannelStatus(name);
  if (!data) return null;
  const parts = [
    `Last delivered ${data.last_delivered_at ? new Date(data.last_delivered_at).toLocaleString() : "never"}`,
    `Sent this hour ${data.sent_last_hour} of ${data.max_per_hour}`,
  ];
  if (data.pending > 0) parts.push(`Waiting ${data.pending}`);
  if (data.suppressed > 0) parts.push(`Suppressed repeats ${data.suppressed}`);
  return (
    <span className="mt-0.5 block text-xs text-muted-foreground" data-testid={`channel-status-${name}`}>
      {parts.join(" · ")}
      {data.last_error && (
        <span className="mt-0.5 block truncate text-destructive" title={data.last_error}>
          Last error: {data.last_error}
        </span>
      )}
    </span>
  );
}

// ChannelBadges marks a channel's kind and what sets it apart: disabled, a
// daily digest, a delivery list (#2743).
function ChannelBadges({ channel: ch }: { channel: NotificationChannel }) {
  return (
    <>
      <Badge variant="outline">{kindLabel[ch.kind] ?? ch.kind}</Badge>
      {!ch.enabled && <Badge variant="secondary">disabled</Badge>}
      {ch.mode === "daily" && <Badge variant="secondary">daily digest</Badge>}
      {ch.delivery_list && <Badge variant="secondary">Delivery list</Badge>}
    </>
  );
}

// OptedOutLine names an email channel's recipients who turned email
// notifications off (#2743): the channel sends them nothing, and without this
// a feed that stopped reaching someone went unnoticed.
function OptedOutLine({ addresses, name }: { addresses: string[]; name: string }) {
  if (addresses.length === 0) return null;
  return (
    <span className="mt-0.5 block text-xs text-amber-700 dark:text-amber-400" data-testid={`channel-opted-out-${name}`}>
      {addresses.length} opted out of email: {addresses.join(", ")}
    </span>
  );
}

// recipientCount names how many addresses an email channel delivers to.
function recipientCount(n: number): string {
  return `${n} recipient${n === 1 ? "" : "s"}`;
}

import { useId, useState } from "react";
import { X } from "lucide-react";
import {
  MAX_ALERT_CHANNELS,
  MAX_ALERT_PEOPLE,
  MAX_ALERT_PERSONAS,
  useAlertRecipients,
  useNotificationChannels,
  type AlertRecipients,
  type NotificationChannel,
  type PersonaOption,
  type RecipientsView,
} from "@/api/admin/hooks";
import { Button } from "@/components/ui/button";
import { byName, sortNames } from "@/lib/sortByName";
import { cn } from "@/lib/utils";
import { kindLabel } from "./notificationChannelForm";

// WhoIsTold is the one control every alert's recipients are chosen with
// (#2909): personas (each member when the alert is sent), people and
// notification channels, and who that tells today, read from the server's
// own resolution so the count is the one the alert would use. A recipient
// that cannot be told says why beside it.

/** SHOWN is how many of the people told the expanded list names before "and N more". */
const SHOWN = 7;

const ADDRESS = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

/** peopleText is "1 person" or "N people". */
export function peopleText(n: number): string {
  return n === 1 ? "1 person" : `${n} people`;
}

/** channelText is "1 channel" or "N channels". */
export function channelText(n: number): string {
  return n === 1 ? "1 channel" : `${n} channels`;
}

/** channelDetail is a channel's kind as the list reads it: "Slack", "Email, daily digest". */
export function channelDetail(ch: NotificationChannel): string {
  const kind = kindLabel[ch.kind] ?? ch.kind;
  if (!ch.enabled) return `${kind}, disabled in Channels`;
  return ch.mode === "daily" ? `${kind}, daily digest` : kind;
}

/** EMPTY_VIEW is what the control shows before the server's resolution arrives. */
const EMPTY_VIEW: RecipientsView = {
  people: [],
  channels: 0,
  persona_options: [],
  unknown_personas: [],
  empty_personas: [],
  unknown_channels: [],
  disabled_channels: [],
  no_account: [],
};

/** resolved is the server's resolution, or nothing yet, with every list present. */
function resolved(view: RecipientsView | undefined): RecipientsView {
  return { ...EMPTY_VIEW, ...view };
}

export function WhoIsTold({
  value,
  onChange,
  ownerNote,
  channelsHelp,
  kind = "Alerts",
  disabled = false,
}: {
  value: AlertRecipients;
  onChange: (next: AlertRecipients) => void;
  /** The kind in a person's email settings this alert is filed under. */
  kind?: string;
  /** Who is told whatever is chosen here, such as an automation's owner. */
  ownerNote?: string;
  /** How this alert posts to a channel: its repeat window, its clearing. */
  channelsHelp?: string;
  disabled?: boolean;
}) {
  const view = resolved(useAlertRecipients(value).data);
  const legendId = useId();
  return (
    <fieldset className="space-y-4 rounded-lg border p-4" aria-labelledby={legendId} data-testid="who-is-told">
      <legend id={legendId} className="px-1 text-sm font-medium">
        Who is told
      </legend>
      {ownerNote && <p className="text-xs text-muted-foreground">{ownerNote}</p>}
      <Personas
        chosen={value.personas}
        options={view.persona_options}
        empty={view.empty_personas}
        unknown={view.unknown_personas}
        disabled={disabled}
        onChange={(personas) => onChange({ ...value, personas })}
      />
      <People
        chosen={value.people}
        kind={kind}
        noAccount={view.no_account}
        disabled={disabled}
        onChange={(people) => onChange({ ...value, people })}
      />
      <Channels
        chosen={value.channels}
        help={channelsHelp}
        disabled={disabled}
        onChange={(channels) => onChange({ ...value, channels })}
      />
      <Told value={value} people={view.people} channels={view.channels} ownerNote={!!ownerNote} />
    </fieldset>
  );
}

function Chip({
  label,
  detail,
  tone,
  onRemove,
  disabled,
}: {
  label: string;
  detail?: string;
  tone?: "warn" | "bad";
  onRemove: () => void;
  disabled: boolean;
}) {
  return (
    <span
      className={cn(
        "inline-flex h-7 items-center gap-1.5 rounded-full border pr-0.5 pl-2.5 text-sm",
        tone === "bad" ? "border-destructive/40 text-destructive" : tone === "warn" ? "border-warning/50" : "bg-muted/40",
      )}
    >
      {label}
      {detail && <span className={cn("text-xs", tone ? "" : "text-muted-foreground")}>{detail}</span>}
      <Button
        type="button"
        variant="ghost"
        size="icon-xs"
        className="size-5 rounded-full"
        aria-label={`Remove ${label}`}
        disabled={disabled}
        onClick={onRemove}
      >
        <X />
      </Button>
    </span>
  );
}

function Personas({
  chosen,
  options,
  empty,
  unknown,
  disabled,
  onChange,
}: {
  chosen: string[];
  options: PersonaOption[];
  empty: string[];
  unknown: string[];
  disabled: boolean;
  onChange: (next: string[]) => void;
}) {
  const [q, setQ] = useState("");
  const [open, setOpen] = useState(false);
  const labelId = useId();
  const byNameOf = new Map(options.map((o) => [o.name, o]));
  const full = chosen.length >= MAX_ALERT_PERSONAS;
  const needle = q.trim().toLowerCase();
  const matches = options
    .filter((o) => !chosen.includes(o.name))
    .filter((o) => !needle || o.name.toLowerCase().includes(needle) || o.display_name.toLowerCase().includes(needle))
    .slice(0, 8);
  const add = (name: string) => {
    onChange([...chosen, name]);
    setQ("");
  };
  return (
    <div className="space-y-1.5">
      <p id={labelId} className="text-xs font-medium">
        Personas
      </p>
      <div className="relative">
        <div role="group" aria-labelledby={labelId} className="flex min-h-10 flex-wrap items-center gap-1.5 rounded-md border bg-background p-1.5">
          {chosen.map((name) => {
            const o = byNameOf.get(name);
            const gone = unknown.includes(name);
            const none = empty.includes(name);
            return (
              <Chip
                key={name}
                label={name}
                detail={gone ? undefined : none ? "no members yet" : o ? peopleText(o.people) : undefined}
                tone={gone ? "bad" : none ? "warn" : undefined}
                disabled={disabled}
                onRemove={() => onChange(chosen.filter((n) => n !== name))}
              />
            );
          })}
          <input
            aria-label="Add a persona"
            placeholder={full ? `${MAX_ALERT_PERSONAS} personas at most` : "Add a persona"}
            className="h-7 min-w-32 flex-1 bg-transparent px-1 text-sm outline-none"
            value={q}
            disabled={disabled || full}
            role="combobox"
            aria-expanded={open && matches.length > 0}
            onFocus={() => setOpen(true)}
            onBlur={() => setTimeout(() => setOpen(false), 150)}
            onChange={(e) => {
              setQ(e.target.value);
              setOpen(true);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && matches[0]) {
                e.preventDefault();
                add(matches[0].name);
              }
            }}
          />
        </div>
        {open && matches.length > 0 && (
          <div role="listbox" aria-label="Personas" className="absolute z-10 mt-1 w-full rounded-md border bg-popover p-1 shadow-md">
            {matches.map((o, i) => (
              <div
                key={o.name}
                role="option"
                aria-selected={i === 0}
                className="flex cursor-pointer items-center justify-between rounded px-2 py-1.5 text-sm hover:bg-accent"
                onMouseDown={(e) => {
                  e.preventDefault();
                  add(o.name);
                }}
              >
                <span>{o.display_name && o.display_name !== o.name ? `${o.display_name} (${o.name})` : o.name}</span>
                <span className="text-xs text-muted-foreground">{peopleText(o.people)}</span>
              </div>
            ))}
          </div>
        )}
      </div>
      {chosen.filter((n) => unknown.includes(n)).map((n) => (
        <p key={n} className="text-xs text-destructive">
          {n}: this persona was deleted. Remove it; nothing is sent to it.
        </p>
      ))}
      {chosen.filter((n) => empty.includes(n)).map((n) => (
        <p key={n} className="text-xs text-muted-foreground">
          {n}: nobody in it is told until someone holds it.
        </p>
      ))}
      <p className="text-xs text-muted-foreground">
        Each member is told when the alert is sent, so someone who joins a persona later is told too.
      </p>
    </div>
  );
}

function People({
  chosen,
  kind,
  noAccount,
  disabled,
  onChange,
}: {
  chosen: string[];
  kind: string;
  noAccount: string[];
  disabled: boolean;
  onChange: (next: string[]) => void;
}) {
  const [draft, setDraft] = useState("");
  const [invalid, setInvalid] = useState(false);
  const labelId = useId();
  const full = chosen.length >= MAX_ALERT_PEOPLE;
  const add = () => {
    const v = draft.trim().toLowerCase();
    if (!v) return;
    if (!ADDRESS.test(v)) {
      setInvalid(true);
      return;
    }
    if (!chosen.includes(v)) onChange([...chosen, v]);
    setDraft("");
    setInvalid(false);
  };
  return (
    <div className="space-y-1.5">
      <p id={labelId} className="text-xs font-medium">
        People
      </p>
      <div role="group" aria-labelledby={labelId} className="flex min-h-10 flex-wrap items-center gap-1.5 rounded-md border bg-background p-1.5">
        {chosen.map((addr) => (
          <Chip key={addr} label={addr} disabled={disabled} onRemove={() => onChange(chosen.filter((a) => a !== addr))} />
        ))}
        <input
          type="email"
          aria-label="Add a person"
          aria-invalid={invalid}
          placeholder={full ? `${MAX_ALERT_PEOPLE} people at most` : "Address"}
          className="h-7 min-w-40 flex-1 bg-transparent px-1 font-mono text-sm outline-none"
          value={draft}
          disabled={disabled || full}
          onChange={(e) => {
            setDraft(e.target.value);
            setInvalid(false);
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter" || e.key === ",") {
              e.preventDefault();
              add();
            }
          }}
          // An address typed but not added is kept rather than lost to the Save reached for next.
          onBlur={add}
        />
      </div>
      {invalid && <p className="text-xs text-destructive">Enter an address, such as ops@example.com.</p>}
      {chosen.filter((a) => noAccount.includes(a)).map((a) => (
        <p key={a} className="text-xs text-muted-foreground">
          {a}: no account here, so this address gets email only.
        </p>
      ))}
      <p className="text-xs text-muted-foreground">Each person gets an Inbox row, and email by their own settings for {kind}.</p>
    </div>
  );
}

function Channels({
  chosen,
  help,
  disabled,
  onChange,
}: {
  chosen: string[];
  help?: string;
  disabled: boolean;
  onChange: (next: string[]) => void;
}) {
  const { data, isLoading } = useNotificationChannels();
  const labelId = useId();
  const configured = [...(data?.channels ?? [])].sort(byName((c) => c.name));
  const known = new Set(configured.map((c) => c.name));
  // A chosen channel no longer configured is kept after the others, so the list shows everything the alert names.
  const missing = sortNames(chosen.filter((n) => !known.has(n)));
  const full = chosen.length >= MAX_ALERT_CHANNELS;
  const toggle = (name: string) => onChange(chosen.includes(name) ? chosen.filter((n) => n !== name) : [...chosen, name]);
  return (
    <div className="space-y-1.5">
      <p id={labelId} className="text-xs font-medium">
        Channels
      </p>
      {isLoading ? (
        <p className="text-sm text-muted-foreground">Loading channels…</p>
      ) : configured.length === 0 && missing.length === 0 ? (
        <p className="text-sm text-muted-foreground">No channels yet. Add one in Notification Channels to post this alert to it.</p>
      ) : (
        <div role="group" aria-labelledby={labelId} className="flex flex-col gap-1.5">
          {configured.map((ch) => {
            const on = chosen.includes(ch.name);
            return (
              <label key={ch.name} className={cn("flex items-center gap-2 text-sm", !ch.enabled && !on && "text-muted-foreground")}>
                <input
                  type="checkbox"
                  aria-label={`Post to ${ch.name}`}
                  checked={on}
                  // A turned-off channel is not offered, and one already chosen can still be removed.
                  disabled={disabled || (!on && (!ch.enabled || full))}
                  onChange={() => toggle(ch.name)}
                />
                {ch.name}
                <span className="text-xs text-muted-foreground">{channelDetail(ch)}</span>
              </label>
            );
          })}
          {missing.map((name) => (
            <label key={name} className="flex items-center gap-2 text-sm text-destructive">
              <input type="checkbox" aria-label={`Post to ${name}`} checked disabled={disabled} onChange={() => toggle(name)} />
              {name}
              <span className="text-xs">This channel was deleted. Remove it; nothing is sent to it.</span>
            </label>
          ))}
        </div>
      )}
      {help && <p className="text-xs text-muted-foreground">{help}</p>}
    </div>
  );
}

function Told({
  value,
  people,
  channels,
  ownerNote,
}: {
  value: AlertRecipients;
  people: string[];
  channels: number;
  ownerNote: boolean;
}) {
  const [shown, setShown] = useState(false);
  const none = value.people.length + value.personas.length + value.channels.length === 0;
  if (none) {
    return ownerNote ? null : (
      <p className="text-sm" data-testid="told-summary">
        Nobody is told. Add a persona, a person or a channel.
      </p>
    );
  }
  const rest = people.length - SHOWN;
  return (
    <div className="space-y-1" data-testid="told-summary">
      <p className="text-sm">
        <strong>{peopleText(people.length)}</strong> and <strong>{channelText(channels)}</strong> are told today.
        {people.length > 0 && (
          <Button type="button" variant="link" size="xs" className="ml-1 h-auto px-0" onClick={() => setShown(!shown)}>
            {shown ? "Hide who" : "Show who"}
          </Button>
        )}
      </p>
      {shown && (
        <ul className="text-sm text-muted-foreground">
          {people.slice(0, SHOWN).map((p) => (
            <li key={p}>{p}</li>
          ))}
          {rest > 0 && <li>and {rest} more</li>}
        </ul>
      )}
    </div>
  );
}

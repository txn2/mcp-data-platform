import { useState } from "react";
import { ArrowUpRight, Hash, Lock } from "lucide-react";

import { useChats, useSaveChannel, type Channel, type ChannelKind } from "@/api/admin/hooks/channels";
import { useNames } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { DurationField, NumberField } from "@/components/ui/quantity-field";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { sameValue } from "@/lib/detail";
import { inBase } from "@/lib/inApp";
import { addressItem, usePeopleSource } from "@/lib/pickerPeople";
import { toast } from "@/lib/toast";
import { connectionsOf, knownConnection } from "../section/connections";
import { CHANNEL_KINDS } from "../section/recipients";
import { MINUTE } from "../section/say";
import { useEntrySave } from "../section/useEntrySave";
import { formOf, inputOf, isChat, MOST_HELD, nameProblem, NEW_CHANNEL, tidyName, type ChannelForm } from "./channel";

interface Props {
  /** The one that is edited. Left out for a new one. */
  channel?: Channel;
  version?: string;
  /** Names that are in use. */
  taken: string[];
  kinds: ChannelKind[];
  onClose: () => void;
  onSaved: (name: string) => void;
}

const HOW: Record<ChannelKind, string> = {
  slack: "Requires an API connection to https://slack.com/api with a bot token that has the scopes chat:write and files:write. Invite the bot to the channel.",
  mattermost: "Requires an API connection to your Mattermost server with a bot token. Invite the bot to the channel.",
  webhook: "Sends messages to the URL of another program. Requires an API connection to that URL.",
  email: "Up to 20 addresses. Uses the mail server from the Email settings.",
};

const EXAMPLES = {
  text: '{"text": "Daily stock check failed\\nStore 44 did not respond."}',
  json: '{\n  "id": "evt_5f21",\n  "type": "platform.alert",\n  "title": "Daily stock check failed",\n  "body": "Store 44 did not respond.",\n  "data": {"store": 44}\n}',
};

const MOST_ADDRESSES = 20;
const CONNECTIONS = connectionsOf("api", "API");
const outside = (text: string) => addressItem(text, "Outside this portal");

interface FieldsProps {
  f: ChannelForm;
  set: (part: Partial<ChannelForm>) => void;
}

/** A new channel, or one that is edited beside the list, so that the place in the list is kept. */
export function ChannelSheet({ channel, version, taken, kinds, onClose, onSaved }: Props) {
  const [start] = useState(() => (channel ? formOf(channel) : NEW_CHANNEL));
  const [f, setForm] = useState(start);
  const put = useSaveChannel();
  const { save, busy, failure } = useEntrySave();
  const set = (part: Partial<ChannelForm>) => setForm({ ...f, ...part });
  const name = channel?.name ?? tidyName(f.name);
  const submit = async () => {
    const saved = await save({ section: "channels", entry: name, version: channel && version, taken: `A channel named ${name} already exists. Choose another name.` }, (v) => put.mutateAsync({ name, input: inputOf(f, channel?.enabled ?? true), version: v }));
    if (!saved) return;
    toast({ text: channel ? `${name} was saved` : `${name} was added. Send a test to check it.` });
    onSaved(name);
  };
  const act = channel ? "Save" : "Add";
  return (
    <Sheet
      open
      kind="side"
      onClose={onClose}
      title={channel ? "Edit channel" : "Add channel"}
      about={channel?.name}
      dirty={!sameValue(f, start)}
      busy={busy}
      failure={failure}
      onSubmit={() => void submit()}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && (channel ? "Saving…" : "Adding…")}>{act}</Button></>}
    >
      <div className="grid gap-5">
        {channel ? (
          <div className="grid gap-0.5"><span className="font-semibold">Name</span><span className="wrap-anywhere">{channel.name}</span><span className="text-xs text-muted-foreground">The name cannot be changed, because automations refer to it.</span></div>
        ) : (
          <TextField label="Name" required missing="Enter a name." max={63} example="store-ops" check={(v) => nameProblem(v, taken)} help="Lowercase letters, numbers and hyphens. Automations use this name, so it cannot be changed later." value={f.name} onChange={(v) => set({ name: v })} />
        )}
        <TextAreaField label="Description" rows={2} max={300} example="Alerts for the store operations team" value={f.description} onChange={(description) => set({ description })} />
        <RadioField label="Type" required value={f.kind} onChange={(kind) => set({ kind })} options={kinds.map((k) => ({ value: k, label: CHANNEL_KINDS[k].name, help: HOW[k] }))} />
        {f.kind === "email" ? <MailList f={f} set={set} /> : <Through f={f} set={set} />}
        <Pace f={f} set={set} />
      </div>
    </Sheet>
  );
}

/** Another service, reached through a connection that keeps the token. */
function Through({ f, set }: FieldsProps) {
  return (
    <>
      <div className="grid gap-1">
        <PickOneField
          label="API connection"
          required
          missing="Choose a connection."
          source={CONNECTIONS}
          known={knownConnection(f.connection)}
          value={f.connection}
          onChange={(connection) => set({ connection, target: "" })}
          help="The connection holds the token. Everyone who can use the connection can post to this channel."
        />
        <div className="flex flex-wrap items-center gap-x-1 text-xs text-muted-foreground">
          No suitable connection?
          <Button asChild variant="link" className="px-1"><a href={inBase("/admin/connections/new")} target="_blank" rel="noopener">Add a connection in a new tab<ArrowUpRight aria-hidden /></a></Button>
        </div>
      </div>
      {isChat(f.kind) && f.connection && <ChatField f={f} set={set} />}
      {f.kind === "webhook" && (
        <div className="grid gap-2">
          <RadioField
            label="Message format"
            value={f.format}
            onChange={(format) => set({ format })}
            options={[{ value: "text", label: "Text", help: "For services that accept messages in the Slack or Mattermost format." }, { value: "json", label: "JSON with all details", help: "For programs that handle each message by its type." }]}
          />
          <div className="grid gap-1"><span className="font-semibold">Example</span><pre tabIndex={0} aria-label="Example" className="overflow-x-auto rounded-md bg-muted p-2.5 font-mono text-code whitespace-pre-wrap">{EXAMPLES[f.format]}</pre></div>
        </div>
      )}
    </>
  );
}

const ROOM_HELP = "Leave empty to let people choose the channel when they share something. A channel is required for alerts and for “Once a day”.";
const NEEDS_ROOM = "Choose a channel. It is required for “Once a day”.";

/** The channels that the bot is in, by name. Where the service does not list them, its identifier is typed. */
function ChatField({ f, set }: FieldsProps) {
  const chats = useChats(f.kind, f.connection ?? undefined);
  if (chats.isError) {
    return <TextField label="Channel ID" required={f.daily} missing={NEEDS_ROOM} max={200} code value={f.target} onChange={(target) => set({ target })} help={`The list of channels could not be loaded from the service. Enter the channel ID, which is shown in the channel’s details. ${ROOM_HELP}`} />;
  }
  const items = chats.data?.chats.map((c) => ({ id: c.id, name: c.name, icon: c.private ? Lock : Hash, detail: c.private ? "Private" : undefined }));
  return (
    <PickOneField
      label="Channel ID"
      required={f.daily}
      missing={NEEDS_ROOM}
      source={{ word: ["channel", "channels"], placeholder: "Search channels", items, loading: chats.isPending, hint: "Only channels that the bot was invited to are listed.", whenEmpty: "Invite the bot to a channel first." }}
      known={f.target ? [{ id: f.target, name: f.target, icon: Hash }] : []}
      value={f.target || null}
      onChange={(target) => set({ target: target ?? "" })}
      help={ROOM_HELP}
    />
  );
}

function MailList({ f, set }: FieldsProps) {
  const people = usePeopleSource({ accept: outside, placeholder: "Search people or enter an address", hint: "For someone without an account, enter the full address. You can paste a list." });
  const reply = usePeopleSource({ accept: outside, placeholder: "Search people or enter an address" });
  const names = useNames([...f.recipients, ...(f.reply_to ? [f.reply_to] : [])]);
  const known = (all: string[]) => all.map((email) => (names[email] ? { id: email, name: names[email], email, detail: email } : (outside(email) ?? { id: email, name: email })));
  return (
    <>
      <PickManyField label="Addresses" required missing="Add at least one address." max={MOST_ADDRESSES} help={`Up to ${MOST_ADDRESSES}.`} source={people} known={known(f.recipients)} value={f.recipients} onChange={(recipients) => set({ recipients })} />
      <RadioField
        label="Email preferences"
        value={f.always ? "all" : "own"}
        onChange={(v) => set({ always: v === "all" })}
        options={[
          { value: "own", label: "Follow each person’s preferences", help: "People can turn these emails off or get them once a day." },
          { value: "all", label: "Always send to every address", help: "For shared mailboxes. The emails have no unsubscribe link. To stop them, remove the address here." },
        ]}
      />
      <PickOneField label="Reply-to address" source={reply} known={known(f.reply_to ? [f.reply_to] : [])} value={f.reply_to} onChange={(reply_to) => set({ reply_to })} help="Leave empty to use the reply address of the portal, or the sender address if there is none. An automation can set a different one." />
    </>
  );
}

/** How often it is posted to. */
function Pace({ f, set }: FieldsProps) {
  return (
    <>
      <RadioField
        label="Send"
        value={f.daily ? "day" : "now"}
        onChange={(v) => set({ daily: v === "day" })}
        options={[{ value: "now", label: "Immediately" }, { value: "day", label: "Send once a day", help: "All messages of a day in one message, sent with the portal’s daily emails." }]}
      />
      {!f.daily && <DurationField label="Suppress repeated alerts for" min={MINUTE} max={Math.max(MOST_HELD, f.repeat_after ?? 0)} units={["m", "h", "d"]} empty="Default" example="1 hour" help="The same alert is not sent again within this time. The next message says how many were suppressed." value={f.repeat_after} onChange={(repeat_after) => set({ repeat_after })} />}
      <NumberField label="Rate limit, messages per hour" required min={1} max={10_000} example="60" help="Messages over the limit are rejected, and the sender receives an error." value={f.max_per_hour} onChange={(max_per_hour) => set({ max_per_hour })} />
    </>
  );
}

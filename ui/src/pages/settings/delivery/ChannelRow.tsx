import type { ReactNode } from "react";
import { History, Pause, Play, Send, Trash2 } from "lucide-react";

import type { Channel, ChannelTest } from "@/api/admin/hooks/channels";
import { useNames } from "@/api/portal/hooks/names";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import type { Tone } from "@/lib/status";
import { sayCount } from "@/lib/values";
import { CHANNEL_KINDS } from "../section/recipients";
import { Said } from "../section/Said";
import { lostConnection, sayGoesTo, sayNotDelivered, standingOf, type ChannelState, type Standing } from "./channel";

export interface ChannelActs {
  edit: () => void;
  test: () => void;
  turn: (on: boolean) => void;
  remove: () => void;
  history: () => void;
}

export interface Tried {
  running: boolean;
  result?: ChannelTest;
  failed?: string;
}

const WORDS: Record<Standing, { word: string; tone: Tone }> = {
  works: { word: "Working", tone: "ok" },
  failed: { word: "Not delivered", tone: "bad" },
  new: { word: "Nothing sent yet", tone: "wait" },
  off: { word: "Turned off", tone: "off" },
};

/** One channel: where it posts, whether that works, and what to do when it does not. */
export function ChannelRow({ channel, state, off, tried, still, acts }: { channel: Channel; state?: ChannelState; /** People of it who turned these emails off. */ off: string[]; tried?: Tried; still: boolean; acts: ChannelActs }) {
  const { name, description, kind } = channel;
  const { icon: Icon, name: service } = CHANNEL_KINDS[kind];
  const change = still ? [] : [
    { id: "test", label: "Send a test", icon: Send, onSelect: acts.test },
    channel.enabled ? { id: "off", label: "Turn off…", icon: Pause, onSelect: () => acts.turn(false) } : { id: "on", label: "Turn on", icon: Play, onSelect: () => acts.turn(true) },
  ];
  return (
    <li aria-label={name} className="grid gap-x-4 gap-y-2 border-t py-3 last:pb-0 @2xl:grid-cols-[minmax(0,1fr)_16rem_auto]">
      <div className="grid min-w-0 content-start gap-0.5 wrap-anywhere">
        <div className="flex flex-wrap items-center gap-x-2.5"><b><Icon aria-hidden className="mr-1.5 inline size-3.5 align-[-2px]" />{name}</b><Status {...WORDS[standingOf(channel, state)]} /></div>
        {description && <p className="line-clamp-2 text-muted-foreground" title={description}>{description}</p>}
        <p className="text-xs text-muted-foreground">{service}. {sayGoesTo(channel)}{channel.mode === "daily" && ". Once a day"}</p>
        <Trouble channel={channel} state={state} />
        <EmailOff people={off} />
        <div role="status">{tried && <TestSaid tried={tried} />}</div>
      </div>
      <Numbers channel={channel} state={state} />
      <div className="flex items-start gap-1.5">
        {!still && <Button type="button" variant="outline" data-focus={`edit:${name}`} aria-label={`Edit ${name}`} onClick={acts.edit}>Edit</Button>}
        <ActionMenu
          label={`More actions for ${name}`}
          groups={[change, [{ id: "history", label: "Delivery history", icon: History, onSelect: acts.history }]]}
          destructive={still ? [] : [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: acts.remove }]}
        />
      </div>
    </li>
  );
}

function Trouble({ channel, state }: { channel: Channel; state?: ChannelState }) {
  if (lostConnection(channel)) return <p className="text-destructive">The connection of this channel was deleted. Edit the channel and choose another connection.</p>;
  if (!state?.not_delivered) return null;
  return <p className="text-destructive">{sayNotDelivered(state.not_delivered.reason)} <span className="text-xs text-muted-foreground">Last attempt: <When at={state.not_delivered.at} /></span></p>;
}

const FIRST = 3;

function EmailOff({ people }: { people: string[] }) {
  const names = useNames(people);
  if (people.length === 0) return null;
  const more = people.length - FIRST;
  return <p className="text-xs text-muted-foreground">{people.slice(0, FIRST).map((e) => names[e] ?? e).join(", ")}{more > 0 && ` and ${more} more`} turned off these emails.</p>;
}

function TestSaid({ tried: { running, result, failed } }: { tried: Tried }) {
  if (running) return <span className="text-muted-foreground">Sending a test…</span>;
  if (failed) return <Said>The test could not be sent. {failed}</Said>;
  if (result?.delivered) return <Said ok>The test was delivered.</Said>;
  return <Said>The test was not delivered. {sayNotDelivered(result?.detail ?? "no reason given")}</Said>;
}

function Numbers({ channel, state }: { channel: Channel; state?: ChannelState }) {
  const { last_delivered_at, sent_last_hour = 0, waiting = 0, held_back = 0 } = state ?? {};
  const lines: [string, ReactNode][] = [
    ["Last delivered", last_delivered_at ? <When key="at" at={last_delivered_at} /> : "Never"],
    ["Sent this hour", channel.max_per_hour ? `${sayCount(sent_last_hour)} of ${sayCount(channel.max_per_hour)}` : sayCount(sent_last_hour)],
    ...(waiting ? [[channel.mode === "daily" ? "Waiting for the next daily message" : "Waiting", sayCount(waiting)] as [string, ReactNode]] : []),
    ...(held_back ? [["Suppressed repeats", sayCount(held_back)] as [string, ReactNode]] : []),
  ];
  return (
    <dl className="max-w-100 grid content-start gap-0.5 text-xs">
      {lines.map(([label, value]) => <div key={label} className="flex flex-wrap items-center justify-between gap-x-3"><dt className="text-muted-foreground">{label}</dt><dd>{value}</dd></div>)}
    </dl>
  );
}

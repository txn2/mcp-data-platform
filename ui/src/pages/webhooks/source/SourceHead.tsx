import { Bell, Copy, Link, Pencil, Play, Power, RotateCcw, SearchCheck, Trash2 } from "lucide-react";

import type { SourcePage } from "@/api/admin/hooks/webhookList";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { copyLink, copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { sayWhen } from "@/lib/values";
import { addressOf, kindLabel, sourceAt, STATES, toneOf, whyOf } from "../words";

/** How it stands beside its name. One that was only just turned on is not silent. */
export function standing(source: SourcePage) {
  const never = source.enabled && !source.last_event_at && !source.problem;
  if (never) return { word: "Turned on, nothing has arrived yet", tone: "wait" as const };
  if (!source.enabled && source.waits_for) return { word: "Waits for its password", tone: "warn" as const };
  if (source.problem?.kind === "cannot_read" && source.kind === "postgres") return { word: "Not connected", tone: "bad" as const };
  return { word: STATES[source.state].word, tone: toneOf(source), why: whyOf(source) };
}

export const Line = ({ source: { kind, last_event_at: last } }: { source: SourcePage }) => (
  <span className="ml-2 text-muted-foreground">{kindLabel(kind)}. {last ? `Last event ${sayWhen(new Date(last))}` : "Never received an event"}</span>
);

/** Where the sender posts to: the first thing people come here for. */
export function Address({ name }: { name: string }) {
  const address = addressOf(name);
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border bg-card px-3.5 py-2.5">
      <span className="text-muted-foreground">Address</span>
      <code className="min-w-0 flex-1 basis-56 text-code wrap-anywhere">{address}</code>
      <Button type="button" variant="outline" onClick={() => copyText(address, "The address")}><Copy aria-hidden />Copy the address</Button>
    </div>
  );
}

export type Asked = "off" | "silence" | "again" | "missing" | "delete";

interface Props {
  source: SourcePage;
  turningOn: boolean;
  /** Why no folder can be read again now. */
  noAgain?: string;
  onTurnOn: () => void;
  onAsk: (what: Asked) => void;
  go: (path: string) => void;
}

export function SourceActions({ source, turningOn, noAgain, onTurnOn, onAsk, go }: Props) {
  const { name, kind, enabled } = source;
  const onOff = enabled
    ? { id: "off", label: "Turn off…", icon: Power, onSelect: () => onAsk("off") }
    : { id: "on", label: "Turn on", icon: Play, reason: turningOn ? "It is being turned on." : source.waits_for && "It waits for its password.", onSelect: onTurnOn };
  return (
    <>
      <Button type="button" variant="outline" onClick={() => go(sourceAt(name, "edit"))}><Pencil aria-hidden />Edit</Button>
      <ActionMenu
        label="More for this source"
        groups={[[
          onOff,
          { id: "silence", label: "When it is silent…", icon: Bell, onSelect: () => onAsk("silence") },
          ...(kind === "imap" ? [{ id: "again", label: "Read a folder again…", icon: RotateCcw, reason: noAgain, onSelect: () => onAsk("again") }] : []),
          { id: "missing", label: "Find missing events…", icon: SearchCheck, onSelect: () => onAsk("missing") },
          { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(sourceAt(name))) },
        ]]}
        destructive={[{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => onAsk("delete") }]}
      />
    </>
  );
}

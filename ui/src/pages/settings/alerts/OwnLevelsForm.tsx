import { useState } from "react";
import { Webhook } from "lucide-react";

import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { DurationField } from "@/components/ui/quantity-field";
import { Sheet } from "@/components/ui/sheet";
import { sameValue } from "@/lib/detail";
import type { PickSource } from "@/lib/picker";
import { LevelBoxes } from "../section/Levels";
import { sayLevel, type Level } from "../section/levelWords";
import { DAY, HOUR, MINUTE } from "../section/say";
import type { ThingForm } from "../section/Things";
import { SOURCE_LEVELS, type OwnLevels, type SourceLevel } from "./webhookLevels";

export interface SourceState {
  name: string;
  received: boolean;
  watched: boolean;
}

interface Props extends ThingForm<OwnLevels> {
  sources: SourceState[] | undefined;
  /** The levels of every other source. */
  all: Record<SourceLevel, Level>;
}

interface Typed {
  source: string | null;
  tells: boolean;
  quiet: number | null;
  own: OwnLevels["own"];
}

const NOTHING = "Nothing is different from the other sources. Change at least one thing.";
const EMPTY: Level = { warn: null, critical: null };

const startOf = (thing: OwnLevels | undefined): Typed => (thing ? { source: thing.source, tells: thing.quiet !== null, quiet: thing.quiet ?? HOUR, own: thing.own } : { source: null, tells: true, quiet: HOUR, own: {} });

const sourcesOf = (sources: SourceState[] | undefined, others: OwnLevels[]): PickSource => ({
  word: ["source", "sources"],
  placeholder: "Search the sources",
  loading: !sources,
  items: sources?.map((s) => ({ id: s.name, name: s.name, icon: Webhook, detail: s.received ? undefined : "Has not received anything yet", reason: others.some((o) => o.source === s.name) ? "Has its own levels already" : undefined })),
});

/** When people hear about one source, where that differs from all the others. */
export function OwnLevelsForm({ thing, others, sources, all, onClose, onDone }: Props) {
  const [start] = useState(() => startOf(thing));
  const [typed, setTyped] = useState(start);
  const [failure, setFailure] = useState("");
  const set = (part: Partial<Typed>) => {
    setTyped({ ...typed, ...part });
    setFailure("");
  };
  const { source, tells, quiet, own } = typed;
  const done = () => {
    if (!tells && Object.keys(own).length === 0) setFailure(NOTHING);
    else onDone({ ...thing, source: source!, quiet: tells ? quiet : null, own });
  };
  return (
    <Sheet
      open
      onClose={onClose}
      title={thing ? "Change the levels of a source" : "Own levels for one source"}
      about="It works once you save the section."
      dirty={!sameValue(typed, start)}
      failure={failure}
      onSubmit={done}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">{thing ? "Change" : "Add"}</Button></>}
    >
      <div className="@container grid gap-5">
        {thing ? <Fixed name={thing.source} /> : <PickOneField label="Source" required missing="Choose the source." source={sourcesOf(sources, others)} value={source} onChange={(next) => set({ source: next })} />}
        {sources?.find((s) => s.name === source)?.received === false && <p className="text-xs text-muted-foreground">This source has not received anything yet. Nobody is told that it is quiet before its first event.</p>}
        <RadioField
          label="Tell people when no event arrives"
          value={tells ? "yes" : "no"}
          onChange={(v) => set({ tells: v === "yes" })}
          options={[{ value: "no", label: "No" }, { value: "yes", label: "Yes, after" }]}
          under={{ yes: <DurationField label="Without an event for" required min={MINUTE} max={90 * DAY} units={["m", "h", "d"]} example="1 hour" help="Choose longer than the longest normal pause, such as a night." value={quiet} onChange={(next) => set({ quiet: next })} /> }}
        />
        {SOURCE_LEVELS.map((l) => (
          <RadioField
            key={l.id}
            label={l.label}
            value={own[l.id] ? "own" : "same"}
            onChange={(v) => set({ own: v === "own" ? { ...own, [l.id]: EMPTY } : Object.fromEntries(Object.entries(own).filter(([id]) => id !== l.id)) })}
            options={[{ value: "same", label: "As for all sources", help: `Now: ${sayLevel(all[l.id], l.unit)}.` }, { value: "own", label: "Its own levels" }]}
            under={{ own: <LevelBoxes spec={l} value={own[l.id] ?? EMPTY} onChange={(level) => set({ own: { ...own, [l.id]: level } })} /> }}
          />
        ))}
      </div>
    </Sheet>
  );
}

const Fixed = ({ name }: { name: string }) => <div className="grid gap-0.5"><span className="font-semibold">Source</span><span className="wrap-anywhere">{name}</span></div>;

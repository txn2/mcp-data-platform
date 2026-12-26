import { useState } from "react";

import { usePromptHistory } from "@/api/prompts/prompts";
import type { PromptDetail, PromptVersion } from "@/api/prompts/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { IN_LINE } from "@/components/ui/in-text";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import type { Tone } from "@/lib/status";
import { Few, Loaded } from "@/pages/connections/parts";
import { PersonName } from "../parts/PersonName";
import { CompareSheet } from "./CompareSheet";

const STATES: Partial<Record<PromptVersion["state"], { word: string; tone: Tone }>> = {
  in_use: { word: "Current", tone: "ok" },
  waiting: { word: "Waiting for approval", tone: "wait" },
  refused: { word: "Declined", tone: "bad" },
  not_used: { word: "Not used", tone: "off" },
};

/** Every text the prompt had, newest first. */
export function VersionsCard({ prompt }: { prompt: PromptDetail }) {
  const read = usePromptHistory(prompt.id, true);
  const [compared, setCompared] = useState<PromptVersion | null>(null);
  return (
    <SectionCard title="Versions">
      <Loaded from={read} what="The versions">
        {({ items }) => <Few items={items} few={4} label="Versions" idOf={(v) => String(v.version)}>{(v) => <Version v={v} onCompare={() => setCompared(v)} />}</Few>}
      </Loaded>
      {compared && <CompareSheet prompt={prompt} version={compared} onClose={() => setCompared(null)} />}
    </SectionCard>
  );
}

function Version({ v, onCompare }: { v: PromptVersion; onCompare: () => void }) {
  const state = STATES[v.state];
  const shown = v.readable;
  return (
    <li className="flex items-start justify-between gap-3 border-b py-2.5 last:border-b-0">
      <div className="grid min-w-0 gap-0.5">
        <span className="flex flex-wrap items-baseline gap-x-3"><b className="font-semibold">Version {v.version}</b>{state && <Status {...state} />}</span>
        {shown && v.note && <span className="wrap-anywhere">{v.note}</span>}
        <span className="text-muted-foreground">By <PersonName email={v.author} />, <When at={v.created_at} className={IN_LINE} /><Decided v={v} />{!shown && ". The text is visible after approval."}</span>
        {v.refusal && <span className="wrap-anywhere">“{v.refusal}”</span>}
      </div>
      {v.state !== "in_use" && shown && <Button type="button" variant="link" className="shrink-0 px-1" aria-label={`Compare version ${v.version} with the current version`} onClick={onCompare}>Compare…</Button>}
    </li>
  );
}

function Decided({ v }: { v: PromptVersion }) {
  if (v.refused_by) return <>. Declined by <PersonName email={v.refused_by} /></>;
  return v.approved_by ? <>. Approved by <PersonName email={v.approved_by} /></> : null;
}

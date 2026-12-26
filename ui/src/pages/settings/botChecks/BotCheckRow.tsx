import { Hash, Play, ShieldCheck, Trash2 } from "lucide-react";

import type { BotCheck } from "@/api/admin/types";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { Opens } from "../section/go";
import { toEndpoint } from "../section/places";
import { Said } from "../section/Said";
import { Shortened } from "../section/Shortened";
import { KINDS, sayForms, sayLevel, sayWait, type CheckUse } from "./rules";
import { LONGEST_SECONDS, type Tried } from "./useTry";

export interface CheckActs {
  edit: () => void;
  tryIt: () => void;
  remove: () => void;
}

interface Props {
  check: BotCheck;
  uses: CheckUse[];
  tried?: Tried;
  still: boolean;
  acts: CheckActs;
}

/** One bot check: what it is, what uses it, and whether it works. */
export function BotCheckRow({ check: c, uses, tried, still, acts }: Props) {
  const Icon = c.provider === "pow" ? Hash : ShieldCheck;
  return (
    <li aria-label={c.name} className="grid gap-x-4 gap-y-2 border-t py-3 last:pb-0 @2xl:grid-cols-[minmax(0,1fr)_16rem_auto]">
      <div className="grid min-w-0 content-start gap-0.5 wrap-anywhere">
        <div className="flex flex-wrap items-center gap-x-2.5"><b><Icon aria-hidden className="mr-1.5 inline size-3.5 align-[-2px]" />{c.name}</b>{!c.usable && <Status word="Not available" tone="bad" />}</div>
        <p className="text-xs text-muted-foreground">{KINDS[c.provider].name}{c.provider === "pow" && `. ${sayLevel(c.difficulty)}, ${sayWait(c.difficulty)}`}</p>
        {!c.usable && <Unusable uses={uses.length} />}
        <div role="status">{tried && <TrySaid check={c} tried={tried} />}</div>
      </div>
      <UsedBy uses={uses} />
      {!still && (
        <div className="flex items-start gap-1.5">
          <Button type="button" variant="outline" data-focus={`edit:${c.name}`} aria-label={`Edit ${c.name}`} onClick={acts.edit}>Edit</Button>
          <ActionMenu
            label={`More actions for ${c.name}`}
            groups={[[{ id: "try", label: "Test", icon: Play, reason: c.usable ? undefined : "The signing key is missing", hint: c.provider === "pow" ? "Your browser solves a challenge" : "Checks whether the secret key is correct", onSelect: acts.tryIt }]]}
            destructive={[{ id: "delete", label: "Delete…", icon: Trash2, reason: sayInUse(uses.length), onSelect: acts.remove }]}
          />
        </div>
      )}
    </li>
  );
}

function Unusable({ uses }: { uses: number }) {
  if (uses === 0) return null;
  return <p>Its {sayForms(uses)} cannot be used until the signing key is added or {uses === 1 ? "it uses" : "they use"} another check.</p>;
}

/** Why it cannot be deleted. */
function sayInUse(n: number): string | undefined {
  if (n === 0) return undefined;
  return n === 1 ? `Used by ${sayForms(1)}. Choose another check there first` : `Used by ${sayForms(n)}. Choose another check there first`;
}

function UsedBy({ uses }: { uses: CheckUse[] }) {
  return (
    <div className="min-w-0 text-xs wrap-anywhere">
      <span className="text-muted-foreground">Used by</span>
      {uses.length === 0 ? <p>Not used yet</p> : <Shortened items={uses} first={3}>{(shown) => <ul>{shown.map((u) => <li key={u.id}><Opens to={toEndpoint(u.id)}>{u.name}</Opens></li>)}</ul>}</Shortened>}
    </div>
  );
}

function TrySaid({ check, tried: { running, ok, seconds, says, answered, failed } }: { check: BotCheck; tried: Tried }) {
  const service = KINDS[check.provider].name;
  const puzzle = check.provider === "pow";
  if (running) return <span className="text-muted-foreground">{puzzle ? "Your browser is solving a challenge…" : `Checking with ${service}…`}</span>;
  if (failed) return <Said>The test failed. {failed}</Said>;
  if (puzzle) return ok ? <Said ok>Your browser solved a challenge in {(seconds ?? 0).toFixed(1)} seconds.</Said> : <Said>Your browser did not solve a challenge within {LONGEST_SECONDS} seconds. Choose an easier level.</Said>;
  if (ok) return <Said ok>{says}</Said>;
  return <><Said>{says}</Said>{answered && <span className="text-xs text-muted-foreground"> Response: {answered}.</span>} <span className="text-xs text-muted-foreground">Copy the secret key from your account again.</span></>;
}

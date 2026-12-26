import { useState } from "react";
import { Link, Undo2 } from "lucide-react";

import { useKnowledgeChange, type KnowledgeChangeDetail } from "@/api/portal/hooks/knowledgeChanges";
import type { Target } from "@/api/portal/hooks/insights";
import { useNames } from "@/api/portal/hooks/names";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { SideFact } from "@/components/ui/detail-fact";
import { Status } from "@/components/ui/status";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { sayDate, sayDateAndHour } from "@/lib/values";
import { Few } from "../parts/Few";
import { listOf } from "../parts/listOf";
import type { KnowledgePageProps, Navigate } from "../parts/KnowledgeFrame";
import { Lines, RefLink } from "../parts/RefLink";
import { loadOf, Part, ThingPage, upTo, type ThingPageProps } from "../parts/ThingPage";
import { iconOf, pathOf } from "../parts/targets";
import { Wrote } from "../insights/Wrote";
import { changePath, CHANGES_PATH } from "./address";
import { ChangeParts } from "./ChangeParts";
import { UndoForm } from "./UndoForm";
import { kindOf, sayBlock, sayCannot, sayInsights, sayUndone, sayWillUndo, STATUS, titleOf } from "./words";

type NameOf = (email: string) => string;

function Behind({ change: { insights }, onNavigate }: { change: KnowledgeChangeDetail; onNavigate: Navigate }) {
  if (insights.length === 0) return null;
  return (
    <Part title={insights.length > 1 ? `Based on ${insights.length} insights` : "Based on this insight"}>
      <Few items={insights}>
        {(shown) => <Lines>{shown.map((i) => <li key={i.id}>{i.gone ? <span className="text-muted-foreground">{i.name || "An insight"}, withdrawn since</span> : <RefLink reference={`mcp:insight:${i.id}`} name={i.name} kind="insight" onNavigate={onNavigate} />}</li>)}</Lines>}
      </Few>
    </Part>
  );
}

/** That it was undone, by whom and what that did. */
function Undone({ change, nameOf }: { change: KnowledgeChangeDetail; nameOf: NameOf }) {
  const { undone, insights } = change;
  if (!undone) return null;
  return (
    <Part title={<Status word={STATUS.undone.word} />}>
      <p>{nameOf(undone.by)} undid this change{undone.at && `, ${sayDateAndHour(new Date(undone.at))}`}. {sayUndone(change)}</p>
      {undone.reason && <Wrote by={undone.by} note={undone.reason} />}
      {insights.length > 0 && <p className="text-muted-foreground">{sayInsights(insights.length, ["was returned", "were returned"]).replace(/^t/, "T")} to review.</p>}
    </Part>
  );
}

/** Undo it, or why that is not possible: said before it is tried. */
function Undoing({ change, nameOf, onUndo, onNavigate }: { change: KnowledgeChangeDetail; nameOf: NameOf; onUndo: () => void; onNavigate: Navigate }) {
  const { block, insights } = change;
  if (change.undone) return <Undone change={change} nameOf={nameOf} />;
  if (block) {
    const newer = block.change && changePath(block.change);
    return (
      <Part title="This change cannot be undone">
        <p>{sayBlock(change, nameOf)}</p>
        {newer && <div><Button type="button" variant="outline" onClick={() => onNavigate(newer)}>View newer change</Button></div>}
        {(block.why === "prompt" || block.why === "old_catalog") && <p>Ask your assistant to make the correction.</p>}
      </Part>
    );
  }
  return (
    <Part title="Undo this change">
      <p>{sayWillUndo(change)}{insights.length > 0 && `, and ${sayInsights(insights.length, ["is", "are"])} returned to review`}.</p>
      <div><Button type="button" variant="outline" onClick={onUndo}><Undo2 aria-hidden />Undo this change…</Button></div>
    </Part>
  );
}

function TargetLine({ target, onNavigate }: { target: Target; onNavigate: Navigate }) {
  if (!target.state) return <RefLink reference={target.reference} name={target.name} kind={target.kind} onNavigate={onNavigate} />;
  const at = target.deleted_at ? ` on ${sayDate(new Date(target.deleted_at))}` : "";
  return <><s className="wrap-anywhere">{target.name}</s><div className="text-muted-foreground">{target.state === "trash" ? "In Trash" : `Deleted${at}`}</div></>;
}

function AboutChange({ change, nameOf, onNavigate }: { change: KnowledgeChangeDetail; nameOf: NameOf; onNavigate: Navigate }) {
  return (
    <Part title="About this change">
      <div className="grid gap-1.5">
        <SideFact label={kindOf(change)}><Few items={change.targets} limit={5}>{(shown) => <Lines>{shown.map((t) => <li key={`${t.reference ?? ""}${t.name}`}><TargetLine target={t} onNavigate={onNavigate} /></li>)}</Lines>}</Few></SideFact>
        <SideFact label="Changed by">{nameOf(change.changed_by)}, with an assistant</SideFact>
        {change.approved_by && <SideFact label="Approved by">{nameOf(change.approved_by)}</SideFact>}
        <SideFact label="Date">{sayDateAndHour(new Date(change.at))}</SideFact>
      </div>
    </Part>
  );
}

const GONE = { text: "The link may be incorrect, or the change does not exist.", go: "Go to Changes" };

function useNameOf(change: KnowledgeChangeDetail): NameOf {
  const names = useNames([change.changed_by, change.approved_by, change.undone?.by, change.block?.by]);
  return (email) => names[email.toLowerCase()] ?? (email || "Someone");
}

function menuOf(change: KnowledgeChangeDetail, onNavigate: Navigate, onUndo: () => void): Action[][] {
  const target = change.targets[0];
  const there = target && !target.state ? pathOf(target.reference) : null;
  return [
    [
      { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(changePath(change.id))) },
      ...(there ? [{ id: "target", label: `Open the ${kindOf(change).toLowerCase()}`, icon: iconOf(change.kind), onSelect: () => onNavigate(there) }] : []),
    ],
    change.undone ? [] : [{ id: "undo", label: "Undo this change…", icon: Undo2, reason: sayCannot(change), onSelect: onUndo }],
  ];
}

type Frame = Pick<ThingPageProps, "up" | "word" | "load" | "onAgain" | "gone">;

function ChangeShown({ change, frame, onNavigate }: { change: KnowledgeChangeDetail; frame: Frame; onNavigate: Navigate }) {
  const [undoing, setUndoing] = useState(false);
  const nameOf = useNameOf(change);
  const undo = () => setUndoing(true);
  const standing = <Undoing change={change} nameOf={nameOf} onUndo={undo} onNavigate={onNavigate} />;
  // What bars an undo is read first. The offer to undo stands after the facts.
  const barred = Boolean(change.undone ?? change.block);
  return (
    <>
      <ThingPage
        {...frame}
        name={titleOf(change)}
        line={<span>{nameOf(change.changed_by)} made this change, {sayDateAndHour(new Date(change.at))}</span>}
        actions={<ActionMenu label="More actions" groups={menuOf(change, onNavigate, undo)} />}
        first={(phone) => <>{phone && barred && standing}<ChangeParts change={change} /></>}
        top={(phone) => !phone && barred && standing}
        main={<Behind change={change} onNavigate={onNavigate} />}
        side={<><AboutChange change={change} nameOf={nameOf} onNavigate={onNavigate} />{!barred && standing}</>}
      />
      {undoing && <UndoForm change={change} onClose={() => setUndoing(false)} />}
    </>
  );
}

/** One change: what it was before and after, the insights behind it, and undoing it. */
export function ChangePage({ id, currentPath, onNavigate }: KnowledgePageProps & { id: string }) {
  const { data: change, error, refetch } = useKnowledgeChange(id);
  const list = listOf(CHANGES_PATH, currentPath);
  const frame: Frame = { up: upTo(onNavigate, "Changesets", list), word: "change", load: loadOf(change !== undefined, error), onAgain: () => void refetch(), gone: GONE };
  return change ? <ChangeShown key={id} change={change} frame={frame} onNavigate={onNavigate} /> : <ThingPage {...frame} name="" />;
}

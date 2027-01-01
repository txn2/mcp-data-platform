import { useState } from "react";
import { ArchiveRestore, Copy, CopyPlus, Link, Pencil } from "lucide-react";

import { useArchiveItems, type Epic, type WorkItem, type WorkPatch } from "@/api/portal/hooks/work";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button, IconButton } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { Person } from "@/components/patterns/Person";
import { copyLink, copyText } from "@/lib/copyLink";
import type { HistoryEntry } from "@/lib/discussion";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { sayMomentInFull } from "@/lib/values";
import { BudgetFacts } from "../../logs/BudgetFacts";
import { LogButton } from "../../logs/LogButton";
import { LoggedCard } from "../../logs/LoggedCard";
import { ofItem } from "../../logs/targets";
import { PersonName } from "../../parts";
import { actions, toWork, type May, type Navigate } from "../../words";
import { NewItemSheet, type ItemStart } from "../NewItemSheet";
import { StateMenu } from "../StateMenu";
import { useDesk, type Desk } from "../useDesk";
import { capital, isShut, outcomeWord, sayBoth, sayDay, sayDue, short, stateOf, STATES, today } from "../workWords";
import { AttributeFacts } from "./AttributeFacts";
import { ItemStory } from "./ItemStory";
import { datesOf } from "./story";
import { TalkFacts } from "./TalkFacts";
import { Fact, LateTag, OnlyRead, Tag, ThingBody, ThingHead } from "./ThingHead";
import { News } from "./News";
import { Written } from "./Written";

interface ItemProps {
  item: WorkItem;
  epics: Epic[];
  may: May;
  onNavigate: Navigate;
}

/** One work item: what it is, where it stands, and what people say about it (#3320). */
export function ItemPage({ item: x, epics, may, onNavigate }: ItemProps) {
  const [editing, setEditing] = useState(false);
  const [again, setAgain] = useState(false);
  const shelved = Boolean(x.archived_at);
  const can = may.write && !shelved;
  const desk = useDesk({ mayWrite: () => can, mayArchive: () => may.lead && !shelved, epics });
  const putBack = usePutBack(x, epics, desk);

  const menu = [
    actions(
      { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(toWork(x.project, x.reference))) },
      { id: "number", label: `Copy ${x.reference}`, icon: Copy, onSelect: () => copyText(x.reference, "The number", `${x.reference} copied`) },
    ),
    actions(
      can && { id: "edit", label: "Edit title and description", icon: Pencil, onSelect: () => setEditing(true) },
      can && { id: "again", label: "Duplicate…", icon: CopyPlus, onSelect: () => setAgain(true) },
    ),
    desk.menu(x).filter((a) => a.id === "archive"),
  ];
  return (
    <>
      <ThingHead
        project={x.project}
        reference={x.reference}
        title={x.title}
        epic={{ reference: x.epic_reference, title: x.epic_title }}
        archived={shelved}
        tags={<Tags item={x} />}
        onNavigate={onNavigate}
        actions={<><LogButton main on={ofItem(x)} project={x.project} /><StateMenu main item={x} can={can} busy={desk.isMoving(x.id)} onState={(s) => void desk.go(x, s)} /><ActionMenu label="More actions for this work item" groups={menu} /></>}
      />
      {shelved && <Shelved item={x} boss={may.lead} epics={epics} />}
      <News told={{ id: x.id, epic: false, epics }} history={x.history} />
      <Refusal desk={desk} item={x} />
      {isStuck(x) && <Waits item={x} can={can} desk={desk} onNavigate={onNavigate} />}
      <ThingBody facts={<Facts item={x} can={can} desk={desk} epics={epics} onNavigate={onNavigate} />}>
        <Written thing={x} can={can} editing={editing && can} onEditing={setEditing} onNavigate={onNavigate} />
        <LoggedCard kind="work_item" id={x.id} onNavigate={onNavigate} />
        <ItemStory id={x.id} project={x.project} reference={x.reference} history={x.history} epics={epics} writes={may.write} closed={x.archived_at && ARCHIVED} onNavigate={onNavigate} onPutBack={can ? putBack.send : undefined} current={putBack.current} />
      </ThingBody>
      <OnlyRead may={may} />
      {desk.sheets}
      {again && <NewItemSheet project={x.project} epics={epics} start={likeIt(x, epics)} onClose={() => setAgain(false)} onMade={(made) => onNavigate(toWork(made.project, made.reference))} />}
    </>
  );
}

const ARCHIVED = "This work item is archived. Restore it to add comments.";

/** What another one like it starts with. Its epic only while new work can be put there. */
const likeIt = (x: WorkItem, epics: Epic[]): ItemStart => ({ title: x.title, text: x.text ?? "", ...(epics.some((e) => e.id === x.epic && !isShut(e)) && { epic: x.epic }) });
const isStuck = (x: WorkItem) => x.state === "blocked" && !x.archived_at;

function Tags({ item: x }: { item: WorkItem }) {
  if (x.archived_at) return <Tag>Archived</Tag>;
  if (x.late) return <LateTag />;
  if (x.state !== "closed") return null;
  return <><Tag>{outcomeWord(x.outcome)}</Tag><span className="text-muted-foreground">closed <When at={x.state_at} /></span></>;
}

function Refusal({ desk, item: x }: { desk: Desk; item: WorkItem }) {
  const no = desk.refused[x.id];
  if (!no) return null;
  return (
    <div role="alert">
      <Note tone="error">
        {no.text}
        <div className="mt-1 flex gap-2">{no.again && <Button type="button" variant="outline" onClick={no.again}>Try again</Button>}<Button type="button" variant="outline" onClick={() => desk.dismiss(x.id)}>OK</Button></div>
      </Note>
    </div>
  );
}

function OtherLink({ to, children, onNavigate }: { to: string; children: React.ReactNode; onNavigate: Navigate }) {
  return <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} className="inline-flex max-w-full items-center rounded-sm font-medium text-link outline-none wrap-anywhere hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11">{children}</a>;
}

/** What a blocked item waits for, and the way on when that has ended. */
function Waits({ item: x, can, desk, onNavigate }: { item: WorkItem; can: boolean; desk: Desk; onNavigate: Navigate }) {
  const by = x.blocked_by;
  const change = (label: string) => can && <Button type="button" variant="outline" onClick={() => desk.open("reason", x)}>{label}</Button>;
  if (by) {
    const over = by.state === "closed";
    return (
      <Note tone="warn" title="Blocked by another work item">
        <OtherLink to={toWork(x.project, by.reference)} onNavigate={onNavigate}>{by.reference} {by.title}</OtherLink>
        {over ? <p>{by.reference} is closed, so this item is no longer blocked.</p> : <p className="text-muted-foreground">{stateOf(by.state).title}{by.assignee && <>, <PersonName email={by.assignee} /></>}</p>}
        <div className="mt-1.5 flex flex-wrap gap-2 empty:hidden">{over && can && <Button type="button" variant="outline" onClick={() => void desk.go(x, "todo")}>Move to To Do</Button>}{change(over ? "Change reason…" : "Change…")}</div>
      </Note>
    );
  }
  return (
    <Note tone="warn" title={x.blocked_reason ? <>Blocked: <span className="font-normal">{x.blocked_reason}</span></> : "The blocking work item was deleted."}>
      {!x.blocked_reason && <p>Update the reason, or change the status.</p>}
      <div className="mt-1.5 empty:hidden">{change("Change…")}</div>
    </Note>
  );
}

const Change = ({ label, name, onClick }: { label: string; name: string; onClick: () => void }) => <IconButton label={label} size="icon-sm" data-focus={`fact-${name}`} onClick={onClick}><Pencil aria-hidden /></IconButton>;

const Unset = ({ children }: { children: string }) => <span className="text-muted-foreground">{children}</span>;

/** The item is due after the day its epic ends. */
const isAfter = (x: WorkItem, epic?: Epic): epic is Epic => Boolean(epic?.due && x.due && x.due > epic.due && x.state !== "closed" && !isShut(epic));

function sayEpicEnd(epic?: Epic): string {
  if (epic?.perpetual) return "Ongoing";
  return epic?.due ? `${epic.due < today() ? "Was due" : "Due"} ${sayDay(epic.due)}` : "";
}

function Facts({ item: x, can, desk, epics, onNavigate }: { item: WorkItem; can: boolean; desk: Desk; epics: Epic[]; onNavigate: Navigate }) {
  const epic = epics.find((e) => e.id === x.epic);
  const pencil = (label: string, what: "who" | "due" | "epic") => can && <Change label={label} name={what} onClick={() => desk.open(what, x)} />;
  return (
    <>
      <Fact label="Assignee" change={pencil("Change assignee", "who")} sub={x.assignee_off_team && <span className="text-warn">This person is no longer on the team. Assign the item to someone else.</span>}>
        {x.assignee ? <Person email={x.assignee} /> : <Unset>Unassigned</Unset>}
      </Fact>
      <Fact label="Start" change={can && <Change label="Change start date" name="start" onClick={() => desk.open("due", x)} />}>{x.start ? sayDay(x.start) : <Unset>No start date</Unset>}</Fact>
      <Fact label="Due" change={pencil("Change due date", "due")} sub={isAfter(x, epic) && <span className="text-warn">After “{short(epic.title, 40)}” ends, {sayDay(epic.due!)}</span>}>
        {x.due ? <span className={x.late ? "font-medium text-destructive" : ""}>{capital(sayDue(x))}</span> : <Unset>No due date</Unset>}
      </Fact>
      <Fact label="Epic" change={pencil("Change epic", "epic")} sub={sayEpicEnd(epic)}>{x.epic_title}</Fact>
      <AttributeFacts kind="work_item" thing={x} can={can} />
      <BudgetFacts kind="work_item" id={x.id} />
      <Waiting item={x} onNavigate={onNavigate} />
      <Fact label="Created"><PersonName email={x.created_by} />, <span title={sayMomentInFull(new Date(x.created_at))}>{sayDay(x.created_at)}</span></Fact>
      <TalkFacts id={x.id} closed={Boolean(x.archived_at)} onNavigate={onNavigate} />
    </>
  );
}

const FEW = 3;

/** The items that cannot go on before this one is done. */
function Waiting({ item: { project, waiting = [] }, onNavigate }: { item: WorkItem; onNavigate: Navigate }) {
  if (waiting.length === 0) return null;
  return (
    <Fact label="Blocks">
      <span className="grid justify-items-start">
        {waiting.slice(0, FEW).map((w) => <OtherLink key={w.id} to={toWork(project, w.reference)} onNavigate={onNavigate}>{w.reference} {w.title}</OtherLink>)}
        {waiting.length > FEW && <Unset>{`and ${waiting.length - FEW} more`}</Unset>}
      </span>
    </Fact>
  );
}

/** An archived this itemem is only read. A Lead puts it back on the board. */
function Shelved({ item: x, boss, epics }: { item: WorkItem; boss: boolean; epics: Epic[] }) {
  const restore = useArchiveItems(x.project, "restore");
  const [no, setNo] = useState("");
  const epic = epics.find((e) => e.id === x.epic);
  const send = () => restore.mutate([x.id], {
    onSuccess: ({ refused }) => {
      if (refused.length > 0) setNo(epic && isShut(epic) ? `Its epic “${short(epic.title, 40)}” is closed. Reopen the epic first.` : refused[0]!.reason);
      else {
        toast({ text: `Restored to the board, in ${stateOf(x.state).title}` });
        document.querySelector<HTMLElement>('[data-focus="thing"]')?.focus();
      }
    },
    onError: (e) => setNo(e.message),
  });
  return (
    <Note title="This work item is archived.">
      <p><PersonName email={x.archived_by ?? ""} /> archived this item <When at={x.archived_at!} />. Restore it to make changes or add comments.</p>
      {no && <p role="alert" className="mt-1 text-destructive">The work item could not be restored. {no}</p>}
      <div className="mt-1.5">{boss ? <Button type="button" variant="outline" busy={restore.isPending && "Restoring…"} onClick={send}><ArchiveRestore aria-hidden />Restore</Button> : <span className="text-muted-foreground">Leads can restore it.</span>}</div>
    </Note>
  );
}

/** Puts one fact back to what it was before a change in the history. */
function usePutBack(x: WorkItem, epics: Epic[], desk: Desk) {
  const now: Record<string, string> = { title: x.title, description: x.text ?? "", state: stateOf(x.state).title, day: x.due ? sayDay(x.due) : "", start: x.start ? sayDay(x.start) : "", dates: sayBoth(x), epic: x.epic_title };
  const changeOf = (e: HistoryEntry) => x.history?.find((c, i) => `change-${c.at}-${i}` === e.id);
  const toState = async (from: string) => {
    const to = STATES.find((s) => s.id === from)!.id;
    const answer = await desk.ask(x, to);
    if (answer !== null) await desk.move(x, { state: to }, answer);
  };
  const send = (e: HistoryEntry): Promise<void> => {
    const from = changeOf(e)?.from ?? "";
    const patch: Record<string, () => WorkPatch> = {
      title: () => ({ title: e.before }),
      description: () => ({ text: e.before ?? "" }),
      epic: () => ({ epic: epics.find((p) => p.id === from)?.id ?? from }),
      day: () => ({ due: from }),
      start: () => ({ start: from }),
      dates: () => datesOf(from),
      assignee: () => ({ assignee: from }),
    };
    return e.what === "state" ? toState(from) : desk.set(x, (patch[e.what ?? ""] ?? patch.assignee!)());
  };
  return { send, current: (what: string) => now[what] };
}

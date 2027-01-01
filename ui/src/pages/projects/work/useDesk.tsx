import { useRef, useState, type ReactNode } from "react";
import { Archive, ArrowRight, CalendarDays, ClipboardList, Copy, Pencil, User } from "lucide-react";

import { toastWithUndo } from "@/api/changes";
import { deleteConversation } from "@/api/portal/hooks/conversations";
import { useCreateThread } from "@/api/portal/hooks/threads";
import { useLogs, type Log } from "@/api/portal/hooks/logs";
import { patchWork, useArchiveItems, useChangeWork, useWorkRefresh, type Epic, type WorkItem, type WorkPatch, type WorkState } from "@/api/portal/hooks/work";
import { isLogged } from "@/components/logs/logWords";
import type { Action } from "@/components/ui/action-menu";
import { isFinal, type Refusal } from "@/lib/boardMoves";
import { copyText } from "@/lib/copyLink";
import { toast } from "@/lib/toast";
import { useLatest } from "@/lib/useLatest";
import { AskSheet } from "../frame/AskSheet";
import { LogSheet } from "../logs/LogSheet";
import { ofItem } from "../logs/targets";
import { actions } from "../words";
import { afterEpic, DaySheet, EpicSheet, PersonSheet } from "./DeskSheets";
import { BlockedSheet, ClosedSheet, type MoveAnswer } from "./MoveQuestions";
import { useSayName, useWhy } from "./usePeople";
import { saidDates, short, stateOf, STATES } from "./workWords";

export interface DeskOptions {
  mayWrite: (item: WorkItem) => boolean;
  mayArchive: (item: WorkItem) => boolean;
  /** To say when a day is after the end of an epic, and to move an item to another one. */
  epics?: Epic[];
  /** Whether the filters hide an item now, which is said with the change. */
  hides?: (item: WorkItem) => boolean;
}

type Ask =
  | { what: "blocked" | "closed"; item: WorkItem; answer: (a: MoveAnswer | null) => void }
  | { what: "reason" | "who" | "due" | "epic" | "archive" | "log"; item: WorkItem };

export interface Place {
  state: WorkState;
  /** The item it is put beside, one of the two. */
  before?: string;
  after?: string;
}

export interface Desk {
  /** What has to be known before a move, or undefined. */
  ask: (item: WorkItem, state: WorkState) => Promise<MoveAnswer | null> | undefined;
  /** Saves a move, or takes the last one back. Rejects with a sentence. */
  move: (item: WorkItem, to: Place, answer?: MoveAnswer, undo?: boolean) => Promise<void>;
  /** The same for a row: asks, saves, says so, and says on the row why not. */
  go: (item: WorkItem, state: WorkState) => Promise<void>;
  /** Saves some facts of an item. Rejects with a sentence. */
  set: (item: WorkItem, patch: WorkPatch) => Promise<void>;
  open: (what: "reason" | "who" | "due" | "epic" | "archive" | "log", item: WorkItem) => void;
  menu: (item: WorkItem) => Action[];
  /** The other states, as actions of a menu. */
  states: (item: WorkItem) => Action[];
  refused: Record<string, Refusal>;
  dismiss: (id: string) => void;
  isMoving: (id: string) => boolean;
  /** Whether this version of an item came from this page. */
  isMine: (item: WorkItem) => boolean;
  sheets: ReactNode;
}

const stamp = (x: { id: string; version: number }) => `${x.id}@${x.version}`;

/** What puts an item back where it was. */
function backTo(was: WorkItem, { before, after }: Partial<Place>): WorkPatch {
  return {
    state: was.state,
    before,
    after,
    ...(was.state === "blocked" && (was.blocked_by ? { blocked_by: was.blocked_by.id } : { blocked_reason: was.blocked_reason })),
    ...(was.state === "closed" && { outcome: was.outcome ?? "done" }),
  };
}

/** Records an entry on it, where a log is in use for its project. */
const logAction = (logs: Log[], write: boolean, x: WorkItem, onSelect: () => void): Action | false =>
  write && !x.archived_at && logs.some((l) => isLogged(l, "work_item", x.project)) && { id: "log", label: "Add entry…", icon: ClipboardList, onSelect };

/** Everything that is done to a work item where it is listed, the same on the board, in a list, in an epic and in My work. */
export function useDesk({ mayWrite, mayArchive, epics = [], hides = () => false }: DeskOptions): Desk {
  const change = useChangeWork();
  const thread = useCreateThread();
  const refresh = useWorkRefresh();
  const [asked, setAsked] = useState<Ask | null>(null);
  const [saving, setSaving] = useState<{ busy: boolean; failure?: string }>({ busy: false });
  const [refused, setRefused] = useState<Record<string, Refusal>>({});
  const [moving, setMoving] = useState<string[]>([]);
  const before = useRef(new Map<string, WorkItem>());
  const notes = useRef(new Map<string, string>());
  const mine = useRef(new Set<string>());
  // The newest known of each item, for an Undo or a second try that comes later.
  const latest = useRef(new Map<string, WorkItem>());
  const why = useWhy();
  const logs = useLogs();
  const hidden = useLatest(hides);

  const say = (id: string, refusal?: Refusal) => setRefused(({ [id]: _gone, ...rest }) => (refusal ? { ...rest, [id]: refusal } : rest));
  const dismiss = (id: string) => say(id);

  const send = async (item: WorkItem, patch: WorkPatch) => {
    const version = Math.max(item.version, latest.current.get(item.id)?.version ?? 0);
    try {
      const { work_item: now = item } = await change.mutateAsync({ project: item.project, ref: item.id, patch: { ...patch, base_version: version } });
      mine.current.add(stamp(now));
      latest.current.set(now.id, now);
      return now;
    } catch (e) {
      throw await why(e);
    }
  };

  const post = async (item: WorkItem, note: string) => {
    try {
      const { id } = await thread.mutateAsync({ kind: "comment", target_type: "knowledge_page", knowledge_page_id: item.id, body: note });
      notes.current.set(item.id, id);
    } catch {
      say(item.id, {
        text: `The item was closed, but your note could not be saved. “${short(note, 120)}”`,
        again: () => { dismiss(item.id); void post(item, note).then(() => toast({ text: "Your note was added to the discussion" })); },
      });
    }
  };

  const takeBack = async (item: WorkItem, to: Place) => {
    await send(item, backTo(before.current.get(item.id) ?? { ...item, state: to.state }, to));
    const note = notes.current.get(item.id);
    notes.current.delete(item.id);
    if (note) await deleteConversation(note).catch(() => toast({ text: "The item was reopened. Your note stays in the discussion" }));
  };

  const move: Desk["move"] = async (item, to, answer = {}, undo = false) => {
    dismiss(item.id);
    if (undo) return takeBack(item, to);
    const { note, ...said } = answer;
    before.current.set(item.id, item);
    await send(item, { ...to, state: to.state === item.state ? undefined : to.state, ...said });
    if (note) void post(item, note);
  };

  const ask: Desk["ask"] = (item, state) => {
    if (state !== "blocked" && state !== "closed") return undefined;
    return new Promise((answer) => setAsked({ what: state, item, answer }));
  };

  const go: Desk["go"] = async (item, state) => {
    if (state === item.state || moving.includes(item.id)) return;
    const answer = await ask(item, state);
    if (answer === null) return;
    setMoving((all) => [...all, item.id]);
    try {
      await move(item, { state }, answer);
      const hiddenNow = hidden.current({ ...item, state }) ? ". It is hidden by your filters" : "";
      toastWithUndo(`“${short(item.title, 40)}” moved to ${stateOf(state).title}${hiddenNow}`, () => latestUndo.current(item), () => void refresh(item.project));
    } catch (e) {
      say(item.id, { text: `The item could not be moved. ${(e as Error).message}`, again: isFinal(e) ? undefined : () => { dismiss(item.id); void latestGo.current(item.id, state); } });
    } finally {
      setMoving((all) => all.filter((id) => id !== item.id));
    }
  };

  const latestUndo = useLatest((item: WorkItem) => takeBack(latest.current.get(item.id) ?? item, { state: item.state }));
  const latestGo = useLatest(async (id: string, state: WorkState) => {
    const item = latest.current.get(id);
    if (item) await go(item, state);
  });
  const seen = (item: WorkItem) => {
    if ((latest.current.get(item.id)?.version ?? 0) <= item.version) latest.current.set(item.id, item);
  };

  const close = () => { setAsked(null); setSaving({ busy: false }); };
  const save = (item: WorkItem, patch: WorkPatch, said: string, back: WorkPatch) => {
    setSaving({ busy: true });
    send(item, patch).then((now) => {
      close();
      toastWithUndo(`${said}${hidden.current(now) ? ". It is hidden by your filters" : ""}`, () => patchWork(item.project, item.id, { ...back, base_version: now.version }), () => void refresh(item.project));
    }, (e: Error) => setSaving({ busy: false, failure: e.message }));
  };

  const open: Desk["open"] = (what, item) => setAsked({ what, item });
  const menu: Desk["menu"] = (item) => {
    seen(item);
    const write = mayWrite(item);
    const rest = item.state === "closed" || item.state === "backlog";
    return actions(
      logAction(logs, write, item, () => open("log", item)),
      write && { id: "who", label: item.assignee ? "Change assignee…" : "Assign…", icon: User, onSelect: () => open("who", item) },
      write && { id: "due", label: datesLabel(item), icon: CalendarDays, onSelect: () => open("due", item) },
      write && item.state === "blocked" && { id: "reason", label: "Change reason…", icon: Pencil, onSelect: () => open("reason", item) },
      { id: "copy", label: `Copy ${item.reference}`, icon: Copy, onSelect: () => copyText(item.reference, "The number", `${item.reference} copied`) },
      mayArchive(item) && { id: "archive", label: "Archive…", icon: Archive, reason: rest ? undefined : "Available only in Closed or Backlog", onSelect: () => open("archive", item) },
    );
  };
  const states: Desk["states"] = (item) => {
    seen(item);
    if (!mayWrite(item)) return [];
    return STATES.filter((s) => s.id !== item.state).map((s) => ({ id: `to:${s.id}`, label: `Move to ${s.title}${s.id === "blocked" || s.id === "closed" ? "…" : ""}`, icon: ArrowRight, onSelect: () => void go(item, s.id) }));
  };

  return {
    ask, move, go, open, menu,
    set: (item, patch) => send(item, patch).then(() => undefined), states, refused, dismiss,
    isMoving: (id) => moving.includes(id),
    isMine: (item) => mine.current.has(stamp(item)),
    sheets: asked && <Sheets asked={asked} epics={epics} saving={saving} onClose={close} onSave={save} />,
  };
}

const datesLabel = ({ start, due }: WorkItem) => (start || due ? "Change dates…" : "Set dates…");

type Save = (item: WorkItem, patch: WorkPatch, said: string, back: WorkPatch) => void;

function Sheets({ asked, epics, saving, onClose, onSave }: { asked: Ask; epics: Epic[]; saving: { busy: boolean; failure?: string }; onClose: () => void; onSave: Save }) {
  const { item, what } = asked;
  const fact = { about: `“${short(item.title)}”`, busy: saving.busy, failure: saving.failure, onClose };
  const sayName = useSayName();
  if (what === "log") return <LogSheet start={{ on: ofItem(item) }} project={item.project} onClose={onClose} />;
  if (what === "blocked" || what === "closed") {
    const Ask = what === "blocked" ? BlockedSheet : ClosedSheet;
    return <Ask item={item} onAnswer={(a) => { onClose(); asked.answer(a); }} />;
  }
  if (what === "reason") {
    const back = item.blocked_by ? { blocked_by: item.blocked_by.id } : { blocked_reason: item.blocked_reason };
    return <BlockedSheet item={item} busy={saving.busy} failure={saving.failure} onAnswer={(a) => (a ? onSave(item, { state: "blocked", ...a }, "Saved", { state: "blocked", ...back }) : onClose())} />;
  }
  if (what === "who") {
    return <PersonSheet {...fact} title="Set assignee" project={item.project} value={item.assignee} onSave={(assignee) => onSave(item, { assignee }, assignee ? sayDoes(sayName(assignee, item.project)) : "Assignee removed", { assignee: item.assignee ?? "" })} />;
  }
  if (what === "due") {
    return <DaySheet {...fact} title="Set dates" value={item} note={afterEpic(epics.find((e) => e.id === item.epic))} onSave={(to) => onSave(item, to, saidDates(to), { start: item.start ?? "", due: item.due ?? "" })} />;
  }
  if (what === "epic") {
    return <EpicSheet {...fact} title="Set epic" epics={epics} value={item.epic} onSave={(epic) => onSave(item, { epic }, `Moved to “${short(epics.find((e) => e.id === epic)?.title ?? "", 40)}”`, { epic: item.epic })} />;
  }
  return <ArchiveSheet item={item} onClose={onClose} />;
}

const sayDoes = (name: string) => (name === "You" ? "Assigned to you" : `Assigned to ${name}`);

function ArchiveSheet({ item, onClose }: { item: WorkItem; onClose: () => void }) {
  const archive = useArchiveItems(item.project, "archive");
  const restore = useArchiveItems(item.project, "restore");
  const [refused, setRefused] = useState("");
  const send = () => archive.mutate([item.id], {
    onSuccess: ({ refused: no }) => {
      if (no.length > 0) return setRefused(no[0]!.reason);
      onClose();
      toastWithUndo(`“${short(item.title, 40)}” archived`, () => restore.mutateAsync([item.id]), () => undefined);
    },
  });
  return (
    <AskSheet title={`Archive “${short(item.title)}”?`} act="Archive" busy={archive.isPending && "Archiving…"} failure={refused || (archive.isError && `The item could not be archived. ${archive.error.message}`)} onClose={onClose} onAct={send}>
      <p>It is removed from the board, the list and My work. You can still view it in the archive. A lead can restore it.</p>
    </AskSheet>
  );
}

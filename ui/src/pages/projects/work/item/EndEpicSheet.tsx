import { useState } from "react";
import { SheetButtons } from "../../parts";

import type { Epic, EpicStatus } from "@/api/portal/hooks/work";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { plural } from "@/lib/values";
import { AskSheet } from "../../frame/AskSheet";
import { epicItem, epicSource } from "../epicSource";
import { isShut, short } from "../workWords";
import { useEpicChange } from "./useEpicChange";

const status = (e: unknown) => (e as { status?: number } | null)?.status;

/** Ends an epic, after what that means was read: an ongoing one is archived, the other kind closed (#3321). */
export function EndEpicSheet({ epic: e, epics, onNew, onClose }: { epic: Epic; epics: Epic[]; /** Starts another ongoing epic, which has to come first. */ onNew: () => void; onClose: () => void }) {
  const alone = e.perpetual && !epics.some((x) => x.id !== e.id && x.perpetual && !isShut(x));
  if (alone) return <LastOngoing onNew={onNew} onClose={onClose} />;
  if (!e.perpetual && e.counts.open > 0) return <MoveAndClose epic={e} epics={epics} onClose={onClose} />;
  return <JustEnd epic={e} onClose={onClose} />;
}

function LastOngoing({ onNew, onClose }: { onNew: () => void; onClose: () => void }) {
  return (
    <AskSheet title="It is still active" act="New ongoing epic…" no="Leave it active" onClose={onClose} onAct={onNew}>
      <p>A project needs at least one ongoing epic for work that fits no other epic. This is the only one. Start another one first.</p>
    </AskSheet>
  );
}

function JustEnd({ epic: e, onClose }: { epic: Epic; onClose: () => void }) {
  const change = useEpicChange(e);
  const [failure, setFailure] = useState("");
  const [to, word]: [EpicStatus, string] = e.perpetual ? ["archived", "Archive"] : ["closed", "Close"];
  const send = () => void change.setStatus(to, `The epic is ${to}`).then(onClose, (error: unknown) => setFailure(sayWhy(error, change.why)));
  return (
    <AskSheet title={`${word} “${short(e.title)}”?`} act={word} busy={change.busy && "Saving…"} failure={failure} onClose={onClose} onAct={send}>
      {e.perpetual
        ? <p>{e.counts.open > 0 ? `Its ${plural(e.counts.open, "open item")} stay on the board. ` : ""}No new work can be put in it until it is made active again.</p>
        : <p>All its work is closed. It can be opened again at any time.</p>}
    </AskSheet>
  );
}

const sayWhy = (error: unknown, why: (e: unknown) => string) => (status(error) === 409 ? "It was not closed. Somebody added work to it a moment ago. Look at it first." : why(error));

function MoveAndClose({ epic: e, epics, onClose }: { epic: Epic; epics: Epic[]; onClose: () => void }) {
  const change = useEpicChange(e);
  const ongoing = epics.find((x) => x.perpetual && !isShut(x))?.id ?? null;
  const [to, setTo] = useState<string | null>(ongoing);
  const [failure, setFailure] = useState("");
  const n = e.counts.open;
  const send = () => void change.setStatus("closed", "The epic is closed", { move_open_to: to!, open: n }).then(onClose, (error: unknown) => setFailure(sayWhy(error, change.why)));
  return (
    <Sheet
      open
      kind="small"
      title={`Close “${short(e.title)}”?`}
      dirty={false}
      busy={change.busy}
      onClose={onClose}
      onSubmit={send}
      failure={failure && <Note tone="error">{failure}</Note>}
      footer={<SheetButtons busy={change.busy} doing="Closing…" onClose={onClose}>Move {plural(n, "item")} and close</SheetButtons>}
    >
      <p>{plural(n, "item")} {n === 1 ? "is" : "are"} still open. An epic closes when nothing in it is open. Move {n === 1 ? "it" : "them"} to another epic, or cancel and close {n === 1 ? "it" : "them"} first.</p>
      <PickOneField label="Move open items to" required missing="Choose an epic." source={epicSource(epics, { adding: true, except: e.id })} known={epics.map((x) => epicItem(x))} value={to} onChange={setTo} />
    </Sheet>
  );
}

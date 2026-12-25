import type { PromptDetail } from "@/api/prompts/types";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { ShareDialog } from "@/components/ShareDialog";
import { MoveSheet } from "../list/MoveSheet";
import { titleOf, type Home, type Navigate } from "../parts/words";
import { OfferSheet } from "./OfferSheet";
import { DeletePrompt, TakeBack } from "./questions";

export type Doing = "share" | "offer" | "collection" | "project" | "delete" | "take-back" | null;

/** What opens over the page of a prompt. */
export function Sheets({ prompt: p, home, doing, onClose, onNavigate }: { prompt: PromptDetail; home: Home; doing: Doing; onClose: () => void; onNavigate: Navigate }) {
  switch (doing) {
    case "share": return <ShareDialog open onOpenChange={onClose} target={{ type: "prompt", id: p.id, name: titleOf(p), ownerEmail: p.owner }} />;
    case "offer": return <OfferSheet prompt={p} onClose={onClose} />;
    case "collection": return <MoveSheet rows={[p]} admin={home !== "/prompts"} onClose={onClose} onDone={onClose} />;
    case "project": return <AddToProjectDialog kind="prompt" items={[{ id: p.id, name: titleOf(p) }]} onClose={onClose} onNavigate={onNavigate} />;
    case "take-back": return <TakeBack prompt={p} onClose={onClose} />;
    case "delete": return <DeletePrompt prompt={p} onClose={onClose} onDeleted={() => onNavigate(home, { replace: true })} />;
    default: return null;
  }
}

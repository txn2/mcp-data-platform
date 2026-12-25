import type { PromptRow } from "@/api/prompts/types";
import { MoveSheet } from "../list/MoveSheet";
import { ApproveSheet } from "./ApproveSheet";
import { DeleteQuestion } from "./DeleteQuestion";
import { OwnerSheet } from "./OwnerSheet";
import { PeopleSheet } from "./PeopleSheet";
import { ReplaceSheet } from "./ReplaceSheet";
import type { Sheet } from "./row";

export interface Doing {
  what: Sheet;
  rows: PromptRow[];
}

/** What is open for one prompt or several. */
export function Sheets({ doing: { what, rows }, personaOf, onClose, onDone }: { doing: Doing; personaOf: (name: string) => string; onClose: () => void; onDone: () => void }) {
  const same = { rows, onClose, onDone };
  switch (what) {
    case "owner": return <OwnerSheet {...same} />;
    case "people": return <PeopleSheet {...same} personaOf={personaOf} />;
    case "move": return <MoveSheet {...same} admin />;
    case "approve":
    case "again": return <ApproveSheet what={what} row={rows[0]!} personaOf={personaOf} onClose={onClose} onDone={onDone} />;
    case "delete": return <DeleteQuestion {...same} personaOf={personaOf} />;
    default: return <ReplaceSheet row={rows[0]!} personaOf={personaOf} onClose={onClose} onDone={onDone} />;
  }
}

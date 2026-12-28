import { Copy, Folder, FolderPlus } from "lucide-react";

import type { PromptRow } from "@/api/prompts/types";
import type { ListRow } from "@/components/ui/list";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { plural } from "@/lib/values";
import { COPIED, isUnused, NOT_IN_ONE, sayFor, sayStatus, sentenceOf, titleOf, toPrompt, USE_FILTER, whyNotMine, type Navigate } from "../parts/words";
import { sayLastRun, type AboutGroups, type Naming } from "./columns";

interface Around extends Naming {
  /** This server records runs. */
  used: boolean;
  /** The list holds prompts of the reader and of the library. */
  both: boolean;
  /** Given where the prompts of a collection stand together. */
  about?: AboutGroups;
  onNavigate: Navigate;
  onMove: () => void;
  onAdd: () => void;
  stars: (id: string) => Pick<ListRow, "starred" | "onStar">;
}

export const sayRuns = (p: PromptRow) => (p.runs ? `${plural(p.runs, "run")}, last ${sayLastRun(p)}` : USE_FILTER[isUnused(p) ? "never" : "new"]!);

const sayWhose = (p: PromptRow, ownerOf: Naming["ownerOf"]) => (p.shared_by ? `Shared by ${ownerOf(p)}` : ownerOf(p));

/** The few facts under the name on a phone. What the tab says already is left out. */
function lineOf(p: PromptRow, { both, used, ownerOf, personaOf }: Around): string[] {
  const own = p.mine && !p.library;
  return [both && (p.library ? "Library" : "Your prompts"), p.library ? sayFor(p, personaOf) : sayStatus(p), !own && sayWhose(p, ownerOf), used && sayRuns(p)].filter((x): x is string => Boolean(x));
}

/** One prompt in the list of a person. */
export function promptRow(p: PromptRow, around: Around): ListRow {
  const { about, onNavigate, onMove, onAdd, stars } = around;
  const group = p.collection_id ?? "";
  return {
    id: p.id, name: titleOf(p), href: inBase(toPrompt(p.id)), onOpen: () => onNavigate(toPrompt(p.id)),
    ...stars(p.id),
    under: p.shared_by ? sayWhose(p, around.ownerOf) : undefined,
    says: p.description || undefined, line: lineOf(p, around),
    group: about && { id: group || "none", title: p.collection ?? NOT_IN_ONE, ...about.get(group) },
    actions: [
      [{ id: "sentence", label: "Copy run instruction", icon: Copy, onSelect: () => copyText(sentenceOf(p), "The instruction", COPIED) }],
      [{ id: "move", label: "Move to collection…", icon: Folder, reason: whyNotMine(p), onSelect: onMove }, { id: "project", label: "Add to project…", icon: FolderPlus, onSelect: onAdd }],
    ],
  };
}

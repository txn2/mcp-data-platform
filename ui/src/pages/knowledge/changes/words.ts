import type { ChangeStatus, KnowledgeChange, KnowledgeChangeDetail } from "@/api/portal/hooks/knowledgeChanges";
import { sayDate, sayWhen } from "@/lib/values";
import { TARGETS } from "../parts/targets";

export const STATUS: Record<ChangeStatus, { word: string; help: string }> = {
  in_place: { word: "In place", help: "It is as this change left it" },
  changed_later: { word: "Changed later", help: "Someone changed the same thing later" },
  deleted: { word: "Deleted since", help: "The page or table is gone" },
  undone: { word: "Undone", help: "It was put back to what it was before" },
};

export const kindOf = (change: Pick<KnowledgeChange, "kind">): string => TARGETS[change.kind].word;
const inside = (change: KnowledgeChange) => (change.kind === "instructions" || change.kind === "other" ? "text" : kindOf(change).toLowerCase());

export const nameOf = ({ name, more }: KnowledgeChange): string => (more > 0 ? `${name} and ${more} more` : name);

/** "How we count a sale: text changed" */
export const titleOf = (change: KnowledgeChange): string => `${nameOf(change)}: ${change.how.charAt(0).toLowerCase()}${change.how.slice(1)}`;

/** What undoing will do, without its full stop. */
export function sayWillUndo(change: KnowledgeChangeDetail): string {
  if (change.undoing === "trash") return "The page goes to Trash, and can be restored from there";
  return `The ${inside(change)}’s previous text is restored`;
}

/** What undoing did. */
export const sayUndone = (change: KnowledgeChangeDetail): string =>
  change.undoing === "trash" ? "The page is in Trash, and can be restored from there." : `The ${inside(change)}’s previous text was restored.`;

export const sayInsights = (n: number, [one, many]: [string, string]): string => (n === 1 ? `the insight behind it ${one}` : `the ${n} insights behind it ${many}`);

const REASON: Record<NonNullable<KnowledgeChange["cannot"]>, string> = {
  deleted: "It was deleted since",
  changed_later: "It was changed again since",
  prompt: "The portal cannot undo this one",
  old_catalog: "The portal cannot undo this one",
  read_only: "You only read this page",
};

/** Why it cannot be undone, in a few words for a menu. */
export const sayCannot = (change: KnowledgeChange): string | undefined => change.cannot && REASON[change.cannot];

type Block = NonNullable<KnowledgeChangeDetail["block"]>;
type NameOf = (email: string) => string;

function sayChangedLater({ at, by, change_undone: undone }: Block, nameOfPerson: NameOf): string {
  const when = at ? ` ${sayWhen(new Date(at))}` : "";
  const who = by ? ` by ${nameOfPerson(by)}` : "";
  return `It was changed again${when}${who}. ${undone ? "That was undone since, but only the latest change can be undone." : "Undoing this one would lose that change too."}`;
}

const BLOCK: Record<Block["why"], (block: Block, change: KnowledgeChangeDetail, nameOfPerson: NameOf) => string> = {
  deleted: ({ at }, change) => `The ${change.kind === "page" ? "page" : inside(change)} was deleted, so this change cannot be undone.${at ? ` It was deleted on ${sayDate(new Date(at))}.` : ""}`,
  changed_later: (block, _, nameOfPerson) => sayChangedLater(block, nameOfPerson),
  prompt: ({ prompt }) => `This one cannot be undone by the portal. It also made the prompt “${prompt ?? ""}”, and a prompt is not taken back with it.`,
  old_catalog: () => "This one cannot be undone by the portal. It was written into the catalog that was used before this one.",
  read_only: () => "The page belongs to a project that you only read. Someone who writes in the project can undo this change.",
};

/** Why it cannot be undone, in full. */
export const sayBlock = (change: KnowledgeChangeDetail, nameOfPerson: NameOf): string => (change.block ? BLOCK[change.block.why](change.block, change, nameOfPerson) : "");

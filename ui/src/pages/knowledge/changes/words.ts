import type { ChangeStatus, KnowledgeChange, KnowledgeChangeDetail } from "@/api/portal/hooks/knowledgeChanges";
import { sayDate, sayWhen } from "@/lib/values";
import { TARGETS } from "../parts/targets";

export const STATUS: Record<ChangeStatus, { word: string; help: string }> = {
  in_place: { word: "Current", help: "The change is still in effect" },
  changed_later: { word: "Changed later", help: "The same item was changed again later" },
  deleted: { word: "Deleted", help: "The page or table was deleted" },
  undone: { word: "Undone", help: "The change was undone" },
};

export const kindOf = (change: Pick<KnowledgeChange, "kind">): string => TARGETS[change.kind].word;
const inside = (change: KnowledgeChange) => (change.kind === "instructions" || change.kind === "other" ? "text" : kindOf(change).toLowerCase());

export const nameOf = ({ name, more }: KnowledgeChange): string => (more > 0 ? `${name} and ${more} more` : name);

/** "How we count a sale: text changed" */
export const titleOf = (change: KnowledgeChange): string => `${nameOf(change)}: ${change.how.charAt(0).toLowerCase()}${change.how.slice(1)}`;

/** What undoing will do, without its full stop. */
export function sayWillUndo(change: KnowledgeChangeDetail): string {
  if (change.undoing === "trash") return "The page is moved to Trash and can be restored";
  return `The ${inside(change)}’s previous text is restored`;
}

/** What undoing did. */
export const sayUndone = (change: KnowledgeChangeDetail): string =>
  change.undoing === "trash" ? "The page was moved to Trash and can be restored." : `The ${inside(change)}’s previous text was restored.`;

export const sayInsights = (n: number, [one, many]: [string, string]): string => (n === 1 ? `the related insight ${one}` : `the ${n} related insights ${many}`);

const REASON: Record<NonNullable<KnowledgeChange["cannot"]>, string> = {
  deleted: "The item was deleted",
  changed_later: "The item was changed again later",
  prompt: "This type of change cannot be undone",
  old_catalog: "This type of change cannot be undone",
  read_only: "You have read-only access to this page",
};

/** Why it cannot be undone, in a few words for a menu. */
export const sayCannot = (change: KnowledgeChange): string | undefined => change.cannot && REASON[change.cannot];

type Block = NonNullable<KnowledgeChangeDetail["block"]>;
type NameOf = (email: string) => string;

function sayChangedLater({ at, by, change_undone: undone }: Block, nameOfPerson: NameOf): string {
  const when = at ? ` ${sayWhen(new Date(at))}` : "";
  const who = by ? ` by ${nameOfPerson(by)}` : "";
  return `It was changed again${when}${who}. ${undone ? "That change was undone, but only the latest change can be undone." : "Undoing this change would also undo the later one."}`;
}

const BLOCK: Record<Block["why"], (block: Block, change: KnowledgeChangeDetail, nameOfPerson: NameOf) => string> = {
  deleted: ({ at }, change) => `The ${change.kind === "page" ? "page" : inside(change)} was deleted, so this change cannot be undone.${at ? ` It was deleted on ${sayDate(new Date(at))}.` : ""}`,
  changed_later: (block, _, nameOfPerson) => sayChangedLater(block, nameOfPerson),
  prompt: ({ prompt }) => `This change cannot be undone automatically, because it also created the prompt “${prompt ?? ""}”.`,
  old_catalog: () => "This change cannot be undone automatically, because it was made in the previous catalog.",
  read_only: () => "The page belongs to a project where you have read-only access. A project member with edit access can undo this change.",
};

/** Why it cannot be undone, in full. */
export const sayBlock = (change: KnowledgeChangeDetail, nameOfPerson: NameOf): string => (change.block ? BLOCK[change.block.why](change.block, change, nameOfPerson) : "");

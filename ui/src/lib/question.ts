// The words of a question that is asked before something is done (#3302).

const LONG_NAME = 90;
const TYPED_WHOLE = 40;

const count = (s: string) => [...s].length;

/** A name too long for a title, which the question then shows in a box of its own. */
export const hasOwnBox = (name: string | undefined): name is string => name !== undefined && count(name) > LONG_NAME;

/** How a title names the thing: “Store reports”, or "this collection" when its name would fill the title. */
export const nameInTitle = (name: string, kind: string): string => (hasOwnBox(name) ? `this ${kind}` : `“${name}”`);

/** What is typed before something is gone for good: its name, or one word when the name is long. */
export const wordToType = (name: string): string => (count(name) > TYPED_WHOLE ? "delete" : name);

/** Whether it was typed. Capitals and spaces around it do not matter. */
export const typedRight = (typed: string, name: string): boolean =>
  typed.trim().toLowerCase() === wordToType(name).trim().toLowerCase();

const DOING: Record<string, string> = {
  Archive: "Archiving…",
  Clear: "Clearing…",
  Clone: "Cloning…",
  Create: "Creating…",
  Delete: "Deleting…",
  Move: "Moving…",
  Remove: "Removing…",
  Rename: "Renaming…",
  Repair: "Repairing…",
  Reset: "Resetting…",
  Restore: "Restoring…",
  Revert: "Reverting…",
  Revoke: "Revoking…",
  Save: "Saving…",
};

/** What a button says while it runs: "Delete collection" becomes "Deleting…". */
export const sayDoing = (label: string): string => DOING[label.split(" ")[0]!] ?? "Working…";

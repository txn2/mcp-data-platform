import type { ListedAutomation } from "@/api/automations/types";
import type { Part } from "../routes";

// The parts of the page of one automation. Each has an address.

export type Tab = "flow" | "overview" | "used-by" | "runs" | "handlers" | "submissions" | "code" | "files" | "access";

const NAMES: Record<Tab, string> = {
  flow: "Flow",
  overview: "Overview",
  "used-by": "Used by",
  runs: "Runs",
  handlers: "Handlers",
  submissions: "Submissions",
  code: "Code",
  files: "Files and memory",
  access: "Access",
};

export const CODE_PARTS = ["source", "tests", "flow", "versions", "libraries"] as const satisfies readonly Part[];
export type CodePart = (typeof CODE_PARTS)[number];

export const CODE_NAMES: Record<CodePart, string> = { source: "Source", tests: "Tests", flow: "Functions", versions: "Versions", libraries: "Libraries" };

const isCode = (part: string | undefined): part is CodePart => CODE_PARTS.includes(part as CodePart);

/** What the code is divided in. A library has functions where an automation has the steps of its Flow tab. */
export const codePartsOf = ({ library }: Pick<ListedAutomation, "library">): CodePart[] => CODE_PARTS.filter((p) => library || p !== "flow");

/** The parts there are for this automation and this reader. */
export function tabsOf({ library, form }: Pick<ListedAutomation, "library" | "form">, can: boolean, asked?: string): { id: Tab; label: string }[] {
  const own: [Tab, boolean][] = [
    ["flow", !library],
    ["overview", true],
    ["used-by", library],
    ["runs", !library],
    ["handlers", !library && can],
    // What people sent stays when the form is taken back, and so does the address.
    ["submissions", (form || asked === "submissions") && can && !library],
    ["code", true],
    ["files", !library && can],
    ["access", can],
  ];
  return own.filter(([, shown]) => shown).map(([id]) => ({ id, label: NAMES[id] }));
}

/** The tab an address opens, and the first one for a part that is not there. */
export function tabOf(part: string | undefined, tabs: { id: Tab }[]): Tab {
  const [first] = tabs;
  const own = tabs.find((t) => t.id === part);
  return (own ?? (isCode(part) ? tabs.find((t) => t.id === "code") : undefined) ?? first)!.id;
}

export const codePartOf = (part: string | undefined): CodePart => (isCode(part) ? part : "source");

/** Where a tab is: the first one has the address of the page, and the code opens with its source. */
export const partOf = (tab: Tab, [first]: { id: Tab }[]): Part | undefined => (tab === first?.id ? undefined : tab === "code" ? "source" : tab);

import type { PromptDetail, PromptGroup, PromptRequest, PromptValue, PromptVersionText } from "@/api/prompts/types";
import { mockAgo as ago } from "./access";
import { MOCK_ME as ME } from "./accessPeople";
import { groupViews, valueText } from "./attributeStore";

// Every prompt of the mock portal, with its versions, collections and files.
// All names are made up.

export type MockPrompt = Omit<PromptDetail, "mine" | "library" | "may_change" | "can" | "attributes" | "collection" | "blocked_files"> & { versions: PromptVersionText[]; files: string[] };

const DAVID = "david.park@example.com";
const MARCUS = "marcus.johnson@example.com";
const LISA = "lisa.chang@example.com";
/** She cannot sign in any more. */
const GONE = "emily.watson@example.com";

const value = (name: string, description = "", required = true): PromptValue => ({ name, description, required });
const slug = (name: string) => name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");

const collections = (): PromptGroup[] => [
  { id: "pcol-001", name: "Weekly reporting", description: "What we ask for every Monday.", created_by: ME, prompt_count: 0, base_version: "1" },
  { id: "pcol-002", name: "Stores", description: "Opening, closing and running a store.", created_by: LISA, prompt_count: 0, base_version: "1" },
  { id: "pcol-003", name: "Customers", description: "", created_by: DAVID, prompt_count: 0, base_version: "1" },
  { id: "pcol-004", name: "Sales by city", description: "One prompt for each city. They all ask for the same numbers.", created_by: MARCUS, prompt_count: 0, base_version: "1" },
];

const VERSION = (p: MockPrompt): PromptVersionText => ({ version: 1, state: "in_use", author: p.owner || MARCUS, created_at: p.updated_at, readable: true, content: p.content, arguments: p.arguments });

function prompt(id: string, display_name: string, more: Partial<MockPrompt> = {}): MockPrompt {
  const p: MockPrompt = {
    id, name: slug(display_name).slice(0, 128), display_name, description: "", scope: "personal", personas: [], owner: ME, status: "draft", enabled: true, system: false, category: "", tags: [],
    arguments: [], runs: 0, projects: [], created_at: ago(120), updated_at: ago(30), base_version: "1", content: "", version: 1, automations: [], versions: [], files: [], ...more,
  };
  if (p.versions.length === 0) p.versions = [VERSION(p)];
  p.version = p.versions.find((v) => v.state === "in_use")?.version ?? 1;
  return p;
}

const library = (id: string, name: string, more: Partial<MockPrompt>) => prompt(id, name, { scope: "global", status: "approved", owner: DAVID, ...more });
const waits = (more: Partial<PromptRequest>): PromptRequest => ({ kind: "everyone", asked_by: ME, asked_at: ago(2), ...more });

const WEEKLY = `# Weekly sales summary

Sum up the sales of the week that ended on **{{week_ending}}** for the district {{district}}.

## What to look at

1. Sales against the same week of last year
2. The three stores with the largest change, up or down
3. Products that sold out

Use the table \`sales.daily_store_sales\`. Compare with {{compare_with}} if it is given.

## How to write it

- Start with one sentence that a busy person can read alone.
- Then at most five points. Each has a number and what it means.
- End with one question for the stores that you would ask yourself.

Do not use the words "synergy" or "leverage". Round amounts to whole dollars. If a number is missing, say so and do not guess it.

## What the numbers mean

Sales are after returns. A return counts in the week it was brought back, not in the week it was sold. Stores that were closed for a day or more are listed at the end, with the days, and are left out of the comparison.

The district is the one in the list of stores on the last day of the week. A store that moved to another district is counted in the new one, for the whole week.

## Example

> Sales in District 4 were $1.24 million, 6% more than last year. Most of it comes from Riverside, where the new entrance opened.
`;

const VISIT = "Read the last four weeks of the store {{store}} and make ten questions for a visit. Start with what changed the most.\n\nThe store manager reads them too, so be friendly.";

function crafted(): MockPrompt[] {
  const first: PromptVersionText = { version: 1, state: "earlier", author: ME, created_at: ago(90), readable: true, content: WEEKLY.split("## What the numbers mean")[0]!.replace("at most five points", "a few points"), arguments: [value("week_ending", "The Sunday it ends on")] };
  const second: PromptVersionText = { version: 2, state: "earlier", author: DAVID, created_at: ago(40), note: "Says what counts as a return", readable: true, content: WEEKLY.replace("Round amounts to whole dollars. ", ""), arguments: [value("week_ending", "The Sunday it ends on"), value("district", "A number, such as 4")] };
  return [
    prompt("prompt-010", "Weekly sales summary", {
      description: "Sums up the sales of last week for one district and names what stands out.", collection_id: "pcol-001", category: "reporting", tags: ["weekly", "sales"], runs: 42, last_run_at: ago(0.08), updated_at: ago(6), content: WEEKLY,
      arguments: [value("week_ending", "The Sunday it ends on, such as December 20"), value("district", "A number, such as 4"), value("compare_with", "Another week to compare with", false)],
      versions: [{ version: 3, state: "in_use", author: ME, created_at: ago(6), note: "Rounds amounts", readable: true, content: WEEKLY, arguments: [value("week_ending", "The Sunday it ends on, such as December 20"), value("district", "A number, such as 4"), value("compare_with", "Another week to compare with", false)] }, second, first],
      files: ["res-001", "res-deleted"], shared_with: [DAVID, LISA], projects: [{ id: "prj_report", name: "Weekly report" }],
      automations: [{ id: "script-001", name: "nightly-revenue-sync", schedules: [{ cron: "0 7 * * 1", timezone: "America/Los_Angeles", text: "Every Monday at 7:00 AM, Los Angeles time" }] }],
    }),
    prompt("prompt-011", "Questions for a store visit", { description: "Makes ten questions from the numbers of a store.", collection_id: "pcol-002", runs: 6, last_run_at: ago(3), updated_at: ago(2), content: VISIT, arguments: [value("store", "Its name or number")], refusal: { by: MARCUS, at: ago(1), reason: "Name the table it reads, then ask again." } }),
    prompt("prompt-012", "Compare two weeks", { description: "Shows what changed between two weeks, as a table.", collection_id: "pcol-001", tags: ["weekly"], runs: 18, last_run_at: ago(1), updated_at: ago(14), content: "Compare the sales of the week of {{first_week}} with the week of {{second_week}}. Show a table with one row for each district.", arguments: [value("first_week", "Its Monday"), value("second_week", "Its Monday")], request: waits({ kind: "personas", personas: ["store-manager"], message: "Every store manager asks me for this on Monday." }) }),
    prompt("prompt-013", "Answer a complaint", { description: "Writes a friendly answer and checks the returns policy.", collection_id: "pcol-003", runs: 3, last_run_at: ago(100), content: "Write an answer to this complaint: {{complaint}}\n\nCheck the returns policy first. Do not promise a date.", arguments: [value("complaint", "Paste the message of the customer")] }),
    prompt("prompt-014", "Shift plan for a holiday", { description: "Suggests a shift plan from last year.", created_at: ago(140), content: "Suggest a shift plan for a holiday from the plan of last year." }),
    prompt("prompt-015", "Notes to tasks", { created_at: ago(1), updated_at: ago(1), content: "Turn my notes into a list of tasks. Give each one a person and a day." }),
    prompt("prompt-016", "Old price check", { description: "Compares prices with the old list.", status: "deprecated", runs: 11, last_run_at: ago(90), content: "Compare our prices with the old price list." }),
    prompt("prompt-017", "Stock that runs out", { description: "Lists products that will be sold out within a week.", collection_id: "pcol-002", owner: LISA, shared_by: LISA, shared_at: ago(12), runs: 9, last_run_at: ago(0.5), content: "List the products of {{store}} that will be sold out within a week.", arguments: [value("store", "Its name or number")], files: ["res-restricted"] }),
    prompt("prompt-018", "Returns by reason, first version", { description: "Groups returns by reason.", status: "superseded", owner: DAVID, shared_by: DAVID, shared_at: ago(210), runs: 2, last_run_at: ago(200), content: "Group the returns of last month by reason.", replacement: { id: "prompt-024", name: "returns-policy-in-plain-words", display_name: "Returns policy in plain words" } }),
    library("prompt-003", "Monthly report for a district", {
      description: "Sales, returns and staff hours of one district for one month, with charts.", collection_id: "pcol-001", category: "reporting", tags: ["monthly", "sales"], runs: 310, last_run_at: ago(0.03), updated_at: ago(20), files: ["res-restricted"],
      content: "Write the report of {{month}} for the district {{district}}: sales, returns and staff hours, with one chart for each.", arguments: [value("district", "A number, such as 4"), value("month", "Such as November 2026")],
      waiting: { version: 5, author: LISA, created_at: ago(1), note: "Names the five stores with the most returns", content: "Write the report of {{month}} for the district {{district}}: sales, returns and staff hours, with one chart for each. Name the five stores with the most returns.", arguments: [value("district", "A number, such as 4"), value("month", "Such as November 2026")] },
      request: waits({ kind: "text", asked_by: LISA, asked_at: ago(1), version: 5 }),
      versions: [
        { version: 5, state: "waiting", author: LISA, created_at: ago(1), note: "Names the five stores with the most returns", readable: false, content: "", arguments: [] },
        { version: 4, state: "in_use", author: DAVID, created_at: ago(20), approved_by: MARCUS, approved_at: ago(19), note: "Adds staff hours", readable: true, content: "Write the report of {{month}} for the district {{district}}: sales, returns and staff hours, with one chart for each.", arguments: [value("district", "A number, such as 4"), value("month", "Such as November 2026")] },
        { version: 3, state: "refused", author: LISA, created_at: ago(30), refused_by: MARCUS, refused_at: ago(29), refusal: "The charts are missing.", readable: true, content: "Write the report of {{month}} for the district {{district}}: sales and returns.", arguments: [value("district", "A number, such as 4"), value("month")] },
        { version: 2, state: "earlier", author: DAVID, created_at: ago(60), approved_by: MARCUS, approved_at: ago(59), readable: true, content: "Write the report of this month for {{district}}: sales and returns, with a chart.", arguments: [value("district")] },
        { version: 1, state: "earlier", author: DAVID, created_at: ago(100), readable: true, content: "Write the monthly report for {{district}}.", arguments: [value("district")] },
      ],
    }),
    library("prompt-006", "Morning numbers", { description: "The sales of yesterday in five lines.", owner: ME, collection_id: "pcol-001", tags: ["sales"], runs: 205, last_run_at: ago(0.02), content: "Give me the sales of yesterday for {{store}} in five lines.", arguments: [value("store")] }),
    library("prompt-001", "Explain what the portal can do", { name: "refund-triage", description: "Says what your assistant can do with the portal, with examples.", owner: "", system: true, runs: 19, last_run_at: ago(0.3), content: "Say what you can do with this portal. Give three examples from the tools that you have." }),
    library("prompt-020", "Checklist for opening a store", { description: "Makes the checklist for the last four weeks before the opening.", scope: "persona", personas: ["store-manager"], owner: LISA, collection_id: "pcol-002", runs: 64, last_run_at: ago(0.6), content: "Make the checklist for a store that opens on {{opening_day}}. Cover the last four weeks.", arguments: [value("opening_day", "The first day it is open")] }),
    library("brand-voice", "Explain a table", { description: "Says what a table holds, who looks after it and how fresh it is.", owner: MARCUS, runs: 128, last_run_at: ago(0.01), content: "Explain the table {{table}}: what it holds, who looks after it and how fresh it is.", arguments: [value("table", "Its full name")] }),
    library("prompt-022", "Closing a store", { description: "All steps for closing a store for good.", scope: "persona", personas: ["store-manager"], owner: LISA, collection_id: "pcol-002", created_at: ago(80), content: "List all steps for closing a store for good." }),
    library("prompt-024", "Returns policy in plain words", { description: "Answers questions about returns from the policy.", collection_id: "pcol-003", tags: ["returns"], runs: 87, last_run_at: ago(0.2), content: "Answer questions about returns. Use only the policy." }),
    library("prompt-025", "Thank a loyal customer", { description: "Writes a short letter in our tone.", collection_id: "pcol-003", runs: 12, last_run_at: ago(75), content: "Write a short letter to {{customer}}, in our tone.", arguments: [value("customer")] }),
    library("prompt-026", "Plan a sale", { description: "Goes from the goal to the list of products, step by step.", owner: GONE, owner_left: true, tags: ["sales"], runs: 33, last_run_at: ago(2), content: "Plan a sale with this goal: {{goal}}. Go step by step.", arguments: [value("goal")] }),
    library("prompt-027", "Summary for a new colleague", { description: "What someone needs to know in the first week.", scope: "persona", personas: ["inventory-analyst"], owner: MARCUS, runs: 5, last_run_at: ago(6), content: "Sum up what a new colleague needs to know in the first week." }),
    // Only administrators see the rest.
    prompt("prompt-030", "Questions for a new supplier", { description: "Ten questions before the first order.", owner: DAVID, content: "Ask {{supplier}} ten questions before the first order.", arguments: [value("supplier")], request: waits({ asked_by: DAVID, asked_at: ago(5), message: "Buying uses it every week." }), files: ["res-003"] }),
    prompt("prompt-031", "Plan a sale", { description: "A shorter one, for a weekend.", owner: LISA, content: "Plan a sale for one weekend.", request: waits({ asked_by: LISA, asked_at: ago(9), name_taken: true }) }),
    prompt("prompt-032", "Delivery times by region", { description: "How long orders take, by region.", owner: GONE, owner_left: true, runs: 14, last_run_at: ago(20), content: "Show how long orders take, by region." }),
    library("prompt-033", "Old holiday calendar", { description: "Replaced by the calendar on the web.", owner: MARCUS, enabled: false, content: "Show the holidays of this year." }),
    prompt("prompt-034", `Summary of all open orders, late deliveries and returns of the last thirty days for every region, warehouse and supplier that we work with`, { owner: MARCUS, description: "Everything that is open, late or came back, in one long table with a line for each region, each warehouse and each supplier, and with the names of the people who look after them.", content: "Sum up all open orders." }),
  ];
}

const CITIES = ["Albany", "Austin", "Boise", "Boston", "Buffalo", "Chicago", "Dallas", "Denver", "Detroit", "El Paso", "Eugene", "Fresno", "Hartford", "Houston", "Kansas City", "Las Vegas", "Little Rock", "Madison", "Memphis", "Miami", "Mobile", "Nashville", "Newark", "Oakland", "Omaha", "Orlando", "Phoenix", "Portland", "Raleigh", "Reno", "Richmond", "Sacramento", "Salem", "San Diego", "Savannah", "Seattle", "Spokane", "Tampa", "Tucson", "Tulsa", "Wichita"];
const cities = (): MockPrompt[] => CITIES.map((city, i) =>
  library(`prompt-city-${i + 1}`, `Sales of ${city}`, { description: `What was sold in ${city} in one week.`, owner: [DAVID, LISA, MARCUS][i % 3]!, collection_id: "pcol-004", runs: i % 5 ? i * 7 : 0, last_run_at: i % 5 ? ago(i * 2 + 1) : undefined, content: `Show the sales of ${city} in the week of {{week}}.`, arguments: [value("week", "Its Monday")] }));

const start = () => ({ prompts: [...crafted(), ...cities()], collections: collections() });
export const mockPromptStore = start();
export const mockResetPrompts = () => void Object.assign(mockPromptStore, start());

/** Files of prompts that the reader cannot open. */
export const MOCK_CLOSED_FILES = new Set(["res-restricted"]);

export const mockIsAdmin = () => globalThis.localStorage?.getItem("mock-persona") !== "analyst";
export const mockInLibrary = (p: MockPrompt) => p.scope !== "personal" && p.enabled;
export const mockIsMine = (p: MockPrompt) => p.owner === ME || Boolean(p.shared_by);
const isOwner = (p: MockPrompt) => p.owner === ME;

const attributesOf = (id: string) =>
  groupViews("prompt", id).flatMap((g) => g.attributes.map((a) => ({ filter: `attr.${g.key}.${a.key}`, label: a.label, values: a.values.map((v) => v.text ?? (v.id && valueText(v.id)) ?? "") }))).filter((a) => a.values.length > 0);

/** One prompt as its page gets it. */
export function mockPromptDetail(p: MockPrompt): PromptDetail {
  const { versions: _versions, files, ...rest } = p;
  const admin = mockIsAdmin();
  const lib = mockInLibrary(p);
  const change = !p.system && (lib ? admin : isOwner(p) || admin);
  const waiting = p.waiting && (admin ? p.waiting : { version: p.waiting.version, author: p.waiting.author, created_at: p.waiting.created_at });
  return {
    ...rest, waiting, refusal: admin || isOwner(p) ? p.refusal : undefined, mine: isOwner(p), library: lib, may_change: change, attributes: attributesOf(p.id), collection: mockPromptStore.collections.find((c) => c.id === p.collection_id)?.name,
    blocked_files: files.includes("res-003") ? ["My notes about sales.md"] : [],
    can: { edit: change, share: isOwner(p) && !lib, offer: isOwner(p) && !lib && !p.request, take_back: isOwner(p) && p.request !== undefined, decide: admin && p.request !== undefined, history: isOwner(p) || lib || admin },
  };
}

let next = 100;
/** Adds a prompt, as the page to make one does. */
export function mockAddPrompt(fields: Partial<MockPrompt>): MockPrompt {
  const made = prompt(`prompt-${++next}`, fields.display_name ?? "", { created_at: ago(0), updated_at: ago(0), ...fields });
  mockPromptStore.prompts.unshift(made);
  return made;
}

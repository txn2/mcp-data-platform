import type { Asked, BenefitKind, PostPage, PostReport, PostStatus, Release } from "@/api/admin/hooks/platformFeedback";

// What agents reported on the demo platform (#3498 to #3501): the posts, the
// reports counted on each, and how often agents of each persona were asked.

export type MockPost = Omit<PostPage, "place"> & { reports: Omit<PostReport, "persona_title">[] };

const HOUR = 60;
const DAY = 24 * HOUR;
const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

const PERSONAS = ["inventory-analyst", "finance-executive", "data-engineer", "store-manager"];
const EVENTS = ["evt-001", "evt-002", "evt-003", "evt-004", "evt-005", "evt-006", "evt-007", "evt-008"];

interface Seed {
  texts: [first: string, second: string, third: string];
  tool?: string;
  status?: PostStatus;
  reports: number;
  /** Minutes since the last report, and days between two. */
  last: number;
  gap: number;
  benefit?: BenefitKind;
  release?: string;
  reason?: string;
  told?: "failed" | "gone" | "waiting" | "none";
  personas?: number;
}

const WORD = "warehouse_exports_2026_11_regional_revenue_reconciliation_final_".repeat(2).slice(0, 120);
const LONG = "Compare the totals in a quarterly revenue workbook with the same totals in the warehouse, because the person asked which of its 14 sheets disagree and by how much for each region, and expects to see the query behind every figure. ";

const BLOCKED: Seed[] = [
  { texts: ["Export the sales of all 212 stores for one year to a spreadsheet", "The export stopped at 100,000 rows. The answer names no way to get the rest.", "Let an export continue where it stopped, or write one file for each month."], tool: "trino_export", reports: 14, last: 95, gap: 1.2 },
  { texts: ["Read the stock of one store from the supplier’s service", "The operation getStock is not allowed for the persona Inventory Analyst. The answer does not say who can allow it.", "Name the person or the page where the operation can be allowed."], tool: "api_invoke_endpoint", reports: 9, last: 300, gap: 2.1 },
  { texts: ["Replace one picture in a dashboard", "There is no way to change a single file of an asset. The whole asset had to be sent again, and it is 6 MB.", ""], tool: "manage_asset", status: "planned", reports: 7, last: 1500, gap: 3 },
  { texts: ["Send the weekly report on the first Monday of each month", "The schedule accepts “every Monday” but not “the first Monday of a month”.", "Accept schedules such as “first Monday”."], tool: "manage_script", reports: 5, last: 2900, gap: 4, told: "failed" },
  { texts: [LONG.repeat(2).slice(0, 500), LONG.repeat(9).slice(0, 2000), `A sheet parameter, by name or by number, and a page of cells from ${WORD}.`], tool: "manage_table", reports: 4, last: 3300, gap: 3, told: "gone" },
  { texts: ["Find out which columns of the table orders hold personal data", "The table has no description, and the answer does not say that one is missing.", ""], tool: "trino_describe_table", reports: 3, last: 4200, gap: 6 },
  { texts: [`Read ${WORD} one row group at a time`, `s3_object returns all of ${WORD} or nothing past the size limit`, ""], tool: "s3_object", reports: 2, last: 7100, gap: 5, told: "waiting" },
  { texts: ["Look at a picture that a colleague attached to a comment", "The picture is listed, but no tool returns it.", ""], reports: 1, last: 9000, gap: 1, told: "none" },
  { texts: ["Upload a price list of 80 MB", "Files over 50 MB are refused.", ""], tool: "manage_resource", status: "declined", reports: 4, last: 12_000, gap: 5, reason: "Files over 50 MB belong in the file storage. Ask an administrator for a connection to the folder." },
  { texts: ["Cancel a query that was started by mistake", "No tool stops a running query.", ""], status: "done", reports: 6, last: 16_000, gap: 4, release: "v1.196.0" },
  // Enough of them for a second page.
  ...Array.from({ length: 60 }, (_, i): Seed => ({ texts: [`Schedule report ${i + 1} for a person in another time zone`, "A schedule runs in the time zone of the portal.", ""], tool: i === 59 ? "notify" : "manage_script", status: "done", reports: 1 + (i % 3), last: (20 + i) * DAY, gap: 2, release: "v1.190.0", told: "none" })),
];

const IMPROVEMENTS: Seed[] = [
  { texts: ["To change one word in each of 12 dashboards, I read each one and saved it again: 24 calls.", "An action of manage_asset that replaces a text in several assets at once.", "2 calls instead of 24, and no asset has to be sent through the conversation."], tool: "manage_asset", reports: 11, last: 210, gap: 1.6, benefit: "fewer_calls" },
  { texts: ["The list of tables comes back in pages of 50. I read nine pages to find one table.", "Let trino_browse search by a part of the name.", "1 call instead of 9."], tool: "trino_browse", reports: 8, last: 700, gap: 2.4, benefit: "fewer_calls" },
  { texts: ["Nobody can be told when a number passes a limit, unless an automation runs every few minutes.", "A condition on a query that sends a message when it becomes true.", "People hear of a problem at once, without an automation that runs 288 times a day."], status: "planned", reports: 6, last: 2600, gap: 3, benefit: "possible" },
  { texts: ["Each answer of the supplier’s service has 40 fields, and I needed two.", "Let api_invoke_endpoint return only the fields that are asked for.", "About 3,000 tokens less for each call."], tool: "api_invoke_endpoint", reports: 4, last: 4000, gap: 5, benefit: "fewer_tokens" },
  { texts: ["After saving an asset, I have to add it to the collection in a second call.", "A parameter “collection” in save_asset.", "One step instead of two."], tool: "save_asset", reports: 2, last: 6400, gap: 8, benefit: "fewer_steps" },
  { texts: ["I wrote the same introduction for the third report.", "A place for texts that are used again.", "Reports begin the same way."], status: "declined", reports: 2, last: 15_000, gap: 9, reason: "Prompts do this already. Save the introduction as a prompt." },
  { texts: ["Checking a script needs a run of the whole script.", "A way to check a script without running it.", "A mistake shows after 1 second instead of 4 minutes."], tool: "manage_script", status: "done", reports: 5, last: 18_000, gap: 4, benefit: "fewer_steps", release: "v1.194.0" },
];

function toldOf({ told }: Seed, at: string): Pick<MockPost, "channels" | "people" | "delivery"> {
  if (told === "none") return { channels: [], people: [], delivery: "none" };
  const main = { channel: "platform-team", kind: "slack", at };
  const people = [{ person: "marcus.johnson@example.com", status: "sent" as const, tries: 1, at }, { person: "sarah.chen@example.com", status: "inbox" as const, tries: 0, at }];
  if (told === "failed") return { channels: [{ ...main, status: "failed", tries: 5, error: "Slack answered: channel_not_found", can_resend: true }, { channel: "operations", kind: "email", status: "sent", tries: 1, at }], people: [], delivery: "failed" };
  if (told === "gone") return { channels: [{ channel: "old-alerts", status: "failed", tries: 5, error: `The service answered 410 Gone. ${LONG}`, at }], people: [], delivery: "failed" };
  if (told === "waiting") return { channels: [{ ...main, status: "waiting", tries: 1 }], people: [], delivery: "waiting" };
  return { channels: [{ ...main, status: "sent", tries: 1 }], people, delivery: "sent" };
}

function postOf(kind: MockPost["kind"], seed: Seed, i: number): MockPost {
  const { texts: [first, second, third], status = "open", tool = "", reports: count, last, gap } = seed;
  const reports = Array.from({ length: count }, (_, j): MockPost["reports"][number] => ({
    persona: PERSONAS[(i + j * j) % PERSONAS.length]!,
    calls: Array.from({ length: (i + j) % 6 }, (__, z) => `mcp:call:${EVENTS[(i + j + z) % EVENTS.length]}`),
    reported_at: ago(last + j * gap * DAY),
  }));
  const names = [...new Set(reports.map((r) => r.persona))];
  const at = reports[reports.length - 1]!.reported_at;
  const decided = status !== "open";
  return {
    id: `pfb_${kind}_${i + 1}`, kind, tool, status, reports,
    trying_to: kind === "blocked" ? first : "", blocked_by: kind === "blocked" ? second : "", suggestion: kind === "blocked" ? third : "",
    observed: kind === "blocked" ? "" : first, proposal: kind === "blocked" ? "" : second, benefit: kind === "blocked" ? "" : third, benefit_kind: seed.benefit ?? "",
    status_release: seed.release, status_reason: seed.reason, status_changed_by: decided ? "marcus.johnson@example.com" : undefined, status_changed_at: decided ? ago(Math.max(60, last - 60)) : undefined,
    report_count: count, personas: names.length, sessions: Math.max(1, count - 1), persona_names: names,
    created_at: at, last_reported_at: ago(last), has_channels: true, ...toldOf(seed, at),
  };
}

export const mockPosts = [...BLOCKED.map((s, i) => postOf("blocked", s, i)), ...IMPROVEMENTS.map((s, i) => postOf("improvement", s, i))];

export const mockReleases = (): Release[] => [
  { version: "v1.200.0", current: true, since: ago(2 * DAY) },
  { version: "v1.198.0", since: ago(9 * DAY) },
  { version: "v1.196.0" }, { version: "v1.194.0" }, { version: "v1.190.0" },
];

export const mockReasons = [
  { reason: "closed", name: "The same thing is already shipped or declined", count: 2 },
  { reason: "secret", name: "It held a password or a key, or could not be checked", count: 1 },
  { reason: "limit", name: "The limit of reports was reached", count: 1 },
];

const ASKED: [persona: string, title: string, refusal: number, missing: number, gate: number, pattern: number, reports: number][] = [
  ["inventory-analyst", "Inventory Analyst", 14, 6, 0, 11, 10], ["data-engineer", "Data Engineer", 8, 3, 5, 6, 7], ["finance-executive", "Finance Executive", 5, 2, 0, 3, 12],
  ["store-manager+regional-director", "Store Manager, Regional Director", 2, 0, 0, 0, 4], ["admin", "Administrator", 0, 0, 0, 0, 2], ["", "Unknown", 1, 0, 0, 0, 0],
];

/** How often agents of each persona were asked in so many days, and how much they reported. */
export function mockAsked(days: number): Omit<Asked, "id">[] {
  const scale = { 7: 1, 30: 3.9, 90: 10.6 }[days] ?? 1;
  const n = (x: number) => Math.round(x * scale);
  return ASKED.map(([persona, title, ...counts]) => {
    const [refusal, missing, gate, pattern, reports] = counts.map(n) as [number, number, number, number, number];
    const all = refusal + missing + gate + pattern;
    return { persona, title, refusal, missing, gate, pattern, all, reports, per_100: all ? Math.round((reports / all) * 100) : undefined };
  });
}

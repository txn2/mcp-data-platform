import { MOCKUPS } from "../isMockups";
import type { ApprovalRequest, RecentCall } from "@/api/portal/hooks/approvals";
import type { RequestFacts, RequestPage, RequestType, RequestTypeWords } from "@/api/portal/hooks/requests";
import { mockFileRequests } from "./fileVersions";
import { mockPlanRequests } from "./plans";

// The approvals of the demo: one or more of each of the 13 types, waiting and
// ended, with what stands around each. Times count from now.

const HOUR = 3_600_000;
export const ago = (hours: number) => new Date(Date.now() - hours * HOUR).toISOString();
const ahead = (hours: number) => ago(-hours);

const ME = "sarah.chen@example.com";

export const requestTypes: RequestTypeWords[] = [
  { type: "application_release", label: "Application releases", means: "A new version of an application" },
  { type: "application_identity", label: "Application sign-in", means: "A change of the sign-in service of an application" },
  { type: "plan", label: "Automation runs", means: "API calls an automation is about to make" },
  { type: "call", label: "Calls", means: "A call to a connection that needs approval" },
  { type: "file", label: "File versions", means: "A new version of a file used by an automation" },
  { type: "rename", label: "New names", means: "A new name for an application or automation" },
  { type: "form", label: "Public forms", means: "A form available without sign-in" },
  { type: "site_public", label: "Public sites", means: "A site available without sign-in" },
  { type: "handler_version", label: "Scripts that check calls", means: "A new version of a script that checks every call" },
  { type: "site_folder", label: "Site folders", means: "A change of the Resources folder a site uses" },
  { type: "site_redirect", label: "Site redirects", means: "Redirect of site visitors to another website" },
  { type: "site_release", label: "Site releases", means: "A new version of a site" },
  { type: "site_application", label: "Sites for an application", means: "Access to a site for everyone who signs in to an application" },
];

/** A request with everything its page shows. The older routes read `request`. */
export type MockRequest = Omit<RequestPage, "queue" | "can_decide" | "can_withdraw">;

const SUBJECT: Record<RequestType, Pick<ApprovalRequest, "subject_kind" | "purpose" | "kind">> = {
  call: { subject_kind: "call", purpose: "call_allowance", kind: "call" },
  plan: { subject_kind: "plan", purpose: "plan_send", kind: "plan" },
  file: { subject_kind: "file_version", purpose: "file_read", kind: "file" },
  handler_version: { subject_kind: "script_version", purpose: "call_handler", kind: "handler_version" },
  form: { subject_kind: "script_version", purpose: "form_public", kind: "form" },
  site_release: { subject_kind: "site_release", purpose: "site_promote", kind: "site" },
  site_public: { subject_kind: "site_environment", purpose: "site_public", kind: "site" },
  site_redirect: { subject_kind: "site_environment", purpose: "site_redirect", kind: "site" },
  site_folder: { subject_kind: "site_environment", purpose: "site_folder", kind: "site" },
  site_application: { subject_kind: "site_environment", purpose: "site_application", kind: "site" },
  application_identity: { subject_kind: "application_environment", purpose: "application_identity", kind: "application" },
  application_release: { subject_kind: "application_environment", purpose: "application_release", kind: "application" },
  rename: { subject_kind: "application", purpose: "application_rename", kind: "application" },
};

/** What a yes allows the person who asked to do later, by themselves. */
const LATER: Partial<Record<RequestType, [does: string, where: string]>> = {
  site_release: ["publish this release", "the page of the site"],
  site_public: ["make it public", "the page of the site"],
  site_redirect: ["turn on the redirect", "the page of the site"],
  site_folder: ["change the folder", "the page of the site"],
  site_application: ["give these users access", "the page of the site"],
  application_identity: ["change the sign-in service", "the page of the application"],
  application_release: ["make this release", "the page of the application"],
  rename: ["change the name", "the page of the application"],
};

interface Made {
  hours: number;
  by: string;
  asks: string;
  yes: string[];
  no: string;
  warning?: string;
  /** Why it can only be declined. */
  blocked?: string;
  reason?: string;
  agent?: boolean;
  /** Hours until it ends. */
  ends?: number;
  facts?: Partial<RequestFacts>;
  request?: Partial<ApprovalRequest>;
}

const plain = { script_id: "", version: 0, source_sha256: "", changes: { approved_version: 0, added: 0, removed: 0 }, self_approved: false } as const;

const sayWho = (email: string) => email.split("@")[0]!.split(".").map((w) => w[0]!.toUpperCase() + w.slice(1)).join(" ");

function make(id: string, type: RequestType, m: Made): MockRequest {
  const later = LATER[type];
  const whose = `${sayWho(m.by)}${m.agent ? "’s assistant" : ""}`;
  const approve = later ? [`This allows ${whose} to ${later[0]}, once. It is not done automatically.`, ...m.yes] : m.yes;
  const created_at = ago(m.hours);
  const expires_at = ahead(m.ends ?? 168 - m.hours);
  return {
    id, type, asks: m.asks, reason: m.reason, status: "pending", requested_by: m.by, by_agent: m.agent, created_at, expires_at,
    facts: { now: {}, done: false, ...m.facts },
    words: { approve, warning: m.warning, decline: m.no, blocked: m.blocked },
    // One file is not shared with the reader.
    can_open: id !== "apr_file_closed",
    request: { ...SUBJECT[type], ...plain, ...m.request, id, requester_email: m.by, reason: m.reason, status: "pending", created_at, expires_at },
  };
}

const callRequest = (over: Partial<ApprovalRequest>): Partial<ApprovalRequest> => ({ tool: "api_invoke_endpoint", approvers: [ME, "marcus.johnson@example.com"], ...over });
const SENT = "The effect of a call cannot be undone.";
const plans = mockPlanRequests.filter((r) => r.status === "pending");
const files = mockFileRequests.filter((r) => r.status === "pending");

const waiting = (): MockRequest[] => [
  make("apr_release_store", "site_release", {
    hours: 2, by: "marcus.johnson@example.com", ends: 1, agent: true,
    asks: "Put release 41 of “marketing” on production",
    reason: "The spring opening hours go live tomorrow at eight. The stores were told that customers find them on the site from then on, and the old hours are wrong for nine of the twelve stores.\n\nI checked every page on staging with Emily.",
    yes: ["Release 41 will be shown to visitors of example.com and www.example.com instead of release 39. You can roll back to release 39."],
    no: "Visitors continue to see release 39.",
    facts: { now: { version: 39, since: ago(24 * 9), by: "jennifer.martinez@example.com", hosts: ["example.com", "www.example.com"] } },
    request: { site_name: "marketing", site_id: "marketing", target: "prod", version: 41 } as Partial<ApprovalRequest>,
  }),
  make("apr_call_subscribers", "call", {
    hours: 0.6, by: "jennifer.martinez@example.com", agent: true, ends: 20,
    asks: "Allow 5 more “addSubscribers” calls on billing-api",
    reason: "Weekly newsletter import for the send on Monday.",
    yes: ["Jennifer Martinez can make up to 5 calls of this kind until the time you choose.", "After that, the script “subscriber-rate-limit” will block these calls again."],
    no: "Blocked call stays stopped.", warning: SENT,
    request: callRequest({
      connection: "billing-api", operation: "addSubscribers", calls_asked: 5,
      rendering: "POST /lists/newsletter-weekly/subscribers     5 items\nheaders  X-Api-Key: {{secret:billing-key}}\nbody     { \"subscribers\": [ { \"email\": \"a@example.com\" }, … 4 more ] }",
      handlers: [{ id: "ch_ratelimit", script: "subscriber-rate-limit", summary: "5 subscribers in one call; the limit is 3 per hour, 0 used." }],
    }),
  }),
  make("apr_call_gone", "call", {
    hours: 30, by: "marcus.johnson@example.com", ends: 138, blocked: "The connection has been deleted.",
    asks: "Allow 1 more “archiveOrders” call on old-shop", reason: "The orders of 2023 are not needed there any more.",
    yes: [], no: "Blocked call stays stopped.",
    request: callRequest({ connection: "old-shop", operation: "archiveOrders", calls_asked: 1, rendering: "POST /orders/archive     1 item", handlers: [{ id: "ch_writes", script: "ask-before-writing", summary: "Every change in the shop is asked for." }] }),
  }),
  make("apr_call_one", "call", {
    hours: 5, by: "priya.patel@example.com", ends: 160,
    asks: "Allow 1 more “deleteCustomer” call on crm",
    yes: ["Priya Patel can make this call once until the time you choose.", "After that the script “no-deletes” will block these calls again."],
    no: "Blocked call stays stopped.", warning: SENT,
    request: callRequest({ connection: "crm", operation: "deleteCustomer", calls_asked: 1, approvers: [], rendering: "DELETE /customers/4711     1 item", handlers: [{ id: "ch_nodel", script: "no-deletes", summary: "A customer would be deleted." }] }),
  }),
  ...plans.map((r, i) => make(r.id, "plan", {
    hours: MOCKUPS && r.id === "apr_plan_rerun" ? 124 : 7 + i * 5, by: ["david.park@example.com", "emily.watson@example.com", "rachel.thompson@example.com"][i % 3]!, ends: 60 + i * 20,
    asks: `Let “${r.script_name}” make ${r.plan!.calls} calls`,
    yes: r.plan!.mode === "exact"
      ? [`The automation makes exactly these ${r.plan!.calls} calls, in this order. It starts at once.`, "The calls cannot be changed after approval."]
      : [`The automation runs again, and may make up to ${r.plan!.max_calls} calls with ${r.plan!.max_items?.toLocaleString("en-US")} items.`, "If it needs more, it stops and requests approval again."],
    no: "The run stops and no calls are made.", warning: "Calls cannot be undone after they are made.",
    facts: { run: { id: r.run_id!, at: ago(7 + i * 5), status: "waiting" } },
    request: { ...r, approvers: ["marcus.johnson@example.com"] },
  })),
  ...files.map((r, i) => make(r.id, "file", {
    hours: 20 + i * 9, by: "sam.ortiz@example.com", ends: 90,
    asks: `Use version ${r.version} of ${r.file!.name}`,
    yes: [`“${r.file!.needed_by[0]!.script}” can read version ${r.version}. 2 runs that wait for it go on at once.`, "Approval covers this version only. The next version needs a new approval."],
    no: `Version ${r.version} is not used. 2 runs that wait for it stop.`,
    request: { ...r, approvers: i === 0 ? [ME] : [], file: { ...r.file!, saved_at: ago(21 + i * 9), saved_by: "lisa.chang@example.com" } },
  })),
  make("apr_handler_paying", "handler_version", {
    hours: 28, by: "kevin.wilson@example.com", ends: 140,
    asks: "Let version 5 of “paying-customer-check” check calls",
    yes: ["Version 5 will start checking calls immediately.", "The script will run with your permissions. Review the changes before you approve it."],
    no: "Version 4 continues to check calls.",
    facts: { now: { version: 4, since: ago(24 * 40), by: "sarah.chen@example.com" } },
    request: { script_id: "script-paying", script_name: "paying-customer-check", version: 5, changes: { approved_version: 4, added: 1, removed: 1, diff: "@@ -12,3 +12,3 @@\n   acct = req[\"account\"]\n-  if acct[\"plan\"] == \"free\":\n+  if acct[\"plan\"] in (\"free\", \"trial\"):\n       return hold(\"This account does not pay\")\n" } },
  }),
  make("apr_intake2", "form", {
    hours: 31, by: "jennifer.martinez@example.com", ends: 137,
    asks: "Open version 2 of “order-intake” to everyone", reason: "The intake form goes on the public site next week.",
    yes: ["Anyone with the address will be able to open and submit this form without signing in.", "Version 2 sends the submitted form data to the automation."],
    no: "Version 1 remains public.",
    facts: { now: { version: 1, since: ago(24 * 57), by: "marcus.johnson@example.com" } },
    request: { script_id: "script-intake", script_name: "order-intake", version: 2, changes: { approved_version: 1, added: 1, removed: 0, diff: "@@ -3,3 +3,4 @@\n     return {\n         \"fields\": [\n             {\"name\": \"email\", \"type\": \"email\", \"required\": True},\n+            {\"name\": \"company\", \"type\": \"text\"},\n" } },
  }),
  make("apr_public_benefits", "site_public", {
    hours: 40, by: ME, ends: 128,
    asks: "Make “ab” public", reason: "The benefits guide should open from the letter we send to new colleagues.",
    yes: ["Anyone will be able to open ab.pages.example.net without signing in, and search engines can index it."],
    no: "The site remains available only to people with access.",
    request: { site_name: "ab", target: "ab.pages.example.net" },
  }),
  make("apr_redirect_outlet", "site_redirect", {
    hours: 46, by: "lisa.chang@example.com", ends: 122, agent: true,
    asks: "Send visitors of “marketing” to shop.example.com",
    yes: ["Visitors will be redirected to the other website. The page path is kept: /bags opens /bags on the other website."],
    no: "Visitors continue to see the site.",
    facts: { now: { version: 39, hosts: ["example.com"] }, to: "https://shop.example.com", keeps_path: true },
    request: { site_name: "marketing", target: "prod" },
  }),
  make("apr_site_folder", "site_folder", {
    hours: 52, by: "emily.watson@example.com", ends: 116, agent: true,
    asks: "Show another folder on “marketing”",
    yes: ["Visitors will then see the files in the new folder, including files added later."],
    no: "Visitors continue to see the current folder.",
    facts: { now: { hosts: ["example.com"] }, folders: [{ path: "/photos", now: "global:Marketing/photos-2026", to: "global:Marketing/photos-2027" }, { path: "/press", now: "global:Marketing/press", to: "global:Marketing/press-kit" }] },
    request: { site_name: "marketing", target: "prod" },
  }),
  make("apr_site_app", "site_application", {
    hours: 60, by: "david.park@example.com", ends: 108,
    asks: "Open “marketing” to everyone who uses “shop”", reason: "Partner staff sign in with the business's accounts.",
    yes: ["Then everyone whom the provider of “shop” signs in can open this site, also without an account here."],
    no: "The site remains available only to people with access.",
    facts: { now: { hosts: ["marketing.pages.example.net"] }, to: "https://auth.example.com/realms/staff" },
    request: { site_name: "marketing", target: "dev", application_id: "app-shop", application_name: "shop" },
  }),
  make("apr_idp_prod", "application_identity", {
    hours: 66, by: "thomas.nguyen@example.com", ends: 102,
    asks: "Sign people in to “shop” through auth.example.com",
    yes: ["Users of production of this application will sign in through auth.example.com."], no: "The sign-in service is not changed.",
    facts: { now: { value: "" }, to: "https://auth.example.com/realms/staff" },
    request: { application_id: "app-shop", application_name: "shop", target: "prod" },
  }),
  make("apr_app_release", "application_release", {
    hours: 71, by: "amanda.lee@example.com", ends: 97, agent: true,
    asks: "Release version 4 of “shop” to production",
    yes: ["This releases version 4 and replaces version 3. If another version is released first, a new request is needed."], no: "Version 3 remains in use.",
    facts: { now: { version: 3, since: ago(24 * 20), by: "marcus.johnson@example.com" } },
    request: { application_id: "app-shop", application_name: "shop", target: "prod", version: 4 },
  }),
  make("apr_rename_intake", "rename", {
    hours: 90, by: "olivia.brooks@example.com", ends: 78,
    asks: "Rename “intake” to “order-intake-and-returns-for-the-whole-region”",
    yes: ["The address of the application changes as well. The old address stops working immediately, the old name becomes available to others, and users have to sign in again. The data is kept.", "The owner can also rename it without a request."],
    no: "The name is not changed.",
    facts: { now: { value: "intake" }, to: "order-intake-and-returns-for-the-whole-region", owner: "jennifer.martinez@example.com" },
    request: { application_id: "app-intake", application_name: "intake", target: "order-intake-and-returns-for-the-whole-region" },
  }),
];

interface End {
  status: "approved" | "denied" | "withdrawn" | "expired";
  by?: string;
  hours: number;
  note?: string;
  outcome: string;
  done?: boolean;
}

export function ended(r: MockRequest, e: End): MockRequest {
  const closed_at = ago(e.hours);
  const facts = { ...r.facts, done: e.done ?? !LATER[r.type] };
  return {
    ...r, status: e.status, decided_by: e.by, closed_at, facts, words: { ...r.words, outcome: e.outcome },
    request: { ...r.request, status: e.status, decided_by: e.by, decided_at: closed_at, decision_comment: e.note },
  };
}

const WHO = ["marcus.johnson@example.com", "lisa.chang@example.com", ME, "jennifer.martinez@example.com"];
const ENDS: End["status"][] = ["approved", "approved", "denied", "approved", "expired", "approved", "withdrawn"];

/** What became of it, as the server writes it. */
export function outcomeOf(r: MockRequest, status: End["status"], reader: string): string {
  const later = LATER[r.type];
  if (status !== "approved") return { call: "The call was not made.", plan: "No calls were made." }[r.type as string] ?? r.words.decline;
  if (r.type === "call") return `${r.request.calls_approved ?? r.request.calls_asked} calls allowed. None used yet.`;
  if (r.type === "plan") return "The calls are in progress.";
  if (!later) return r.type === "file" ? `The automations can use version ${r.request.version}.` : `Version ${r.request.version} is in use now.`;
  return r.requested_by === reader ? `Not completed yet. You can do this now on ${later[1]}.` : `Not completed yet. ${sayWho(r.requested_by)} can do this now.`;
}

const past = (): MockRequest[] => {
  const kinds = waiting();
  const oldPlans = mockPlanRequests.filter((r) => r.status !== "pending").map((r, i) => ended(
    make(r.id, "plan", { hours: 30 + i * 20, by: r.id === "apr_plan_withdrawn" ? ME : "david.park@example.com", asks: `Let “${r.script_name}” make ${r.plan!.calls} calls`, yes: [], no: "The run stops and no calls are made.", facts: { run: { id: r.run_id!, at: ago(30 + i * 20), status: "ended" } }, request: r }),
    { status: r.status as End["status"], by: r.status === "expired" ? undefined : r.status === "withdrawn" ? ME : "marcus.johnson@example.com", hours: 26 + i * 20, note: r.decision_comment, outcome: r.plan?.result?.error ? "3 of 5 calls were made before the run stopped. The remaining calls will not be made automatically." : r.status === "approved" ? "All 5 calls were made." : "No calls were made.", done: r.status === "approved" },
  ));
  // The two that runs of an automation waited for before.
  const oldFiles = mockFileRequests.filter((r) => r.status !== "pending").map((r, i) => ended(
    make(r.id, "file", { hours: 150 + i * 300, by: "sam.ortiz@example.com", asks: `Use version ${r.version} of ${r.file!.name}`, yes: [], no: `Version ${r.version} is not used.`, request: r }),
    { status: r.status as End["status"], by: "marcus.johnson@example.com", hours: 149 + i * 300, note: r.decision_comment, outcome: r.status === "approved" ? `The automations can use version ${r.version}.` : `Version ${r.version} is not used.` },
  ));
  const mine = [
    ended(make("apr_mine_release", "site_release", { hours: 9, by: ME, asks: "Put release 40 of “marketing” on production", yes: ["Then visitors of example.com see release 40."], no: "Visitors continue to see release 39.", facts: { now: { version: 39, hosts: ["example.com"] } }, request: { site_name: "marketing", target: "prod", version: 40 } }),
      { status: "approved", by: "marcus.johnson@example.com", hours: 3, note: "Looks good. Please do it before noon.", outcome: "Not completed yet. You can do this now on the page of the site." }),
    ended(make("apr_mine_call", "call", { hours: 80, by: ME, asks: "Allow 10 more “createLead” calls on crm", yes: [], no: "Blocked call stays stopped.", request: callRequest({ connection: "crm", operation: "createLead", calls_asked: 10, calls_approved: 10, calls_used: 3, until: ahead(20), rendering: "POST /leads     1 item" }) }),
      { status: "approved", by: "lisa.chang@example.com", hours: 78, outcome: "10 calls allowed. 3 used." }),
    ended(make("apr_mine_form", "form", { hours: 200, by: ME, asks: "Open version 1 of “store-survey” to everyone", yes: [], no: "The form continues to require sign-in.", request: { script_id: "script-intake", script_name: "store-survey", version: 1 } }),
      { status: "denied", by: "marcus.johnson@example.com", hours: 190, note: "It asks for a phone number that nobody needs. Leave that field out and ask again.", outcome: "The form requires sign-in." }),
  ];
  const many = Array.from({ length: 58 }, (_, i) => {
    const from = kinds[i % kinds.length]!;
    const status = ENDS[i % ENDS.length]!;
    const hours = 50 + i * 31;
    const by = status === "expired" ? undefined : status === "withdrawn" ? from.requested_by : WHO[i % WHO.length];
    const r: MockRequest = { ...from, id: `apr_old_${i}`, created_at: ago(hours + 20), expires_at: ago(hours - 100), request: { ...from.request, id: `apr_old_${i}` } };
    return ended(r, { status, by, hours, outcome: outcomeOf(r, status, ME).replace(/^Not completed yet.*/, "Completed."), done: status === "approved", note: status === "denied" ? "Not before the new prices are in." : undefined });
  });
  return [...mine, ...oldPlans, ...oldFiles, ...many];
};

export const mockRequests = (): MockRequest[] => [...waiting(), ...past()];

export const mockRecentCalls: Record<string, RecentCall[]> = {
  apr_call_subscribers: [
    { at: ago(0.6), items: 5, outcome: "held" },
    { at: ago(5), items: 1, outcome: "ran" },
    { at: ago(8), items: 3, outcome: "failed" },
    { at: ago(20), items: 2, outcome: "ran_on_allowance" },
  ],
};

const CHECK = (free: string) => `def on_call(req):
    acct = lookup_account(req["account"])
    if acct is None:
        return deny("There is no such account.")
    ${free}
        return ask("This customer is on the free plan.")
    return allow()
`;
const INTAKE = (phone: string) => `def form_spec(req):
    return {
        "title": "Order intake",
        "fields": [
            {"name": "email", "type": "email"},
${phone}            {"name": "order", "type": "text"},
        ],
    }


def form_submit(req, values):
    return {"message": "Thank you. We answer within a day."}
`;

/** The code of one version of the scripts that a request is about. */
export function mockVersionSource(script: string, version: number): string | undefined {
  if (script === "script-paying") return CHECK(version > 4 ? 'if acct["plan"] in ("free", "trial"):' : 'if acct["plan"] == "free":');
  if (script === "script-intake") return INTAKE(version > 1 ? '            {"name": "phone", "type": "tel", "required": False},\n' : "");
  return undefined;
}

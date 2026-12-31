import type { Log } from "@/api/portal/hooks/logs";
import { changeItem, turnGroup } from "./attributeStore";
import { holders } from "./holders";
import { closeDays, field, options, seedMoreLogs, type Seed } from "./logStore";
import { DANA, LEE, ME, PRIYA } from "./projectStore";

// What the approved mockups show besides the data of the browser tests: a work
// item with three logbooks, and one with a long name and many fields (#3736).

const LONG = "Approvals by the landlord and the city for signs on the outside of a store";

const MORE: Log[] = [
  {
    key: "sign-off", label: "Sign-off", description: "Who approved what, and when.", on: ["work_item", "epic"], every_project: true, others: "members", position: 3,
    fields: [field("approved", "Approved", "yes_no", { required: true })], budget: null,
  },
  {
    key: "permits", label: LONG, description: "", on: ["work_item"], every_project: false, others: "members", position: 4,
    fields: [
      field("office", "Office", "choice", { required: true, options: options("City", "Landlord", "Heritage board") }), field("number", "Permit number", "text"), field("granted", "Granted", "yes_no"), field("fee", "Fee", "money", { currency: "USD" }),
      field("size", "Size of the sign", "number", { unit: "square feet" }), field("hours", "Hours", "duration"), field("inspector", "Inspector", "text"), field("document", "Document", "link"),
    ],
    budget: null,
  },
];

const SEED: Seed[] = [
  ["time", "work_item", "kp_wi_29", ME, 0, { hours: 150, activity: "design" }, "Reviewed the draft with the printer"],
  ["time", "work_item", "kp_wi_29", LEE, 2, { hours: 240, activity: "meeting" }],
  ["sign-off", "work_item", "kp_wi_29", ME, 0, { approved: true }, "Final design, second round"],
  ["sign-off", "work_item", "kp_wi_29", DANA, 6, { approved: false }, "The address is too small to read"],
  ["permits", "work_item", "kp_wi_31", LEE, 1, { office: "city", number: "B-2026-0418", granted: true, fee: { amount: 240, currency: "USD" }, size: 18, hours: 90, inspector: "Desk 4", document: "https://permits.example.com/B-2026-0418" }, "They ask for a second drawing from the side, with the distance to the window of the neighbor, before the sign may be lit at night."],
  ["permits", "work_item", "kp_wi_31", ME, 8, { office: "landlord", granted: false }],
];

export function seedMockups() {
  seedMoreLogs(MORE, SEED, [["prj_web", "permits"]]);
  closeDays("prj_web", "time", "2026-11-30", DANA);
  closeDays("prj_survey", "time", "2026-11-30", PRIYA);
  // A department on most of the work, for a report over it (#3739).
  turnGroup("prj_report", "planning", "work_item", true);
  turnGroup("prj_signs", "planning", "work_item", true);
  const planned: Record<string, [string, string]> = { 21: ["web", "low"], 22: ["web", "medium"], 25: ["web", "medium"], 27: ["web", "high"], 28: ["stores", "medium"], 29: ["web", "high"], 30: ["web", "high"], 31: ["stores", "low"], 32: ["stores", "medium"], 34: ["web", "high"], 37: ["stores", "high"], 38: ["stores", "high"] };
  for (const [n, [department, priority]] of Object.entries(planned)) changeItem("work_item", `kp_wi_${n}`, { attributes: { planning: { department, priority } }, quiet: true });
  const before = (hours: number) => new Date(Date.now() - hours * 3_600_000).toISOString();
  const [MARCUS, ADMINS] = ["marcus.johnson@example.com", "administrators"];
  holders.set("ar-5", { people: [MARCUS], why: "taken", queue: ADMINS, by: MARCUS, at: before(2) });
  holders.set("apr_plan_rerun", { people: [MARCUS], why: "named", queue: ADMINS, days: 5 });
  holders.set("apr_call_subscribers", { people: [ME], why: "handed", by: MARCUS, at: before(0.3) });
}

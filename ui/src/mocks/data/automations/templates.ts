import type { FlowStep } from "@/api/automations/flow";
import type { Param } from "@/api/automations/one";
import type { Template } from "@/api/automations/templates";

// Finished scripts of vendors (#3423): a usual one, one with everything at its
// longest, one that needs nothing, and one whose steps cannot be read.

const STRIPE = "stripe-api-2025-01";
const LONG = "Compares the takings of every store of the northern region with the week and the year before";

type Said = [does: "reads" | "writes" | "keeps", name: string, on: string, outside?: boolean];

const KIND = { reads: "api", writes: "query", keeps: "save_state" } as const;
const step = ([does]: Said, i: number): FlowStep => ({ id: `op:${i}`, role: does === "reads" ? "reads" : "writes", kind: KIND[does], title: "platform.call", subtitle: "", detail: [], computed: false, line: i + 3, end_line: i + 3, loops: [] });

function ofSteps(said: Said[]): Pick<Template, "flow" | "step_names" | "outside"> {
  return {
    flow: { ok: true, edges: [], nodes: said.map(step) },
    step_names: Object.fromEntries(said.map(([, name, on], i) => [`op:${i}`, { name, on }])),
    outside: said.flatMap(([, , , out], i) => (out ? [`op:${i}`] : [])),
  };
}

const param = (name: string, type: string, more: Partial<Param> = {}): Param => ({ name, type, ...more }) as Param;
const CONNECTION = param("connection", "connection", { required: true, description: "One of your connections to Stripe. The one of your copy is filled in." });

const SOURCE = `load("lib:${STRIPE}/pagination@3", "each_page")

def main():
    """Lists yesterday's refunds."""
    platform.execute("CREATE TABLE IF NOT EXISTS refunds_copy (id varchar, amount double)", connection = "warehouse")
    rows = each_page(run.params["connection"], "GetRefunds")
    platform.execute("INSERT INTO refunds_copy SELECT * FROM UNNEST(:rows)", connection = "warehouse", params = {"rows": rows})
    platform.save_state({"last": run.fire_time})
`;

const refunds: Template = {
  catalog: STRIPE, vendor: "Stripe", name: "refund_report", description: "Lists the refunds of the day before by reason and saves them as a table, so that reports can use them.", version: 3,
  source: SOURCE,
  params: [CONNECTION, param("since", "date", { description: "Refunds that changed on this day or later. If it is empty, the run continues where the last one ended." })],
  ...ofSteps([
    ["writes", "Creates the table refunds_copy", "warehouse", true],
    ["reads", "Reads the refunds", "the connection that you choose"],
    ["writes", "Writes refunds_copy", "warehouse", true],
    ["keeps", "Keeps the last day for the next run", "Memory of the automation"],
  ]),
  systems: [{ name: "warehouse", description: "Sales and stock of all stores.", steps: ["op:0", "op:2"] }],
  connections: ["acme-billing", "acme-billing-test"],
  choices: [{ name: "acme-billing", description: "The account of the shop." }, { name: "acme-billing-test", description: "A copy with invented customers, for trying things out." }],
};

const longest: Template = {
  catalog: "regional-reports", vendor: "Regional reporting and store operations", name: "everything_to_tables_with_the_year_before_and_the_targets_of_each_region", version: 1204,
  description: `${LONG}. `.repeat(8), source: SOURCE + Array.from({ length: 400 }, (_, i) => `# ${i + 1}: region ${(i % 30) + 1}`).join("\n"),
  params: Array.from({ length: 12 }, (_, i) => param(`the_first_day_of_the_week_that_is_compared_${i + 1}`, ["date", "int", "string", "bool"][i % 4]!, { required: i < 4, description: LONG })),
  ...ofSteps(Array.from({ length: 40 }, (_, i): Said => (i % 2 ? ["writes", `Writes table_of_region_${i + 1}`, "warehouse", true] : ["reads", `Reads /regions/${i + 1}/takings`, "the connection that you choose"]))),
  systems: [{ name: "warehouse", steps: ["op:1"], cannot_use: true }, { name: "regional-operations-and-store-support-reporting", steps: ["op:3"] }],
  connections: Array.from({ length: 30 }, (_, i) => `reports-region-${i + 1}`),
  choices: Array.from({ length: 30 }, (_, i) => ({ name: `reports-region-${i + 1}`, description: i % 4 ? `The account of region ${i + 1}.` : "" })),
};

const cleanUp: Template = { catalog: "small-tools", vendor: "Small Tools", name: "q", description: "", version: 1, source: "def main():\n    pass\n", params: [], ...ofSteps([]), systems: [], connections: [] };
const unread: Template = { ...cleanUp, name: "unreadable", description: "Its steps are not known.", flow: { ok: false, nodes: [], edges: [] } as Template["flow"], params: [CONNECTION], connections: ["small-tools"], choices: [{ name: "small-tools" }] };

export const templates = [refunds, longest, cleanUp, unread];

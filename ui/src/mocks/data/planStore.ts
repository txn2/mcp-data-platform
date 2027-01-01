import type { ProjectDate } from "@/api/portal/hooks/projectDates";
import type { WorkState } from "@/api/portal/hooks/work";
import { ago, DANA, LEE, ME, member, PRIYA, project, store, type Stored } from "./projectStore";
import { day, items, newEpic, newItem, plant, type StoredEpic, type StoredItem } from "./workStore";

// Projects with planned work and dates, for the Timeline (#3592, #3594). They are there only while localStorage["mock-plan"] is set, so
// that the counts of every other made-up page stay as they are.

const isOn = () => {
  try {
    return Boolean(globalThis.localStorage?.getItem("mock-plan"));
  } catch {
    return false;
  }
};

/** The dates of each project. */
export const dates = new Map<string, ProjectDate[]>();

let made = 0;
const date = (of: string, name: string, first: number, last?: number, more: Partial<ProjectDate> = {}): ProjectDate => ({ id: `dat_${++made}`, name, first: day(first), ...(last !== undefined && { last: day(last) }), project: of, project_name: store.get(of)?.summary.name ?? "", version: 1, ...more });

type Days = [start: number | null, due: number | null];
const span = ([start, due]: Days) => ({ start: start === null ? undefined : day(start), due: due === null ? undefined : day(due) });

/** An item, by its title, its state, who does it and its days. */
type Line = [title: string, state: WorkState, who: string | undefined, days: Days, more?: Partial<StoredItem>];

function build(of: string, all: { epic: string; days: Days; owner?: string; ongoing?: boolean; status?: StoredEpic["status"]; items: Line[] }[]) {
  const epics: StoredEpic[] = [];
  const items: StoredItem[] = [];
  let n = 0;
  for (const e of all) {
    const id = `kp_${of}_${++n}`;
    epics.push(newEpic(of, id, n, e.epic, { ...span(e.days), owner: e.owner ?? ME, perpetual: Boolean(e.ongoing), status: e.status ?? (e.ongoing ? "active" : "open") }));
    for (const [title, state, who, days, more] of e.items) {
      const number = ++n;
      items.push(newItem(of, id, title, state, { id: `kp_${of}_${number}`, number, rank: number, assignee: who, ...span(days), ...(state === "closed" && { outcome: "done", state_at: `${day((days[1] ?? 0) - 1)}T15:00:00Z` }), ...more }));
    }
  }
  plant({ epics, items });
}

const idOf = (of: string, n: number) => `kp_${of}_${n}`;

/** A store that is about to open, in the state of a project halfway. */
function opening(of: string) {
  build(of, [
    { epic: "Fit out the store", days: [-27, 14], items: [
      ["Choose the colors", "closed", PRIYA, [-27, -22]], ["Paint and floors", "closed", DANA, [-24, -9]], ["Move the back wall", "closed", DANA, [-20, -14]], ["Lamps for the ceiling", "closed", LEE, [-16, -8]], ["Water in the kitchen", "closed", DANA, [-12, -5]],
      ["Counters and shelves", "todo", DANA, [-6, 4]],
      ["Electrical inspection", "todo", LEE, [null, -2]],
      ["Signs for the window", "blocked", PRIYA, [2, 14], { blocked_on: idOf(of, 7) }],
    ] },
    { epic: "Open the store", days: [-4, 40], owner: DANA, items: [
      ["Write the opening plan", "closed", ME, [-4, -1]],
      ["Order the tills", "todo", ME, [-3, 5]],
      ["Install the tills", "blocked", DANA, [7, 16], { blocked_on: idOf(of, 12) }],
      ["Train the team", "backlog", LEE, [19, 28]],
      ["Invite the neighbors", "backlog", PRIYA, [null, 26]],
    ] },
    { epic: "First week", days: [40, 47], items: [["Count what sells", "backlog", ME, [40, 46]]] },
    { epic: "Move to the new supplier", days: [-9, 88], owner: LEE, items: [["Compare the prices", "closed", LEE, [-9, -3]], ["Sign the contract", "todo", LEE, [23, 34]], ["Return the old stock", "backlog", undefined, [48, 60]]] },
    { epic: "Ongoing work", days: [null, null], ongoing: true, items: [["Repair the back door", "todo", DANA, [null, 1]], ["Ask about a bike rack", "backlog", undefined, [null, null]], ["Second key for the office", "todo", ME, [null, null]]] },
  ]);
}

const put = (id: string, s: Partial<Stored> & Pick<Stored, "summary" | "key">) => store.set(id, { version: 1, members: [member(id, ME, "lead")], links: [], related: [], pages: [], ...s });
const team = (id: string, role: "lead" | "viewer") => [member(id, ME, role), member(id, DANA, "lead"), member(id, LEE, "member"), member(id, PRIYA, "member")];

const LONGEST = "Collect the signed delivery notes of every supplier that brought something to the store before the inspection, and put them in the order in which the landlord's office asked for them in its letter of November";

function seed() {
  put("prj_openings", { key: "OPN", summary: project("prj_openings", "Store openings", "Every store that opens this year.", undefined, { updated_at: ago(300) }) });
  put("prj_harbor", { key: "OPS", summary: project("prj_harbor", "Harbor Street", "Open the store at Harbor Street.", "prj_openings", { updated_at: ago(12) }), members: team("prj_harbor", "lead") });
  put("prj_permits", { key: "PER", summary: project("prj_permits", "Permits", "What the city has to allow.", "prj_harbor", { updated_at: ago(900) }), members: team("prj_permits", "lead") });
  put("prj_pier", { key: "PIR", summary: project("prj_pier", "Pier Road", "Open the store at Pier Road.", "prj_openings", { role: "viewer", updated_at: ago(80) }), members: team("prj_pier", "viewer") });
  put("prj_undated", { key: "WHS", summary: project("prj_undated", "New warehouse", "Find a second warehouse.", undefined, { updated_at: ago(30) }) });
  put("prj_names", { key: "DLV", summary: project("prj_names", "Delivery notes", "", undefined, { updated_at: ago(30) }), members: team("prj_names", "lead") });
  opening("prj_harbor");
  opening("prj_pier");
  build("prj_permits", [{ epic: "Permits of the city", days: [-12, 20], items: [["Send the drawings", "closed", LEE, [-12, -4]], ["Answer the city's questions", "todo", LEE, [0, 9]]] }]);
  build("prj_undated", [{ epic: "Ongoing work", days: [null, null], ongoing: true, items: [["Visit the hall by the station", "todo", ME, [null, null]], ["Ask for three offers", "backlog", undefined, [null, null]], ["How much room do we need?", "backlog", undefined, [null, null]]] }]);
  build("prj_names", [
    { epic: LONGEST, days: [-10, 30], items: [[LONGEST.replace("Collect", "Read"), "todo", DANA, [-8, 12]], [LONGEST.replace("Collect", "Sort"), "todo", undefined, [15, 17]], [LONGEST.replace("Collect", "Send"), "todo", LEE, [null, -4]]] },
    { epic: "Archive", days: [null, null], ongoing: true, items: [] },
  ]);
  const own = [
    date("prj_harbor", "Supplier closed", 15, 25, { note: "Nothing is delivered. Order what is needed before." }),
    date("prj_harbor", "Budget period ends", 22),
    date("prj_harbor", "Landlord inspection", 29, undefined, { link: { kind: "epic", id: idOf("prj_harbor", 1), reference: "OPS-1", title: "Fit out the store", path: "/portal/projects/prj_harbor/work/OPS-1" } }),
    date("prj_harbor", "Opening day", 40),
  ];
  dates.set("prj_harbor", own);
  dates.set("prj_pier", own.map((d) => ({ ...d, id: `${d.id}p`, project: "prj_pier", project_name: "Pier Road", link: undefined })));
  dates.set("prj_openings", [date("prj_openings", "Power work in the street", 46, 50), date("prj_openings", "Yearly audit", 82, 84)]);
  dates.set("prj_names", [date("prj_names", "The landlord's office is closed for the holidays and answers nothing, not even the telephone or letters", 14, 24)]);
}
/** What happened to the work of these projects, for the same Timeline: each was created before it started, and closed when it was. */
export const plannedActivity = (of: string) => (isOn() && of !== "prj_web" ? items.filter((x) => x.project === of) : []);

if (isOn()) seed();

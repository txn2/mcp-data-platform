import { delay, http, HttpResponse } from "msw";
import type { ProjectSummary } from "@/api/portal/hooks/projects";
import { LONG_NAME, LONG_WORD } from "./types";

// The projects of the gallery's items, added to and taken from as the server
// would. Each item says by its name which projects its reader is on.

const BASE = "/api/v1/portal";
type Row = Pick<ProjectSummary, "id" | "name" | "parent_id" | "role">;
const p = (id: string, name: string, parent_id?: string, role: Row["role"] = "lead"): Row => ({ id: `gp-${id}`, name, parent_id: parent_id && `gp-${parent_id}`, role });

const FEW = [
  p("store", "Storefront"), p("cp", "Customer Portal", "store"), p("links", "Short links", "cp"), p("loyal", "Loyalty program", "store"),
  p("plat", "Platform", undefined, "member"), p("mobile", "Mobile app"), p("fin", "Finance reporting", undefined, "viewer"), p("refused", "Archived a moment ago"),
];
const LONG = [p("l1", LONG_NAME), p("l2", `${LONG_NAME}, second part`, "l1"), p("l3", LONG_WORD, "l2")];
const MANY = [...FEW, ...LONG, ...Array.from({ length: 190 }, (_x, i) => p(`b${i}`, `${["Store refresh", "Returns", "Pricing test", "Stock count", "Delivery pilot"][i % 5]} ${i + 1}`, i % 4 === 0 ? undefined : `b${i - 1}`))];

let set: Row[] = FEW;
let answers: "all" | "never" | "fails" = "all";
const links = new Map<string, Set<string>>();
const has = (project: string) => links.get(project) ?? links.set(project, new Set()).get(project)!;

const SETS: Record<string, Row[]> = { few: FEW, none: [], one: [p("q", "Q")], many: MANY };

/** Which projects the next dialog finds, and which of them its items are in. */
export function serveProjects(which: string, held: Record<string, string[]> = {}, how: typeof answers = "all") {
  set = [...(SETS[which] ?? FEW)];
  answers = how;
  links.clear();
  for (const [project, items] of Object.entries(held)) links.set(`gp-${project}`, new Set(items));
}

const ref = ({ id, name }: Row) => ({ id, name, status: "active" });
const inIt = (item: string) => set.filter((x) => has(x.id).has(item));

export const projectHandlers = [
  http.get(`${BASE}/projects`, async () => {
    if (answers === "never") await delay("infinite");
    if (answers === "fails") return HttpResponse.json({ detail: "The database did not answer." }, { status: 503 });
    return HttpResponse.json({ projects: set });
  }),
  http.post(`${BASE}/projects`, async ({ request }) => {
    const body = (await request.json()) as { name: string; parent?: string };
    await delay(300);
    const made = { ...p(`new${set.length}`, body.name), parent_id: body.parent };
    set = [...set, made];
    return HttpResponse.json(made, { status: 201 });
  }),
  http.get(`${BASE}/item-projects`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const many = q.get("items");
    if (many === null) return HttpResponse.json({ projects: inIt(q.get("item") ?? "") });
    return HttpResponse.json({ items: Object.fromEntries(many.split(",").map((i) => [i, inIt(i).map(ref)])) });
  }),
  http.post(`${BASE}/projects/:id/links`, async ({ params, request }) => {
    const { item } = (await request.json()) as { item: string };
    await delay(300);
    if (params.id === "gp-refused") return HttpResponse.json({ detail: "this project was archived; its lead can bring it back" }, { status: 409 });
    has(String(params.id)).add(item);
    return new HttpResponse(null, { status: 204 });
  }),
  http.delete(`${BASE}/projects/:id/links`, async ({ params, request }) => {
    await delay(300);
    has(String(params.id)).delete(new URL(request.url).searchParams.get("item") ?? "");
    return new HttpResponse(null, { status: 204 });
  }),
];

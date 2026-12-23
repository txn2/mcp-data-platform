import { http, HttpResponse } from "msw";
import type { NotCopied, Site, SiteCopyPlan } from "@/api/portal/hooks/sites";

// The mocks of a site made from a copy of another (#3256). A description with
// "private folder" in it is refused as a folder the caller cannot read is.

const base = "/api/v1/portal/sites";

const refuse = (status: number, detail: string) => HttpResponse.json({ detail }, { status });

function planOf(s: Site): SiteCopyPlan {
  const from = (["prod", "dev"] as const)
    .map((environment) => ({ environment, release: s.environments.find((e) => e.name === environment)?.release ?? 0, files: environment === "prod" ? 148 : 151 }))
    .filter((f) => f.release > 0);
  return { from, folders: { content: 2, media: 1, own: 1 } };
}

function leftOut(s: Site): NotCopied[] {
  const all: NotCopied[] = [
    { what: "domains", names: s.domains.map((d) => d.hostname) },
    { what: "access", names: ["sam.lee@example.com", "the Events team"] },
    { what: "applications", names: (s.applications ?? []).map((a) => `${a.name} (${a.environments.join(", ")})`) },
  ];
  return all.filter((l) => l.names.length > 0);
}

export function siteCopyHandlers(find: (name: string) => Site | undefined, create: (name: string, description: string) => Site) {
  return [
    http.get(`${base}/:site/copies/plan`, ({ params }) => {
      const s = find(params.site as string);
      return s ? HttpResponse.json(planOf(s)) : refuse(404, "no such site");
    }),
    http.post(`${base}/:site/copies`, async ({ params, request }) => {
      const b = (await request.json()) as { name: string; description: string; from: string };
      const original = find(params.site as string);
      if (!original) return refuse(404, "no such site");
      if (find(b.name)) return refuse(409, "a site with that name exists");
      if (b.description.includes("private folder")) {
        return refuse(422, `You can't read the folder "event-photos/originals" in the global library, which ${original.name} serves at /photos/. Ask its owner for access, then try again. No site was created.`);
      }
      const plan = planOf(original);
      const source = plan.from.find((f) => f.environment === (b.from || "prod"))!;
      const s = create(b.name, b.description);
      s.environments.find((e) => e.name === "dev")!.release = 1;
      return HttpResponse.json(
        {
          ...s, release: 1, address: "", files: source.files, folders: plan.folders,
          copied_from: { site: original.name, environment: source.environment, release: source.release }, not_copied: leftOut(original),
        },
        { status: 201 },
      );
    }),
  ];
}

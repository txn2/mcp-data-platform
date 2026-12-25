import { http, HttpResponse } from "msw";

import type { Principal } from "@/api/automations/access";
import { grantsOf, PRINCIPALS, setGrants } from "../../data/automations/people";
import { automations, ME, signedIn } from "../../data/automations/store";
import { isAnalyst } from "../../data/projectStore";
import { mockList } from "../../serverList";
import { forOwner } from "./one";
import { PORTAL, problem } from "./shared";

// Who can use an automation, and whose it is (#3421).

type Named = Pick<Principal, "principal_kind" | "principal">;
const same = (a: Named) => (b: Named) => a.principal_kind === b.principal_kind && a.principal === b.principal;

export const accessHandlers = [
  http.get(`${PORTAL}/scripts/:id/grants`, forOwner((a) => HttpResponse.json({ data: grantsOf(a), total: grantsOf(a).length }))),
  http.get(`${PORTAL}/scripts/:id/principals`, forOwner((_, request) => mockList(request, PRINCIPALS, { text: (p) => [p.principal, p.display_name], filters: { kind: (p) => [p.principal_kind] }, id: (p) => p.principal }))),
  http.post(`${PORTAL}/scripts/:id/grants`, forOwner(async (a, request) => {
    const { principals } = (await request.json()) as { principals: Named[] };
    const unknown = principals.find((p) => !PRINCIPALS.some(same(p)));
    if (unknown) return problem(400, `Nothing is called ${unknown.principal}.`);
    const now = new Date().toISOString();
    const fresh = principals.filter((p) => !grantsOf(a).some(same(p))).map((p) => ({ ...PRINCIPALS.find(same(p))!, granted_by: signedIn(), created_at: now }));
    setGrants(a, [...fresh, ...grantsOf(a)]);
    return HttpResponse.json({ data: grantsOf(a), total: grantsOf(a).length }, { status: 201 });
  })),
  http.delete(`${PORTAL}/scripts/:id/grants/:kind/:principal`, forOwner((a, _, { kind, principal }) => {
    setGrants(a, grantsOf(a).filter((g) => !same({ principal_kind: kind as Principal["principal_kind"], principal: decodeURIComponent(String(principal)) })(g)));
    return HttpResponse.json({ status: "revoked" });
  })),
  http.put(`${PORTAL}/scripts/:id/owner`, forOwner(async (a, request) => {
    if (isAnalyst()) return problem(403, "Only an administrator can change the owner.");
    const { owner_email: owner } = (await request.json()) as { owner_email: string };
    if (automations.some((x) => x !== a && x.owner === owner && x.code === a.code) || (a.id === "au-stock" && owner !== ME)) return problem(409, `${owner} already has an automation with the name in code ${a.code}. Rename one of the two first.`);
    a.owner = owner;
    return HttpResponse.json({ owner_email: owner, version: a.version });
  })),
];

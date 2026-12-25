import { http, HttpResponse } from "msw";

import { addAutomation, slug } from "../../data/automations/store";
import { templates } from "../../data/automations/templates";
import { nameAnswer } from "./list";
import { PORTAL, problem } from "./shared";

// The finished scripts of vendors, and a copy of one's own (#3423).

const find = (params: { catalog?: unknown; name?: unknown }) => templates.find((t) => t.catalog === params.catalog && t.name === params.name);
const missing = () => problem(404, "template not found");

export const templateHandlers = [
  http.get(`${PORTAL}/vendor-templates`, () => HttpResponse.json({ templates: templates.map(({ catalog, vendor, name, description, version }) => ({ catalog, vendor, name, description, version })) })),
  http.get(`${PORTAL}/vendor-templates/:catalog/:name`, ({ params }) => {
    const t = find(params);
    return t ? HttpResponse.json(t) : missing();
  }),
  http.post(`${PORTAL}/vendor-templates/:catalog/:name/use`, async ({ params, request }) => {
    const t = find(params);
    if (!t) return missing();
    const sent = (await request.json()) as { display_name: string; name?: string; connection?: string };
    if ((t.choices?.length ?? 0) > 1 && !sent.connection) return problem(422, `Choose one of your connections to ${t.vendor}.`);
    const answer = nameAnswer(sent.name || sent.display_name);
    if (!answer.available) return problem(422, answer.reason!);
    const made = addAutomation({ name: sent.display_name, code: slug(sent.name || sent.display_name), description: t.description });
    return HttpResponse.json({ id: made.id, name: made.code, version: 1 }, { status: 201 });
  }),
];

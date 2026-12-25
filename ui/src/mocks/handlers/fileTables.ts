import { http, HttpResponse } from "msw";

import type { TableRegistration, TableSourceKind } from "@/api/tables/types";
import { mockScratch } from "../data/scratchStore";
import { mockDropTable, mockRegisterTable, mockTableRegistrations } from "../data/tables";
import { problem } from "./answers";

// The tables of one file or asset, on its own page (#3353, #3364). The page of
// all tables has mocks of its own: what this one does not know is theirs.

const KINDS: [TableSourceKind, string][] = [["resource", "/api/v1/resources"], ["asset", "/api/v1/portal/assets"]];
const ONE = "/api/v1/tables/:id";

/** Changes a table here, and leaves the answer to the list of all where that has it too. */
function onOne(id: unknown, change: (t: TableRegistration) => void) {
  const t = Object.values(mockTableRegistrations).flat().find((r) => r.id === id);
  if (t) change(t);
  return !t || mockScratch.tables.some((x) => x.id === id) ? undefined : HttpResponse.json({ id });
}

const renew = (t: TableRegistration) => { if (t.follow) Object.assign(t, { stale: false, follow_error: undefined, state: undefined }); };

export const fileTableHandlers = [
  ...KINDS.flatMap(([kind, base]) => [
    http.get(`${base}/:id/tables`, ({ params }) => HttpResponse.json({ table_registrations: mockTableRegistrations[String(params.id)] ?? [] })),
    http.post(`${base}/:id/tables`, async ({ params, request }) => {
      if (mockScratch.files.some((f) => f.id === params.id)) return undefined;
      const made = await mockRegisterTable(kind, String(params.id), request);
      return "status" in made ? problem(409, made.detail, { type: made.type }) : HttpResponse.json(made, { status: 201 });
    }),
  ]),
  http.post(`${ONE}/update`, ({ params }) => onOne(params.id, (t) => Object.assign(t, { stale: false, follow_error: undefined, state: undefined }))),
  http.patch(ONE, async ({ params, request }) => {
    const { follows } = (await request.clone().json()) as { follows?: boolean };
    return onOne(params.id, (t) => { t.follow = follows ?? t.follow; renew(t); });
  }),
  http.delete(ONE, ({ params }) => onOne(params.id, (t) => mockDropTable(t.source_id, t.id))),
];

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import type { SchemaDifference, SchemaState } from "@/api/admin/hooks/connectionSchema";
import { press, said, sentTo, type } from "@/test/doing";
import { open, startWithMocks } from "../testConnections";
import { sayChanges, sayInUse, sayProblem } from "./words";

startWithMocks();

const REFRESH = "/api/v1/admin/connection-instances/graphql/:name/refresh-schema";
const paste = async (text: string) => {
  fireEvent.click(await screen.findByRole("radio", { name: "Paste text" }));
  await type(/^Schema/, text);
  await press("Check schema");
};

describe("the schema of a GraphQL API", () => {
  it("says what it means that there is none, and takes an uploaded one", async () => {
    const sent = open("/graphql/suppliers/schema");
    expect(await screen.findByText("Assistants cannot use this connection yet")).toBeInTheDocument();
    expect(screen.getByText(/The API does not publish its schema\. Upload the schema instead/)).toBeInTheDocument();
    await press("Upload schema…");
    await paste("openapi: 3.0.0");
    expect(await screen.findByText(/This is an OpenAPI description, not a GraphQL schema/)).toBeInTheDocument();
    expect(sentTo(sent, "POST", /schema\/check$/)).toEqual([]);
    await paste("type Query { price: Int }");
    expect(await screen.findByText(/The schema is valid: 4 operations/)).toBeInTheDocument();
    await press("Use schema");
    await waitFor(() => expect(said()).toMatch(/^The uploaded schema is now in use/));
    expect(screen.queryByText("Assistants cannot use this connection yet")).toBeNull();
  });

  it("says what a new one changes and what uses that here", async () => {
    open("/graphql/crm/schema");
    await press("Reload schema");
    await waitFor(() => expect(said()).toBe("The schema was refreshed: 1 removed, 1 changed, 2 new."));
    const changed = (await screen.findByRole("heading", { name: "Schema changes" })).closest("[data-slot=card]") as HTMLElement;
    expect(within(changed).getByText("Used by Notes of a customer")).toBeInTheDocument();
    await press("Hide");
    expect(screen.queryByRole("heading", { name: "Schema changes" })).toBeNull();
  });

  it("asks for another check when somebody was faster", async () => {
    let asked = 0;
    open("/graphql/crm/schema", http.post(REFRESH, () => { asked++; return HttpResponse.json({ detail: "Lisa changed the schema meanwhile." }, { status: 409 }); }));
    await press("Upload schema…");
    await paste("type Query { price: Int }");
    await press("Use schema");
    expect(await screen.findByText(/Another person uploaded a schema a moment ago/)).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "Check schema" })).toBeInTheDocument();
    expect(asked).toBe(1);
  });

  it("keeps the schema when it cannot be read again", async () => {
    open("/graphql/supplier-16/schema");
    expect(await screen.findByText("The last attempt to load the schema failed.")).toBeInTheDocument();
    expect(screen.getByText(/The current schema is still in use/)).toBeInTheDocument();
  });
});

describe("the schema in words", () => {
  const state = (more: Partial<SchemaState>): SchemaState => ({ connection: "crm", operation_count: 0, reads: 0, changes: 0, can_change: true, ...more });

  it("is calm about an API that never gives its schema out", () => {
    expect(sayProblem(state({ schema_hash: "a", source: "upload", error_kind: "not_given" }))).toMatch(/When the API changes, upload a new schema/);
    expect(sayProblem(state({ error_kind: "firewall" }))).toMatch(/User-Agent/);
    expect(sayProblem(state({}))).toMatch(/a response that is not a schema/);
  });

  it("names what uses the changed operations", () => {
    const d: SchemaDifference = { totals: { removed: 1, changed: 0, added: 0, in_use: 1 }, removed: [{ operation_id: "a", name: "a", used_by: ["A", "B", "C", "D"].map((name) => ({ kind: "script" as const, id: name, name, via: "source" as const })) }] };
    expect(sayInUse(d)).toEqual({ title: "1 removed or changed operation is in use.", by: "Used by: the automation “A”, the automation “B” and 2 more." });
    expect(sayChanges(d)).toBe("1 removed");
    expect(sayInUse({ totals: { removed: 1, changed: 0, added: 0, in_use: 0 } })).toBeNull();
  });
});

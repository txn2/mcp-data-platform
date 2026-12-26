import { describe, expect, it } from "vitest";

import { formatToolName } from "./formatToolName";

describe("What a person reads for a tool", () => {
  it.each([
    ["trino_query", "Run a query", "Run a query"],
    ["old_api_call", undefined, "Old Api Call"],
    ["crm__list_items", undefined, "Crm List Items"],
    ["endpoint:orders_in", undefined, "endpoint:orders_in"],
    ["__", undefined, "__"],
  ])("%s, with the title %s, is %s", (name, title, said) => expect(formatToolName(name, title)).toBe(said));
});

import { expect, it } from "vitest";

import type { WaitingEntry } from "@/api/portal/hooks/waiting";
import { mergeRows } from "./useRows";

const at = (id: string, since: string, kind = "approval") => ({ id, kind, since }) as unknown as WaitingEntry;
const ids = (rows: WaitingEntry[]) => rows.map((e) => e.id);
const never = () => false;

it("keeps the place of what is answered or being answered, and drops the rest that is gone", () => {
  const rows = [at("a", "3"), at("b", "2"), at("c", "1")];
  expect(ids(mergeRows(rows, [at("c", "1")], (id) => id.endsWith("b"), ""))).toEqual(["b", "c"]);
});

it("puts what is new first and older rows of a longer list last", () => {
  expect(ids(mergeRows([at("b", "2")], [at("n", "3"), at("b", "2"), at("o", "1")], never, ""))).toEqual(["n", "b", "o"]);
});

it("does not drop another kind than the one that was asked for", () => {
  expect(ids(mergeRows([at("a", "3"), at("m", "2", "mention")], [at("m", "2", "mention")], never, "mention"))).toEqual(["a", "m"]);
});

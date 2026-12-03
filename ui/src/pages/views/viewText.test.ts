import { describe, expect, it } from "vitest";
import type { SavedView, ViewRun, ViewShare } from "@/api/portal/hooks/views";
import type { Asset } from "@/api/portal/types";
import { libraryItemPath } from "@/lib/libraryPath";
import { filtersFromAssets } from "./SaveAsView";
import { MAX_TAG_COLUMNS, statusColumns, tagColumns } from "./ViewBoard";
import { deleteReach } from "./ViewDialogs";
import {
  audienceOf,
  cleanFilters,
  filterChips,
  filterSummary,
  hasFilters,
  layoutLabel,
  sharedWithText,
  shortDate,
  sortLabel,
  youCan,
} from "./viewText";

const share = (s: Partial<ViewShare>): ViewShare => ({ id: "s", view_id: "v", permission: "viewer", created_at: "", ...s });

const asset = (id: string, a: Partial<Asset> = {}): Asset =>
  ({ id, name: id, owner_email: "jane@example.com", tags: [], updated_at: new Date().toISOString(), ...a }) as Asset;

const savedView = (v: Partial<SavedView> = {}): SavedView => ({
  id: "v1",
  owner_email: "jane@example.com",
  name: "V",
  description: "",
  filters: {},
  sort: "updated_at:desc",
  layout: "grid",
  created_at: "",
  updated_at: "",
  permission: "owner",
  ...v,
});

function runOf(data: Asset[], groups: ViewRun["groups"], v: Partial<SavedView> = {}, total = data.length): ViewRun {
  return { view: savedView(v), data, total, limit: 200, offset: 0, groups };
}

describe("filterChips", () => {
  it("names every filter in the header's order", () => {
    expect(
      filterChips({
        scope: "mine",
        q: "revenue",
        tags: ["finance", "q3"],
        authors: ["jane@example.com", "sam@example.com"],
        status: "deprecated",
        verified: true,
        content_types: ["text/html"],
        created_from: "2026-01-01T00:00:00Z",
        created_to: "2026-04-01T00:00:00Z",
        updated_from: "2026-09-01T00:00:00Z",
        source_connection: "trino-prod",
        source_target: "warehouse.sales.orders",
      }),
    ).toEqual([
      "Mine",
      "Text: revenue",
      "Tag: finance",
      "Tag: q3",
      "Authors: jane@example.com, sam@example.com",
      "Status: Deprecated",
      "Verified only",
      "Type: text/html",
      "Created: 2026-01-01 to 2026-04-01",
      "Updated: since 2026-09-01",
      "Source: trino-prod · warehouse.sales.orders",
    ]);
  });

  it("says nothing for the default scope and an end-only range reads before", () => {
    expect(filterChips({ scope: "all", updated_to: "2026-02-01T00:00:00Z" })).toEqual(["Updated: before 2026-02-01"]);
    expect(filterChips({ status: "none", source_target: "orders" })).toEqual(["Status: No status", "Source: orders"]);
  });

  it("sums no filters as every asset the reader can open", () => {
    expect(filterSummary({})).toBe("No filters: every asset you can open");
    expect(filterSummary({ tags: ["a"], verified: true })).toBe("Tag: a; Verified only");
  });

  it("counts a collection alone as a filter", () => {
    expect(hasFilters({})).toBe(false);
    expect(hasFilters({ collection_id: "c1" })).toBe(true);
    expect(hasFilters({ scope: "all" })).toBe(false);
  });
});

describe("cleanFilters", () => {
  it("drops empty values and the default scope", () => {
    expect(cleanFilters({ scope: "all", q: "", tags: [], verified: false, status: "draft", authors: ["a@x.io"] })).toEqual({
      status: "draft",
      authors: ["a@x.io"],
    });
    expect(cleanFilters({ scope: "shared" })).toEqual({ scope: "shared" });
  });
});

describe("share words", () => {
  it("names each audience", () => {
    expect(audienceOf(share({ everyone: true }))).toBe("Everyone signed in");
    expect(audienceOf(share({ shared_with_persona: "finance" }))).toBe("finance persona");
    expect(audienceOf(share({ shared_with_email: "bob@example.com" }))).toBe("bob@example.com");
    expect(audienceOf(share({ shared_with_user_id: "u-1" }))).toBe("u-1");
    expect(audienceOf(share({}))).toBe("Someone");
  });

  it("sums who a view is shared with", () => {
    expect(sharedWithText([])).toBe("Only you");
    expect(sharedWithText([share({ shared_with_persona: "finance" })])).toBe("finance persona · can view");
    expect(sharedWithText([share({ shared_with_email: "a@x.io", permission: "editor" }), share({ everyone: true })])).toBe(
      "2 audiences · some can edit",
    );
    expect(sharedWithText([share({ shared_with_email: "a@x.io" }), share({ everyone: true })])).toBe("2 audiences · can view");
  });

  it("says who a delete takes the view from", () => {
    expect(deleteReach([])).toBe("No asset changes.");
    expect(deleteReach([share({ shared_with_persona: "finance" }), share({ shared_with_email: "a@x.io" })])).toBe(
      "It disappears for the finance persona and 1 person. No asset changes.",
    );
    expect(deleteReach([share({ everyone: true }), share({ shared_with_email: "a@x.io" }), share({ shared_with_email: "b@x.io" })])).toBe(
      "It disappears for everyone signed in and 2 people. No asset changes.",
    );
  });

  it("names what the reader can do and how the view is laid out", () => {
    expect(youCan(savedView({ permission: "viewer" }))).toBe("View");
    expect(youCan(savedView({ permission: "editor" }))).toBe("Edit filters");
    expect(layoutLabel("board_tag")).toBe("Board by tag");
    expect(sortLabel("name:asc")).toBe("Name");
    expect(sortLabel("weird")).toBe("weird");
    expect(shortDate(new Date().toISOString())).toBe("Today");
  });
});

describe("filtersFromAssets", () => {
  it("turns the Assets page's filters into a view's", () => {
    expect(
      filtersFromAssets({
        scope: "mine",
        search: " churn ",
        contentType: "text/html",
        tag: "finance",
        owners: ["sam@example.com"],
        status: "published",
        verified: true,
        sort: { key: "name", dir: "asc" },
      }),
    ).toEqual({
      scope: "mine",
      q: "churn",
      content_types: ["text/html"],
      tags: ["finance"],
      authors: ["sam@example.com"],
      status: "published",
      verified: true,
    });
    expect(
      filtersFromAssets({ scope: "all", search: "", contentType: "", tag: "", owners: [], status: "", verified: false, sort: { key: "updated_at", dir: "desc" } }),
    ).toEqual({});
  });
});

describe("board columns", () => {
  it("always shows the four status columns with the server's counts", () => {
    const cols = statusColumns(
      runOf([asset("a", { status: { value: "draft", set_by: "", set_at: "" } }), asset("b")], {
        statuses: [
          { value: "draft", count: 6 },
          { value: "none", count: 9 },
        ],
        tags: [],
      }),
    );
    expect(cols.map((c) => [c.label, c.count, c.assets.map((a) => a.id)])).toEqual([
      ["Draft", 6, ["a"]],
      ["Published", 0, []],
      ["Deprecated", 0, []],
      ["No status", 9, ["b"]],
    ]);
  });

  it("puts an asset with two tags in both columns and the rest after", () => {
    const cols = tagColumns(
      runOf([asset("a", { tags: ["finance", "sales"] }), asset("b", { tags: ["ops"] }), asset("c")], {
        statuses: [],
        tags: [
          { value: "finance", count: 1 },
          { value: "sales", count: 1 },
        ],
      }),
    );
    expect(cols.map((c) => [c.label, c.count, c.assets.map((a) => a.id)])).toEqual([
      ["finance", 1, ["a"]],
      ["sales", 1, ["a"]],
      ["Other tags", 2, ["b", "c"]],
    ]);
  });

  it("columns only the view's own tags when it filters on tags", () => {
    const cols = tagColumns(runOf([asset("a", { tags: ["finance"] })], { statuses: [], tags: [{ value: "finance", count: 1 }, { value: "x", count: 4 }] }, { filters: { tags: ["finance"] } }));
    expect(cols.map((c) => c.label)).toEqual(["finance"]);
  });

  it("shows at most twelve tags and no count for untagged assets not all loaded", () => {
    const tags = Array.from({ length: 20 }, (_, i) => ({ value: `t${i}`, count: 20 - i }));
    const cols = tagColumns(runOf([asset("u")], { statuses: [], tags }, {}, 50));
    expect(cols).toHaveLength(MAX_TAG_COLUMNS + 1);
    expect(cols[cols.length - 1]).toMatchObject({ label: "No tag", count: undefined });
  });
});

describe("libraryItemPath", () => {
  it("opens each kind of entry where it lives", () => {
    expect(libraryItemPath({ kind: "view", id: "v1" })).toBe("/views/v1");
    expect(libraryItemPath({ kind: "collection", id: "c1" })).toBe("/collections/c1");
    expect(libraryItemPath({ kind: "asset", id: "a1" })).toBe("/assets/a1");
  });
});

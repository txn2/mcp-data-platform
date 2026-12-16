import { describe, it, expect, vi, afterEach } from "vitest";
import { screen } from "@testing-library/react";
import type { Site } from "@/api/portal/hooks/sites";
import type { SiteContentPages, SitePublished } from "@/api/portal/hooks/siteFiles";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { checksPages, SaveDialog } from "./SiteFileSave";

// #3094: the check before a save renders the content templates with dev's
// records, as the save does. Those pages get their own line and are never
// counted as removed; a page whose record is gone is named as removed; a site
// with no content folder shows what it showed before.

const TEMPLATE = "---\nfor_each: posts\npermalink: /blog/{{ item.slug }}/\n---\n<h1>{{ post.title }}</h1>\n";
const EDITED = TEMPLATE.replace("<h1>", '<h1 class="post-title">');

const blog = {
  name: "acme-blog",
  media: [{ prefix: "/content/", scope: "global", folder: "posts", content: true, created_by: "owner@example.com", created_at: "2026-12-01T00:00:00Z" }],
} as unknown as Site;
const plain = { name: "acme-blog", media: [] } as unknown as Site;

function made(over: Partial<SiteContentPages> = {}): SiteContentPages {
  const pages = Array.from({ length: 25 }, (_, i) => `blog/post-${String(i + 1).padStart(2, "0")}/index.html`);
  return { environment: "dev", collections: ["posts"], templates: ["post.html"], pages, total: pages.length, removed: [], ...over };
}

/** Answers the save check with outputs, and records what was sent. */
function check(outputs: SitePublished["outputs"], changed = 3) {
  const sent: unknown[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_input: string, init?: RequestInit) => {
      sent.push(JSON.parse(String(init?.body)));
      const answer = { environment: "dev", address: "", release: { number: 40 }, outputs_changed: changed, outputs };
      return new Response(JSON.stringify(answer), { status: 200, headers: { "Content-Type": "application/json" } });
    }),
  );
  return sent;
}

function open(site: Site, path = "post.html", draft = EDITED) {
  signIn("owner@example.com", false);
  renderWithQuery(
    <SaveDialog
      site={site}
      path={path}
      loaded={{ base: 40, original: TEMPLATE, contentType: "text/html" }}
      draft={draft}
      onSaved={vi.fn()}
      onRefused={vi.fn()}
      onClose={vi.fn()}
    />,
  );
}

afterEach(() => vi.unstubAllGlobals());

describe("the save check's pages from content (#3094)", () => {
  it("shows the pages made from content on their own line", async () => {
    const sent = check({ added: [], changed: ["index.html"], removed: [], from_content: made() });
    open(blog);
    expect(await screen.findByTestId("pages-change")).toHaveTextContent("3 pages change when this is saved");
    const line = await screen.findByTestId("content-pages");
    expect(line).toHaveTextContent("25 pages from content");
    expect(line).toHaveTextContent("Made from dev’s records in the content folder posts, by post.html. dev serves them as soon as this is saved.");
    expect(line).not.toHaveTextContent("removed");
    expect(sent).toEqual([{ path: "post.html", content: EDITED, base: 40, dry_run: true }]);
  });

  it("names a page whose record is gone as removed", async () => {
    check({ added: [], changed: [], removed: ["blog/old-launch/index.html"], from_content: made({ total: 24, pages: made().pages.slice(1), removed: ["blog/old-launch/index.html"] }) });
    open(blog);
    const line = await screen.findByTestId("content-pages");
    expect(line).toHaveTextContent("24 pages from content · 1 removed");
    expect(line).toHaveTextContent("/blog/old-launch/ is no longer made: its record is gone from dev’s posts folder.");
  });

  it("names several removed pages, the first few of them", async () => {
    const removed = Array.from({ length: 7 }, (_, i) => `blog/gone-${i}/index.html`);
    check({ added: [], changed: [], removed, from_content: made({ collections: ["authors", "posts"], removed }) });
    open(blog);
    const line = await screen.findByTestId("content-pages");
    expect(line).toHaveTextContent("25 pages from content · 7 removed");
    expect(line).toHaveTextContent("/blog/gone-0/, /blog/gone-1/, /blog/gone-2/, /blog/gone-3/, /blog/gone-4/ and 2 more are no longer made: their records are gone from dev’s authors and posts folders.");
  });

  it("shows what it showed before on a site with no content folder", async () => {
    check({ added: [], changed: ["index.html"], removed: [] }, 1);
    open(plain, "_layouts/base.html", "<main>{{ content }}</main>");
    expect(await screen.findByTestId("pages-change")).toHaveTextContent("1 page changes when this is saved");
    expect(screen.queryByTestId("content-pages")).toBeNull();
  });
});

describe("which saves are checked first", () => {
  it("checks a layout always, and a page with front matter on a site with content folders", () => {
    expect(checksPages(plain, "_layouts/base.html", "x")).toBe(true);
    expect(checksPages(plain, "post.html", TEMPLATE)).toBe(false);
    expect(checksPages(blog, "post.html", TEMPLATE)).toBe(true);
    expect(checksPages(blog, "post.html", TEMPLATE.replace(/\n/g, "\r\n"))).toBe(true);
    expect(checksPages(blog, "about.html", "<h1>About</h1>")).toBe(false);
  });
});

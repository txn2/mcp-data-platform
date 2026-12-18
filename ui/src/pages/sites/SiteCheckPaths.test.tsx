import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithQuery } from "@/test/applicationHarness";
import { useAuthStore } from "@/stores/auth";
import type { Site, SiteEnvironment } from "@/api/portal/hooks/sites";
import { pathLines, type PathAnswer, type PathCheck } from "@/api/portal/hooks/sitePaths";
import { CheckPathsDialog } from "./SiteCheckPaths";
import { EnvironmentMenu } from "./SiteEnvironmentMenu";
import { answerWords, checkCSV, countLines } from "./checkPathsFormat";

// #3150: Check addresses, a list of paths checked against an environment.

const at = "2026-12-17T12:00:00Z";

function env(name: string, over: Partial<SiteEnvironment> = {}): SiteEnvironment {
  return {
    name, release: 42, requires_approval: false, who_may_release: "people", public_domains: [], internal_view: false, keep_releases: 50, keep_releases_default: true, releases_kept: 3, updated_at: at,
    ...over,
  };
}

const site = {
  id: "site_1", name: "acme-docs", description: "", owner_email: "owner@example.com", main_environment: "prod",
  environments: [env("dev"), env("prod")], created_by: "owner@example.com", created_at: at, updated_at: at,
  address: "", addresses: {}, pages_addresses: {}, domains: [], permissions: { manage: true, own: true, delete: true },
} as unknown as Site;

const redirect: PathAnswer = { path: "/old/pricing.html", result: "redirect", status: 301, target: "/pricing/", from: "release" };
const notFoundPage: PathAnswer = { path: "/blog/2019/launch/", result: "not_found", status: 404, from: "release" };
const plainNotFound: PathAnswer = { path: "/team/ana.html", result: "not_found", status: 404 };

const answer: PathCheck = {
  environment: "prod", release: 42, checked: 4,
  counts: { page: 1, redirect: 1, not_found: 2 },
  not_pages: [redirect, notFoundPage, plainNotFound],
};

type Sent = { path: string; body: unknown };

function serve(reply: (body: { paths: string[] }) => Response): Sent[] {
  const sent: Sent[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      if (url.pathname.endsWith("/content")) return new Response("/\n# old addresses\n/old/pricing.html\n\n/blog/2019/launch/\n");
      if (url.pathname.startsWith("/api/v1/resources")) {
        return Response.json({ resources: [{ id: "res_1", path: "lists", filename: "old-paths.txt", mime_type: "text/plain", size_bytes: 40 }], total: 1 });
      }
      const body = JSON.parse(String(init?.body)) as { paths: string[] };
      sent.push({ path: url.pathname, body });
      return reply(body);
    }),
  );
  return sent;
}

beforeEach(() => useAuthStore.setState({ user: { email: "owner@example.com", is_admin: false } as never }));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the words of an answer", () => {
  it("reads a list as the server does, and says what each path gets", () => {
    expect(pathLines(" /a \r\n\n# note\n/b")).toEqual(["/a", "/b"]);
    expect(answerWords(redirect).head).toBe("Redirect 301 → /pricing/");
    expect(answerWords(notFoundPage).detail).toBe("Served the site's not-found page (404).");
    expect(answerWords(plainNotFound).detail).toBe("A plain not found (404).");
    expect(answerWords({ path: "/api/x", result: "endpoint" }).head).toBe("An application endpoint");
    expect(countLines({ ...answer, counts: { ...answer.counts, offline: 0, file: 2 } }).map((c) => c.text)).toEqual([
      "1 served as a page", "2 served as another file", "1 redirected", "2 not found",
    ]);
  });

  it("puts every path in the CSV, in the order given, pages included", () => {
    const csv = checkCSV(["/", "/old/pricing.html", "/a,b"], { ...answer, not_pages: [...answer.not_pages, { path: "/a,b", result: "invalid" }] });
    expect(csv).toBe('path,result,status,target\n/,page,200,\n/old/pricing.html,redirect,301,/pricing/\n"/a,b",invalid,,\n');
  });
});

describe("Check addresses (#3150)", () => {
  it("sits in each environment's menu, and not before the environment serves a release", async () => {
    const onAct = vi.fn();
    renderWithQuery(<EnvironmentMenu env={env("prod")} onAct={onAct} />);
    fireEvent.pointerDown(screen.getByRole("button", { name: "More for prod" }), { button: 0, ctrlKey: false });
    fireEvent.click(await screen.findByText("Check addresses"));
    expect(onAct).toHaveBeenCalledWith("check");
  });

  it("checks a pasted list and shows the counts and the paths that are not pages", async () => {
    const sent = serve(() => Response.json(answer));
    renderWithQuery(<CheckPathsDialog site={site} env={env("prod")} onClose={vi.fn()} />);
    expect(screen.getByRole("heading", { name: "Check addresses on prod" })).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Paths, one per line"), { target: { value: "/\n/old/pricing.html\n/blog/2019/launch/\n/team/ana.html" } });
    fireEvent.click(screen.getByRole("button", { name: "Check" }));
    expect(await screen.findByText("4 paths checked on prod")).toBeInTheDocument();
    expect(sent[0]?.path).toBe("/api/v1/portal/sites/acme-docs/environments/prod/check-paths");
    expect(sent[0]?.body).toEqual({ paths: ["/", "/old/pricing.html", "/blog/2019/launch/", "/team/ana.html"] });
    expect(screen.getByText("1 served as a page")).toBeInTheDocument();
    expect(screen.getByText("1 redirected")).toBeInTheDocument();
    expect(screen.getByText("2 not found")).toBeInTheDocument();
    expect(screen.getByText("Redirect 301 → /pricing/")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Download CSV" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Check another list" }));
    expect(screen.getByLabelText("Paths, one per line")).toBeInTheDocument();
  });

  it("checks the paths listed in a resource", async () => {
    const sent = serve(() => Response.json(answer));
    renderWithQuery(<CheckPathsDialog site={site} env={env("prod")} onClose={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Choose a resource" }));
    fireEvent.click(await screen.findByRole("button", { name: "/lists/old-paths.txt" }));
    fireEvent.click(screen.getByRole("button", { name: "Check" }));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.body).toEqual({ paths: ["/", "/old/pricing.html", "/blog/2019/launch/"] });
  });

  it("refuses a list over 5,000 paths without sending it, and shows the server's refusal", async () => {
    const sent = serve(() => Response.json({ detail: "prod serves nothing yet" }, { status: 422 }));
    renderWithQuery(<CheckPathsDialog site={site} env={env("prod")} onClose={vi.fn()} />);
    const many = Array.from({ length: 7412 }, (_, i) => `/p/${i}`).join("\n");
    fireEvent.change(screen.getByLabelText("Paths, one per line"), { target: { value: many } });
    fireEvent.click(screen.getByRole("button", { name: "Check" }));
    expect(await screen.findByText("The list was not checked")).toBeInTheDocument();
    expect(screen.getByText("It has 7,412 paths; one check takes up to 5,000.")).toBeInTheDocument();
    expect(sent).toHaveLength(0);
    fireEvent.change(screen.getByLabelText("Paths, one per line"), { target: { value: "/" } });
    fireEvent.click(screen.getByRole("button", { name: "Check" }));
    expect(await screen.findByText(/serves nothing yet/)).toBeInTheDocument();
  });
});

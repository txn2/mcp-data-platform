import { describe, it, expect, afterEach, beforeEach, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { getResponse } from "msw";
import { handlers } from "@/mocks/handlers";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, type SentRequest } from "@/test/applicationHarness";
import { useAuthStore } from "@/stores/auth";
import type { Certificate, Site, SiteDomain } from "@/api/portal/hooks/sites";
import { SiteDomainsTab } from "./SiteDomains";
import { AdminDomainsPage } from "./AdminDomainsPage";
import { CertificateCell, expiresIn, heldNote } from "./CertificateCell";

// #3114: the certificate each domain serves, Check again, and the
// administrators' list of every domain.

const at = "2026-11-15T12:00:00Z";
const recent = () => new Date(Date.now() - 2 * 60 * 60 * 1000).toISOString();

function dom(hostname: string, environment: string, certificate?: Certificate): SiteDomain {
  return { hostname, environment, public: false, primary: false, mode: "serve", created_by: "jane.doe@example.com", created_at: at, certificate };
}

function site(domains: SiteDomain[], manage = true): Site {
  return {
    id: "site_marketing", name: "marketing", description: "", owner_email: "jane.doe@example.com", main_environment: "prod",
    environments: [
      { name: "dev", release: 1, requires_approval: false, who_may_release: "people", public_domains: [], internal_view: false, keep_releases: 50, keep_releases_default: true, releases_kept: 1, updated_at: at },
      { name: "stage", release: 1, requires_approval: false, who_may_release: "people", public_domains: [], internal_view: false, keep_releases: 50, keep_releases_default: true, releases_kept: 1, updated_at: at },
      { name: "prod", release: 1, requires_approval: false, who_may_release: "people", public_domains: [], internal_view: false, keep_releases: 50, keep_releases_default: true, releases_kept: 1, updated_at: at },
    ],
    created_by: "jane.doe@example.com", created_at: at, updated_at: at,
    address: "https://marketing.pages.example.net", addresses: {}, pages_addresses: {},
    domains, permissions: { manage, own: manage, delete: manage },
  };
}

function serve(): SentRequest[] {
  const sent: SentRequest[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      sent.push({ method: init?.method ?? "GET", path: url.pathname + url.search, body: undefined });
      const res = await getResponse(handlers, new Request(url, init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  return sent;
}

const row = (host: string) => screen.getByText(host).closest("tr")!;

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  cleanup();
});

describe("the Domains tab's Certificate column (#3114)", () => {
  beforeEach(() => {
    resetSitesMock();
    useAuthStore.setState({ user: { email: "jane.doe@example.com", is_admin: false } as never });
  });

  it("shows each state the way the domain serves it", () => {
    // "2 hours ago" reads as yesterday between midnight and 2 a.m., so the clock is held at noon.
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date(2026, 11, 16, 12, 0, 0));
    renderWithQuery(
      <SiteDomainsTab
        site={site([
          dom("example.com", "prod", { state: "issued", issuer: "Let's Encrypt (R11)", not_after: "2027-03-03T08:14:00Z", addresses: ["198.51.100.4"], checked_at: recent() }),
          dom("www.example.com", "prod", { state: "expiring", issuer: "Let's Encrypt (R10)", not_after: "2026-12-22T08:14:00Z", days_left: 6, addresses: ["198.51.100.4"], last_error: "the renewal was refused", checked_at: recent() }),
          dom("go.example.com", "stage", { state: "not_served", addresses: ["203.0.113.9"], expected: ["198.51.100.4"], checked_at: recent() }),
          dom("intranet.example.com", "stage", { state: "private", addresses: ["10.0.4.12"], checked_at: recent() }),
          dom("beta.example.com", "stage"),
        ])}
      />,
    );
    expect(screen.getByRole("columnheader", { name: "Certificate" })).toBeInTheDocument();
    const issued = within(row("example.com"));
    expect(issued.getByText("Issued")).toBeInTheDocument();
    expect(issued.getByText("Let's Encrypt (R11) · expires Mar 3, 2027")).toBeInTheDocument();
    expect(issued.getByText("checked 2 hours ago")).toBeInTheDocument();

    const expiring = within(row("www.example.com"));
    expect(expiring.getByText("Expires in 6 days")).toBeInTheDocument();
    expect(expiring.getByText("the renewal was refused")).toBeInTheDocument();

    expect(within(row("go.example.com")).getByText("Resolves to 203.0.113.9. Site domains point at 198.51.100.4.")).toBeInTheDocument();
    const priv = within(row("intranet.example.com"));
    expect(priv.getByText("Not checked")).toBeInTheDocument();
    expect(priv.getByText(/Resolves to a private address \(10\.0\.4\.12\)\. The platform does not connect/)).toBeInTheDocument();
    expect(within(row("beta.example.com")).getByText("Waiting for the first check")).toBeInTheDocument();
  });

  it("checks again for someone who can edit the site, and says when the next check runs", async () => {
    const sent = serve();
    renderWithQuery(<SiteDomainsTab site={site([dom("go.example.com", "stage")])} />);
    fireEvent.click(within(row("go.example.com")).getByRole("button", { name: "Check again" }));
    await waitFor(() => expect(sent).toContainEqual({ method: "POST", path: "/api/v1/portal/sites/marketing/domains/go.example.com/check", body: undefined }));
    await waitFor(() => expect(within(row("go.example.com")).getByRole("button", { name: "Check again" })).toBeEnabled());

    fireEvent.click(within(row("go.example.com")).getByRole("button", { name: "Check again" }));
    expect(await within(row("go.example.com")).findByText(/^Checked less than a minute ago\. Check again after /)).toBeInTheDocument();
  });

  it("shows a refused check under the row", async () => {
    serve();
    renderWithQuery(<SiteDomainsTab site={site([dom("gone.example.com", "stage")])} />);
    fireEvent.click(within(row("gone.example.com")).getByRole("button", { name: "Check again" }));
    expect(await within(row("gone.example.com")).findByText("no such domain")).toBeInTheDocument();
  });

  it("offers no Check again to someone who only sees the site", () => {
    renderWithQuery(<SiteDomainsTab site={site([dom("go.example.com", "stage")], false)} />);
    expect(within(row("go.example.com")).getByText("Waiting for the first check")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Check again" })).toBeNull();
  });
});

describe("CertificateCell (#3114)", () => {
  it("disables Check again while it runs and keeps the last expiry", () => {
    render(<CertificateCell certificate={{ state: "issued", issuer: "Acme CA", not_after: "2027-03-03T08:14:00Z", addresses: [], checked_at: at }} checking onCheck={vi.fn()} />);
    expect(screen.getAllByText("Checking…")).toHaveLength(2);
    expect(screen.getByRole("button")).toBeDisabled();
    expect(screen.getByText("Acme CA · expires Mar 3, 2027")).toBeInTheDocument();
  });

  it("names an expired certificate and an internal name", () => {
    render(<CertificateCell certificate={{ state: "expired", not_after: "2026-11-01T12:00:00Z", addresses: ["198.51.100.4"], last_error: "the certificate expired on Nov 1", checked_at: at }} error="refused" />);
    expect(screen.getByText("Expired")).toBeInTheDocument();
    expect(screen.getByText("expired Nov 1, 2026")).toBeInTheDocument();
    expect(screen.getByText("refused")).toBeInTheDocument();
    expect(screen.getByText(/^checked [A-Z]/)).toBeInTheDocument();
    cleanup();
    render(<CertificateCell certificate={{ state: "private", addresses: [], checked_at: "nonsense" }} />);
    expect(screen.getByText(/^Resolves to a private address, or is an internal name\. /)).toBeInTheDocument();
  });

  it("words the days left and the held answer", () => {
    expect(expiresIn(0)).toBe("Expires today");
    expect(expiresIn(1)).toBe("Expires in 1 day");
    expect(expiresIn(9)).toBe("Expires in 9 days");
    const cert: Certificate = { state: "issued", addresses: [], checked_at: at };
    expect(heldNote({ hostname: "a.example.com", certificate: cert, checked: false })).toBe("Checked less than a minute ago.");
    expect(heldNote({ hostname: "a.example.com", certificate: cert, checked: false, next_check_at: "2026-12-16T15:21:00Z" })).toMatch(/^Checked less than a minute ago\. Check again after \d{1,2}:21 [AP]M\.$/);
  });
});

describe("Admin › Domains Certificate column (#3114)", () => {
  it("shows each domain's certificate and none for a pages address", async () => {
    serve();
    renderWithQuery(<AdminDomainsPage onNavigate={vi.fn()} />);
    expect(await screen.findByRole("columnheader", { name: "Certificate" })).toBeInTheDocument();
    expect(within(row("example.com")).getByText("Issued")).toBeInTheDocument();
    expect(within(row("www.example.com")).getByText("Expires in 6 days")).toBeInTheDocument();
    expect(within(row("shop.example.com")).getByText("Waiting for the first check")).toBeInTheDocument();
    expect(within(row("marketing.pages.example.net")).queryByTestId("certificate-cell")).toBeNull();
  });
});

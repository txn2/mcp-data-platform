import { describe, it, expect, afterEach, beforeEach, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { getResponse } from "msw";
import { handlers } from "@/mocks/handlers";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn, type SentRequest } from "@/test/applicationHarness";
import type { Site } from "@/api/portal/hooks/sites";
import { SitesSettingsCard } from "@/pages/settings/SitesSettingsCard";
import { AdminDomainsPage } from "./AdminDomainsPage";
import { SiteDomainsTab } from "./SiteDomains";

// #3045: an administrator writes which DNS record a domain needs, and whoever
// adds one reads it where they add it.

const TEXT = "For `www.example.com`, create a **CNAME** to `edge.example.net`.";
const at = "2026-12-13T12:00:00Z";

function site(over: Partial<Site> = {}): Site {
  return {
    id: "s1", name: "marketing", description: "", owner_email: "jane.doe@example.com", main_environment: "prod",
    environments: [], created_by: "jane.doe@example.com", created_at: at, updated_at: at,
    address: "", addresses: {}, pages_addresses: {}, domains: [], permissions: { manage: true, own: true, delete: true }, ...over,
  };
}

const sent: SentRequest[] = [];

beforeEach(() => {
  resetSitesMock();
  sent.length = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      sent.push({ method: init?.method ?? "GET", path: url.pathname, body: typeof init?.body === "string" ? JSON.parse(init.body) : undefined });
      return (await getResponse(handlers, new Request(url, init))) ?? new Response("{}", { status: 404 });
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

async function clearSetting() {
  await fetch("/api/v1/admin/settings/sites", { method: "PUT", body: JSON.stringify({ pages_domain: "pages.example.net", dns_instructions: "" }) });
}

describe("DNS instructions on a site (#3045)", () => {
  it("shows them on a site with no domains, and in Add domain", () => {
    signIn("jane.doe@example.com", false);
    renderWithQuery(<SiteDomainsTab site={site({ dns_instructions: TEXT })} />);
    const panel = screen.getByRole("region", { name: "DNS instructions" });
    expect(within(panel).getByText("CNAME").tagName).toBe("STRONG");
    expect(screen.getByText("No domains")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Add domain" }));
    expect(within(screen.getByRole("dialog")).getByRole("region", { name: "DNS instructions" })).toHaveTextContent("edge.example.net");
  });

  it("with none saved, links an administrator to the setting and tells nobody else", () => {
    signIn("jane.doe@example.com", false);
    const { unmount } = renderWithQuery(<SiteDomainsTab site={site()} />);
    expect(screen.queryByText(/DNS instructions/)).not.toBeInTheDocument();
    unmount();
    signIn("admin@example.com", true);
    renderWithQuery(<SiteDomainsTab site={site()} />);
    expect(screen.getByRole("link", { name: "Add DNS instructions" })).toHaveAttribute("href", expect.stringMatching(/\/admin\/settings\/sites$/));
  });

  it("runs nothing the text carries", () => {
    signIn("jane.doe@example.com", false);
    const hostile = "<script>window.__dns = 1</script>\n\n<img src=x onerror=\"window.__dns = 1\">\n\n[help](javascript:window.__dns=1)";
    const { container } = renderWithQuery(<SiteDomainsTab site={site({ dns_instructions: hostile })} />);
    expect(container.querySelector("script, img")).toBeNull();
    expect(screen.getByText("help").getAttribute("href") ?? "").not.toMatch(/javascript:/i);
    expect((window as unknown as { __dns?: number }).__dns).toBeUndefined();
  });
});

describe("DNS instructions on Admin > Domains (#3045)", () => {
  it("shows them on the page and in its Add domain dialog", async () => {
    signIn("admin@example.com", true);
    renderWithQuery(<AdminDomainsPage onNavigate={vi.fn()} />);
    expect(await screen.findByRole("region", { name: "DNS instructions" })).toHaveTextContent("203.0.113.10");
    fireEvent.click(screen.getByRole("button", { name: "Add domain" }));
    expect(within(screen.getByRole("dialog")).getByRole("region", { name: "DNS instructions" })).toHaveTextContent("203.0.113.10");
  });

  it("links to the setting when none are saved", async () => {
    signIn("admin@example.com", true);
    await clearSetting();
    renderWithQuery(<AdminDomainsPage onNavigate={vi.fn()} />);
    expect(await screen.findByRole("link", { name: "Add DNS instructions" })).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "DNS instructions" })).not.toBeInTheDocument();
  });
});

describe("Sites settings: DNS instructions (#3045)", () => {
  it("previews and saves the text, and says when it is too long", async () => {
    signIn("admin@example.com", true);
    renderWithQuery(<SitesSettingsCard />);
    const field = await screen.findByTestId("dns-instructions");
    fireEvent.change(within(field).getByLabelText("DNS instructions"), { target: { value: "x".repeat(4001) } });
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    expect(await screen.findByText(/DNS instructions can be at most 4,000 characters/)).toBeInTheDocument();
    fireEvent.change(within(field).getByLabelText("DNS instructions"), { target: { value: TEXT } });
    fireEvent.click(within(field).getByRole("button", { name: "Preview" }));
    expect((await within(field).findByText("CNAME")).tagName).toBe("STRONG");
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    await waitFor(() => expect(sent.filter((r) => r.method === "PUT").pop()?.body).toMatchObject({ dns_instructions: TEXT }));
  });

  it("clears the text with an empty save", async () => {
    signIn("admin@example.com", true);
    renderWithQuery(<SitesSettingsCard />);
    const field = await screen.findByTestId("dns-instructions");
    fireEvent.change(within(field).getByLabelText("DNS instructions"), { target: { value: "" } });
    fireEvent.click(within(field).getByRole("button", { name: "Preview" }));
    expect(within(field).getByText("Nothing to preview")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    await waitFor(() => expect(sent.find((r) => r.method === "PUT")?.body).toMatchObject({ dns_instructions: "" }));
  });
});

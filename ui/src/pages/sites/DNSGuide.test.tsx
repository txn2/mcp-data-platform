import { describe, it, expect, afterEach, beforeEach, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import type { Certificate, Site, SiteDomain } from "@/api/portal/hooks/sites";
import { SitesSettingsCard } from "@/pages/settings/SitesSettingsCard";
import { addressProblem, savedAddresses } from "@/pages/settings/SitesDNSFields";
import { AdminDomainsPage } from "./AdminDomainsPage";
import { CertificateCell } from "./CertificateCell";
import { hostnameProblem, isHostname } from "./DNSInstructions";
import { SiteDomainsTab } from "./SiteDomains";
import { serveSites } from "./siteTestServer";

// #3136: DNS instructions filled in for the domain being added, with a prompt
// for a DNS provider's assistant. #3137: Domain addresses, and the certificate
// cell comparing with them only when they are saved.

const at = "2026-12-17T12:00:00Z";
const TEMPLATE = "In {{zone}}, create an **A** record named `{{name}}` to `{{address4}}`.";

function dom(hostname: string, certificate?: Certificate): SiteDomain {
  return { hostname, environment: "prod", public: false, primary: false, mode: "serve", created_by: "jane.doe@example.com", created_at: at, certificate };
}

function site(over: Partial<Site> = {}): Site {
  return {
    id: "s1", name: "marketing", description: "", owner_email: "jane.doe@example.com", main_environment: "prod",
    environments: [{ name: "prod", release: 1, requires_approval: false, who_may_release: "people", public_domains: [], internal_view: false, keep_releases: 50, keep_releases_default: true, releases_kept: 1, updated_at: at }],
    created_by: "jane.doe@example.com", created_at: at, updated_at: at,
    address: "", addresses: {}, pages_addresses: {}, domains: [], permissions: { manage: true, own: true, delete: true }, ...over,
  };
}

async function saveTemplate(addresses: string[] = ["198.51.100.20"]) {
  await fetch("/api/v1/admin/settings/sites", { method: "PUT", body: JSON.stringify({ pages_domain: "pages.example.net", dns_instructions: TEMPLATE, domain_addresses: addresses }) });
}

const notServed = (expected?: string[]): Certificate => ({ state: "not_served", addresses: ["203.0.113.9"], expected, last_error: "The handshake failed.", checked_at: at });

beforeEach(() => resetSitesMock());
afterEach(() => {
  vi.unstubAllGlobals();
  cleanup();
});

describe("the hostname shape (#3136)", () => {
  it("asks for a full hostname, and says nothing of an empty field", () => {
    expect(hostnameProblem("")).toBe("");
    expect(hostnameProblem("shop")).toBe("Enter a full hostname, such as shop.example.com.");
    expect(hostnameProblem("shop example.com")).not.toBe("");
    expect(hostnameProblem("Shop.Example.com.")).toBe("");
    expect(isHostname("shop.example.com")).toBe(true);
    expect(isHostname("shop")).toBe(false);
  });
});

describe("Add domain fills the instructions in (#3136)", () => {
  it("says them in plain words until the hostname is one, then fills them and offers the prompt", async () => {
    const sent = serveSites();
    await saveTemplate();
    signIn("jane.doe@example.com", false);
    const writeText = vi.fn(async () => {});
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    renderWithQuery(<SiteDomainsTab site={site({ dns_instructions: "In your domain, create an **A** record named `the name` to `198.51.100.20`." })} />);
    fireEvent.click(screen.getByRole("button", { name: "Add domain" }));
    const dialog = screen.getByRole("dialog");
    const panel = () => within(dialog).getByRole("region", { name: "DNS instructions" });
    expect(panel()).toHaveTextContent("In your domain, create an A record named the name");
    expect(within(dialog).queryByRole("button", { name: "Copy prompt" })).toBeNull();

    fireEvent.change(within(dialog).getByLabelText("Domain"), { target: { value: "shop" } });
    expect(await within(dialog).findByText("Enter a full hostname, such as shop.example.com.")).toBeInTheDocument();

    fireEvent.change(within(dialog).getByLabelText("Domain"), { target: { value: "shop.client.example" } });
    await waitFor(() => expect(panel()).toHaveTextContent("In client.example, create an A record named shop to 198.51.100.20."));
    expect(within(dialog).queryByText(/Enter a full hostname/)).toBeNull();
    expect(sent.some((r) => r.path === "/api/v1/portal/sites/marketing/dns-instructions?hostname=shop.client.example")).toBe(true);
    fireEvent.click(within(dialog).getByRole("button", { name: "Copy prompt" }));
    expect(await within(dialog).findByRole("button", { name: "Copied" })).toBeInTheDocument();
    expect(writeText).toHaveBeenCalledWith(expect.stringContaining("In client.example, create an **A** record named `shop`"));
  });

  it("shows a domain's own instructions on its row until its certificate is issued", () => {
    serveSites();
    signIn("jane.doe@example.com", false);
    const issued: Certificate = { state: "issued", addresses: ["198.51.100.20"], issuer: "Example CA", checked_at: at };
    renderWithQuery(
      <SiteDomainsTab
        site={site({
          dns_instructions: "x",
          domains: [dom("shop.example.com", notServed()), dom("www.example.com", issued)],
          domain_dns: { "shop.example.com": { dns_instructions: "Create **A** `shop` in example.com.", dns_prompt: "Prompt" } },
          domain_addresses: ["198.51.100.20"],
        })}
      />,
    );
    const shop = screen.getByText("shop.example.com").closest("tr")!;
    expect(within(shop).getByTestId("row-dns")).toHaveTextContent("Create A shop in example.com.");
    expect(within(shop).getByRole("button", { name: "Copy prompt" })).toBeInTheDocument();
    const www = screen.getByText("www.example.com").closest("tr")!;
    expect(within(www).queryByTestId("row-dns")).toBeNull();
  });

  it("fills them in Admin > Domains' Add domain", async () => {
    const sent = serveSites();
    await saveTemplate();
    signIn("admin@example.com", true);
    renderWithQuery(<AdminDomainsPage onNavigate={vi.fn()} />);
    fireEvent.click(await screen.findByRole("button", { name: "Add domain" }));
    const dialog = screen.getByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText("Domain"), { target: { value: "example.org" } });
    await waitFor(() => expect(within(dialog).getByRole("region", { name: "DNS instructions" })).toHaveTextContent("In example.org, create an A record named @ to 198.51.100.20."));
    expect(sent.find((r) => r.method === "POST" && r.path === "/api/v1/admin/sites/dns-instructions")?.body).toEqual({ hostname: "example.org" });
  });
});

describe("the certificate cell and Domain addresses (#3137)", () => {
  it("names where a name not served resolves, and the Domain addresses only when the server compared them", () => {
    const { rerender } = render(<CertificateCell certificate={notServed(["198.51.100.20", "2001:db8::20"])} />);
    expect(screen.getByText("Resolves to 203.0.113.9. Site domains point at 198.51.100.20 or 2001:db8::20.")).toBeInTheDocument();
    rerender(<CertificateCell certificate={notServed()} />);
    expect(screen.getByText("Resolves to 203.0.113.9.")).toBeInTheDocument();
    rerender(<CertificateCell certificate={{ state: "expired", addresses: ["198.51.100.20"], checked_at: at }} />);
    expect(screen.getByText("Resolves to 198.51.100.20.")).toBeInTheDocument();
  });

  it("says nothing of addresses on an issued certificate", () => {
    render(<CertificateCell certificate={{ state: "issued", addresses: ["203.0.113.9"], expected: ["198.51.100.20"], issuer: "Example CA", checked_at: at }} addressesHint />);
    expect(screen.queryByText(/Resolves to/)).toBeNull();
    expect(screen.queryByRole("link", { name: "Set Domain addresses" })).toBeNull();
  });

  it("offers the setting where asked, on a domain not served", () => {
    render(<CertificateCell certificate={notServed()} addressesHint />);
    expect(screen.getByRole("link", { name: "Set Domain addresses" })).toHaveAttribute("href", expect.stringMatching(/\/admin\/settings\/sites$/));
  });

  it("reads an address, refuses a hostname, and saves each address once", () => {
    expect(addressProblem("198.51.100.20")).toBe("");
    expect(addressProblem("2001:db8::20")).toBe("");
    expect(addressProblem("")).toBe("");
    expect(addressProblem("edge.example.net")).toBe("Enter an IP address, not a hostname.");
    expect(addressProblem("300.1.1.1")).not.toBe("");
    expect(savedAddresses([" 198.51.100.20 ", "", "198.51.100.20", "2001:db8::20"])).toEqual(["198.51.100.20", "2001:db8::20"]);
  });

  it("edits the Domain addresses in Admin > Settings > Sites and previews the text filled in", async () => {
    const sent = serveSites();
    signIn("admin@example.com", true);
    renderWithQuery(<SitesSettingsCard />);
    const field = await screen.findByTestId("domain-addresses");
    fireEvent.click(within(field).getByRole("button", { name: "Add address" }));
    fireEvent.change(within(field).getByLabelText("Domain address 1"), { target: { value: "edge.example.net" } });
    expect(within(field).getByText("Enter an IP address, not a hostname.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Save/ })).toBeDisabled();
    fireEvent.change(within(field).getByLabelText("Domain address 1"), { target: { value: "198.51.100.20" } });

    const dns = screen.getByTestId("dns-instructions");
    fireEvent.change(within(dns).getByLabelText("DNS instructions"), { target: { value: TEMPLATE } });
    expect(within(dns).getByRole("table", { name: "Placeholders" })).toHaveTextContent("{{zone}}");
    fireEvent.click(within(dns).getByRole("button", { name: "Preview" }));
    fireEvent.change(within(dns).getByLabelText("Preview for"), { target: { value: "www.example.com" } });
    await waitFor(() => expect(within(dns).getByTestId("dns-preview")).toHaveTextContent("In example.com, create an A record named www to 198.51.100.20."));
    expect(sent.filter((r) => r.path === "/api/v1/admin/sites/dns-instructions").pop()?.body).toEqual({ hostname: "www.example.com", text: TEMPLATE, domain_addresses: ["198.51.100.20"] });

    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    await waitFor(() => expect(sent.filter((r) => r.method === "PUT").pop()?.body).toMatchObject({ domain_addresses: ["198.51.100.20"], dns_instructions: TEMPLATE }));
    fireEvent.click(within(field).getByRole("button", { name: "Remove domain address 1" }));
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    await waitFor(() => expect(sent.filter((r) => r.method === "PUT").pop()?.body).toMatchObject({ domain_addresses: [] }));
  });
});

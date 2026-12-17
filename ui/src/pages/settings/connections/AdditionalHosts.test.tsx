import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { ApiGatewayConfigForm } from "./ApiGatewayConfigForm";
import { AdditionalHosts, hostProblem, internal, baseHost, MAX_ADDITIONAL_HOSTS } from "./AdditionalHosts";

// An API connection's additional hosts (#3130): the editor shows the list,
// adds and removes hosts, and says what is wrong with an entry in the words
// the platform refuses it with.

afterEach(cleanup);

function wrap(node: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={client}>{node}</QueryClientProvider>;
}

const base = { base_url: "https://invoices.example.com" };

describe("AdditionalHosts", () => {
  it("shows the stored hosts in the API connection form", () => {
    render(
      wrap(
        <ApiGatewayConfigForm
          config={{ ...base, additional_hosts: ["payouts.example.com", "disputes.example.com"] }}
          onChange={vi.fn()}
          connectionName="payments"
          isCreate={false}
        />,
      ),
    );
    expect(screen.getByText("Additional hosts")).toBeInTheDocument();
    expect(screen.getByLabelText("Additional host 1")).toHaveValue("payouts.example.com");
    expect(screen.getByLabelText("Additional host 2")).toHaveValue("disputes.example.com");
    expect(screen.getByText(/One sign-in and one stored secret serve/)).toBeInTheDocument();
  });

  it("adds, edits and removes a host, and clears the key when none is left", () => {
    const onChange = vi.fn();
    const { rerender } = render(<AdditionalHosts config={base} onChange={onChange} />);
    expect(screen.queryByText(/One sign-in/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Add host/ }));
    expect(onChange).toHaveBeenLastCalledWith({ ...base, additional_hosts: [""] });

    rerender(<AdditionalHosts config={{ ...base, additional_hosts: [""] }} onChange={onChange} />);
    fireEvent.change(screen.getByLabelText("Additional host 1"), { target: { value: "payouts.example.com" } });
    expect(onChange).toHaveBeenLastCalledWith({ ...base, additional_hosts: ["payouts.example.com"] });

    rerender(<AdditionalHosts config={{ ...base, additional_hosts: ["payouts.example.com"] }} onChange={onChange} />);
    fireEvent.click(screen.getByRole("button", { name: "Remove payouts.example.com" }));
    expect(onChange).toHaveBeenLastCalledWith(base);
  });

  it("stops at ten hosts", () => {
    const full = Array.from({ length: MAX_ADDITIONAL_HOSTS }, (_, i) => `h${i}.example.com`);
    render(<AdditionalHosts config={{ ...base, additional_hosts: full }} onChange={vi.fn()} />);
    expect(screen.getByRole("button", { name: /Add host/ })).toBeDisabled();
  });

  it("says what is wrong with an entry under it", () => {
    render(
      <AdditionalHosts
        config={{ ...base, additional_hosts: ["https://payouts.example.com", "*.example.com"] }}
        onChange={vi.fn()}
      />,
    );
    expect(screen.getByLabelText("Additional host 1")).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByText("Enter a hostname only, without https://, a port or a path.")).toBeInTheDocument();
    expect(screen.getByText("Wildcards are not allowed. List each host.")).toBeInTheDocument();
  });
});

describe("hostProblem", () => {
  const b = "invoices.example.com";
  it.each([
    ["payouts.example.com", null],
    ["", null],
    ["https://payouts.example.com", "without https://"],
    ["payouts.example.com/v2", "without https://"],
    ["*.example.com", "Wildcards"],
    ["payouts.example.com:8443", "Remove the port"],
    ["me@payouts.example.com", "user name"],
    ["pay_outs.example.com", "not a hostname"],
    ["invoices.example.com", "base URL’s host already"],
    ["10.0.0.7", "private address"],
    ["billing.internal", "private address"],
  ])("%s", (host, want) => {
    const got = hostProblem(host, b, []);
    if (want === null) expect(got).toBeNull();
    else expect(got).toContain(want);
  });

  it("finds a host listed twice", () => {
    expect(hostProblem("A.example.com", b, ["a.example.com"])).toContain("listed twice");
  });

  it("allows an internal host when the base host is internal", () => {
    expect(hostProblem("127.0.0.1", "localhost", [])).toBeNull();
    expect(hostProblem("::1", "localhost", [])).toBeNull();
  });
});

describe("internal and baseHost", () => {
  it.each([
    ["localhost", true],
    ["172.20.1.1", true],
    ["192.168.0.4", true],
    ["169.254.169.254", true],
    ["100.64.0.1", true],
    ["fd00::1", true],
    ["8.8.8.8", false],
    ["api.example.com", false],
  ])("%s", (host, want) => {
    expect(internal(host)).toBe(want);
  });

  it("reads the base URL's host", () => {
    expect(baseHost("https://API.example.com:8443/v1")).toBe("api.example.com");
    expect(baseHost("https://[::1]:8443")).toBe("::1");
    expect(baseHost("not a url")).toBe("");
    expect(baseHost(undefined)).toBe("");
  });
});

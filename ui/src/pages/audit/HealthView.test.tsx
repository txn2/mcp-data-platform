import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithQuery } from "@/test/applicationHarness";
import { SitesPage } from "@/pages/sites/SitesPage";
import { serveSites } from "@/pages/sites/siteTestServer";
import { HealthView } from "./HealthView";
import { slowest } from "./ReplicaTrafficCard";

// #3046: each replica's site traffic is on the Dashboard's Health tab, beside
// the nodes' own metrics and apart from them.

const totals = (requests: number, p95: number) => ({
  requests,
  classes: { "2xx": requests, "3xx": 0, "4xx": 0, "5xx": 3 },
  p50_ms: 20,
  p95_ms: p95,
  p99_ms: p95 * 2,
});

interface Answers {
  /** What the replicas route answers for a range, or its failure. */
  replicas: (range: string) => unknown;
  replicasStatus?: number;
  /** The metrics backend's answer: not configured, or down. */
  metricsStatus?: number;
}

function serve({ replicas, replicasStatus = 200, metricsStatus = 503 }: Answers): string[] {
  const asked: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string) => {
      const url = new URL(input, window.location.origin);
      asked.push(url.pathname + url.search);
      if (url.pathname.endsWith("/sites/traffic/replicas"))
        return new Response(JSON.stringify(replicas(url.searchParams.get("range") ?? "")), { status: replicasStatus });
      if (metricsStatus !== 200) return new Response(JSON.stringify({ detail: "metrics backend not configured" }), { status: metricsStatus });
      if (url.pathname.endsWith("query_range")) return new Response(JSON.stringify({ status: "success", data: { resultType: "matrix", result: [] } }), { status: 200 });
      return new Response(
        JSON.stringify({ status: "success", data: { resultType: "vector", result: [{ metric: { pod: "platform-a" }, value: [1_700_000_000, "7200"] }] } }),
        { status: 200 },
      );
    }),
  );
  return asked;
}

const TWO = (range: string) => ({
  range,
  recording: true,
  replicas: [
    { instance: "platform-a:8080", ...totals(range === "7d" ? 9000 : 1200, 910) },
    { instance: "platform-b:8080", ...totals(1300, 190) },
    { instance: "platform-c:8080", ...totals(1250, 185) },
  ],
});

afterEach(() => vi.unstubAllGlobals());

const card = async () => (await screen.findByRole("heading", { name: "Site traffic by replica" })).closest("section, [data-slot=card]") as HTMLElement;

describe("the Health tab (#3046)", () => {
  it("shows each replica's figures with no metrics backend, and marks the slowest", async () => {
    const asked = serve({ replicas: TWO });
    renderWithQuery(<HealthView />);
    expect(await screen.findByText("Node metrics unavailable", {}, { timeout: 5000 })).toBeInTheDocument();
    const slow = await screen.findByRole("row", { name: /platform-a:8080/ });
    expect(slow).toHaveTextContent("Slowest");
    expect(slow).toHaveTextContent("1,200");
    expect(slow).toHaveTextContent("910 ms");
    expect(screen.getByRole("row", { name: /platform-b:8080/ })).not.toHaveTextContent("Slowest");
    expect(screen.getByText("Requests to sites, across every site. MCP and API gateway calls are not counted.")).toBeInTheDocument();
    expect(screen.queryByText(/X-Platform-Instance/)).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "7d" }));
    await waitFor(() => expect(screen.getByRole("row", { name: /platform-a:8080/ })).toHaveTextContent("9,000"));
    expect(asked.some((p) => p.endsWith("/admin/sites/traffic/replicas?range=7d"))).toBe(true);
  });

  it("says when site traffic is not recorded and links to the setting", async () => {
    serve({ replicas: (range) => ({ range, recording: false, replicas: [] }) });
    const onNavigate = vi.fn();
    renderWithQuery(<HealthView onNavigate={onNavigate} />);
    expect(await screen.findByText(/Site traffic is not being recorded/)).toBeInTheDocument();
    expect(screen.queryByText(/No replica has answered/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("link", { name: "Settings > Sites" }));
    expect(onNavigate).toHaveBeenCalledWith("/admin/settings/sites");
  });

  it("says when no replica answered a site request in the range", async () => {
    serve({ replicas: (range) => ({ range, recording: true, replicas: [] }) });
    renderWithQuery(<HealthView />);
    expect(await screen.findByText("No replica has answered a site request in this range.")).toBeInTheDocument();
    expect(screen.queryByText(/not being recorded/)).not.toBeInTheDocument();
  });

  it("keeps the nodes when the replicas fail to load", async () => {
    serve({ replicas: () => ({ detail: "the traffic store is down" }), replicasStatus: 500, metricsStatus: 200 });
    renderWithQuery(<HealthView />);
    expect(await screen.findByText("1 reporting · per-node runtime health")).toBeInTheDocument();
    expect(await within(await card()).findByText("the traffic store is down", {}, { timeout: 5000 })).toBeInTheDocument();
  });

  it("calls a replica slowest only when it stands out", () => {
    expect(slowest([{ instance: "a", p95_ms: 40 }, { instance: "b", p95_ms: 45 }])).toBe("");
    expect(slowest([{ instance: "a", p95_ms: 40 }, { instance: "b", p95_ms: 45 }, { instance: "c", p95_ms: 120 }])).toBe("c");
    expect(slowest([{ instance: "a", p95_ms: 40 }])).toBe("");
  });

  it("is not on the Sites page, which does not ask for it", async () => {
    const sent = serveSites();
    renderWithQuery(<SitesPage onNavigate={vi.fn()} />);
    await waitFor(() => expect(sent.some((r) => r.path.includes("/portal/sites"))).toBe(true));
    await screen.findAllByText("marketing");
    expect(screen.queryByText(/Replica/)).not.toBeInTheDocument();
    expect(sent.some((r) => r.path.includes("/traffic/replicas"))).toBe(false);
  });
});

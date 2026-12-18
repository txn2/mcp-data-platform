import { describe, it, expect } from "vitest";
import { render, screen } from "@testing-library/react";

import type { EffectiveConnection } from "@/api/admin/types";
import { StatementLimitsCard } from "./StatementLimitsCard";

function appdb(over: Partial<EffectiveConnection> = {}): EffectiveConnection {
  return {
    kind: "appdb",
    name: "orders-db",
    connection: "orders-db",
    source: "database",
    tools: [],
    statement_timeout_seconds: 30,
    statement_timeout_source: "default",
    max_rows: 1000,
    max_rows_source: "default",
    ...over,
  };
}

describe("StatementLimitsCard (#3165)", () => {
  it("shows the default limits and the setting that changes the timeout", () => {
    render(<StatementLimitsCard connection={appdb()} />);

    expect(screen.getByRole("heading", { name: "Statement limits" })).toBeInTheDocument();
    expect(screen.getByText("30 seconds")).toBeInTheDocument();
    expect(screen.getByText("Default. Change it with Statement timeout.")).toBeInTheDocument();
    expect(screen.getByText("1,000")).toBeInTheDocument();
    expect(screen.getByText("Default")).toBeInTheDocument();
  });

  it("says when each limit is set on the connection", () => {
    render(
      <StatementLimitsCard
        connection={appdb({
          statement_timeout_seconds: 120,
          statement_timeout_source: "connection",
          max_rows: 25,
          max_rows_source: "connection",
        })}
      />,
    );

    expect(screen.getByText("2 minutes")).toBeInTheDocument();
    expect(screen.getByText("Statement timeout on this connection")).toBeInTheDocument();
    expect(screen.getByText("25")).toBeInTheDocument();
    expect(screen.getByText("Row cap on this connection")).toBeInTheDocument();
    expect(screen.queryByText(/^Default/)).not.toBeInTheDocument();
  });

  it.each([
    [1, "1 second"],
    [60, "1 minute"],
    [90, "90 seconds"],
    [600, "10 minutes"],
  ])("reads %d seconds as %s", (seconds, want) => {
    render(<StatementLimitsCard connection={appdb({ statement_timeout_seconds: seconds })} />);
    expect(screen.getByText(want)).toBeInTheDocument();
  });

  it("shows nothing for a connection that reports no limits", () => {
    const { container } = render(
      <StatementLimitsCard
        connection={appdb({ statement_timeout_seconds: undefined, max_rows: undefined })}
      />,
    );
    expect(container).toBeEmptyDOMElement();
  });
});

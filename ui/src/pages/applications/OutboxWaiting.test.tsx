import { describe, it, expect } from "vitest";
import { render, screen } from "@testing-library/react";
import { OutboxWaiting } from "./ApplicationParts";

// A webhook source saved disabled until a release creates its table (#3152).
describe("OutboxWaiting", () => {
  it("names the environment whose first release it waits for", () => {
    render(<OutboxWaiting wait={{ table: "orders_prod.signups_outbox", environment: "prod", released: false }} />);
    const w = screen.getByTestId("source-waiting");
    expect(w.textContent).toContain("Waiting for prod's first release");
    expect(w.textContent).toContain(
      "Outbox orders_prod.signups_outbox. Saved disabled. The outbox is checked and the source enabled by the release that creates the table.",
    );
  });

  it("waits for its table once that environment has released", () => {
    render(<OutboxWaiting wait={{ table: "orders_prod.signups_outbox", environment: "prod", released: true }} />);
    expect(screen.getByTestId("source-waiting").textContent).toContain("Waiting for its table");
  });
});

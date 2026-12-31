import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import type { Amount, Budget, Log, Logged } from "@/api/portal/hooks/logs";
import { BudgetBar, LoggedFigure } from "./Figures";
import { isLogged, nameOf, sayLogged, sayTotals } from "./logWords";

const amount = (text: string, value: number): Amount => ({ field: "f", label: "Hours", type: "duration", text, value });
const budget = (part: Partial<Budget>): Budget => ({ attribute: "a.b", label: "Hours budget", of: "epic", budget: amount("2h", 120), used: amount("0m", 0), percent: 0, ...part });
const logged = (part: Partial<Logged> = {}): Logged => ({ log: "time", label: "Time", count: 3, totals: [amount("5h", 300)], ...part });

describe("what is logged, in words", () => {
  it("is the budget where there is one, else the totals, else how many entries", () => {
    expect(sayLogged([logged({ budget: budget({ used: amount("5h", 300), over: amount("3h", 180), percent: 250 }) })])).toBe("5h of 2h, 3h over");
    expect(sayLogged([logged()])).toBe("Time: 5h");
    expect(sayLogged([logged({ totals: [] })])).toBe("Time: 3 entries");
    expect(sayLogged([logged(), logged({ log: "calls", label: "Calls", count: 1, totals: [] })])).toBe("Time: 5h, Calls: 1 entry");
    expect(sayLogged([])).toBe("");
    expect(sayLogged()).toBe("");
  });

  it("does not add two currencies together", () => {
    expect(sayTotals({ count: 2, totals: [amount("185.00 USD", 185), amount("60.50 EUR", 60.5)] })).toBe("185.00 USD · 60.50 EUR");
  });

  it("names a person who left by the address, and nobody at all as unknown", () => {
    expect(nameOf({ email: "omar@example.com", name: "" })).toBe("omar@example.com");
    expect(nameOf({ email: "", name: "" })).toBe("Unknown");
  });

  it("is offered only on what the log is for, in projects where it is on", () => {
    const log = { on: ["work_item"], every_project: false, projects: ["p1"] } as unknown as Log;
    expect([isLogged(log, "work_item", "p1"), isLogged(log, "work_item", "p2"), isLogged(log, "epic", "p1")]).toEqual([true, false, false]);
  });
});

describe("the bar of a budget", () => {
  it("is full when more is used, and says so to who cannot see it", () => {
    render(<BudgetBar budget={budget({ used: amount("5h", 300), over: amount("3h", 180), percent: 250 })} />);
    const bar = screen.getByRole("img", { name: "Hours budget: 250 percent used" });
    expect(bar.firstElementChild).toHaveStyle({ width: "100%" });
    expect(screen.getByText("3h over")).toBeInTheDocument();
  });

  it("with nothing used yet has all of it left", () => {
    render(<BudgetBar budget={budget({ left: amount("2h", 120) })} />);
    expect(screen.getByText("2h left")).toBeInTheDocument();
  });

  it("is absent, with everything else, where there is neither a budget nor an entry", () => {
    const { container } = render(<LoggedFigure logged={[logged({ count: 0, totals: [] })]} />);
    expect(container).toBeEmptyDOMElement();
  });
});

import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { portalNavItems } from "./navItems";
import { PhoneBar, Rail } from "./Rail";

const FIVE = ["/", "/feedback", "/work", "/projects", "/assets", "/resources"];
const badges = { "/feedback": { count: 2, label: "2 items need your attention" }, "/knowledge": { count: 4, label: "4 insights to review" } };
const show = (chosen: string[], at = "/") =>
  render(<Rail sections={portalNavItems} at={at} badges={badges} isAdmin={false} open={null} onOpen={vi.fn()} onGo={vi.fn()} chosen={chosen} bare={false} onBare={vi.fn()} />);
const named = (name: string) => screen.queryByRole("button", { name });

describe("what waits in a section that is not in the bar (#3641)", () => {
  it("shows on More, and only there", () => {
    show(FIVE);
    expect(named("More, 4 insights to review")).toBeInTheDocument();
    expect(named("Inbox, 2 items need your attention")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Knowledge/ })).toBeNull();
  });

  it.each([[[...FIVE, "/knowledge"], "/"], [FIVE, "/knowledge/pages"]])("shows on Knowledge while it is in the bar", (chosen, at) => {
    show(chosen, at);
    expect(named("Knowledge, 4 insights to review")).toBeInTheDocument();
    expect(named("More")).toBeInTheDocument();
  });
});

describe("the bar on a phone", () => {
  const phone = (sections = portalNavItems) =>
    render(<PhoneBar sections={sections} at="/work" badges={{ ...badges, "/work": { count: 3, label: "3 work items overdue or due today" } }} open={null} onOpen={vi.fn()} onGo={vi.fn()} />);
  const names = () => screen.getAllByRole("button").map((b) => b.getAttribute("aria-label") ?? b.textContent!.replace(/^\d+/, ""));

  it("has four buttons, and on More the numbers of what is behind it (#3768)", () => {
    phone();
    expect(names().map((n) => n.split(/[ ,]/)[0])).toEqual(["Home", "Chat", "Assets", "More"]);
    expect(screen.getByRole("button", { name: /^More ?, 2 items need your attention, 4 insights to review, 3 work items overdue or due today$/ })).toHaveTextContent("9");
  });

  it("has no Chat for a person from outside", () => {
    phone(portalNavItems.filter((s) => !["/work", "/chat", "/projects"].includes(s.path)));
    expect(names().map((n) => n.split(/[ ,]/)[0])).toEqual(["Home", "Assets", "More"]);
  });
});

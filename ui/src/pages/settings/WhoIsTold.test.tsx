import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";
import { useState } from "react";
import type { AlertRecipients, RecipientsView } from "@/api/admin/hooks";

const h = vi.hoisted(() => ({
  view: undefined as RecipientsView | undefined,
  channels: [] as { name: string; kind: string; enabled: boolean; mode?: string }[],
  asked: [] as unknown[],
}));

vi.mock("@/api/admin/hooks", async (orig) => ({
  ...(await orig<typeof import("@/api/admin/hooks")>()),
  useAlertRecipients: (to: AlertRecipients) => {
    h.asked.push(to);
    return { data: h.view };
  },
  useNotificationChannels: () => ({ data: { channels: h.channels, kinds: [] }, isLoading: false }),
}));

import { WhoIsTold, channelDetail, channelText, peopleText } from "./WhoIsTold";

const NONE: AlertRecipients = { people: [], personas: [], channels: [] };

function view(over: Partial<RecipientsView> = {}): RecipientsView {
  return {
    people: [],
    channels: 0,
    persona_options: [
      { name: "analyst", display_name: "Analyst", people: 24 },
      { name: "data-engineer", display_name: "Data engineer", people: 0 },
      { name: "admin", display_name: "admin", people: 2 },
    ],
    unknown_personas: [],
    empty_personas: [],
    unknown_channels: [],
    disabled_channels: [],
    no_account: [],
    ...over,
  };
}

// Holder keeps the value as a card does, so a change is rendered back.
function Holder({ start = NONE, onChange, ownerNote }: { start?: AlertRecipients; onChange?: (v: AlertRecipients) => void; ownerNote?: string }) {
  const [value, setValue] = useState(start);
  return (
    <WhoIsTold
      value={value}
      ownerNote={ownerNote}
      channelsHelp="Posted once when it starts and once when it clears."
      onChange={(v) => {
        setValue(v);
        onChange?.(v);
      }}
    />
  );
}

beforeEach(() => {
  h.view = view();
  h.channels = [];
  h.asked = [];
});

afterEach(cleanup);

describe("WhoIsTold (#2909)", () => {
  it("says nobody is told when nothing is chosen", () => {
    render(<Holder />);
    expect(screen.getByRole("group", { name: "Who is told" })).toBeInTheDocument();
    expect(screen.getByTestId("told-summary")).toHaveTextContent("Nobody is told. Add a persona, a person or a channel.");
  });

  it("says nothing about nobody when someone is always told", () => {
    render(<Holder ownerNote="The automation's owner is always told." />);
    expect(screen.getByText("The automation's owner is always told.")).toBeInTheDocument();
    expect(screen.queryByTestId("told-summary")).toBeNull();
  });

  it("adds a persona from the list, by Enter or by picking, with its member count", () => {
    const changed = vi.fn();
    render(<Holder onChange={changed} />);
    const input = screen.getByRole("combobox", { name: "Add a persona" });
    fireEvent.focus(input);
    expect(screen.getByRole("option", { name: /Analyst \(analyst\)/ })).toHaveTextContent("24 people");
    fireEvent.change(input, { target: { value: "anal" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(changed).toHaveBeenLastCalledWith({ people: [], personas: ["analyst"], channels: [] });
    expect(screen.getByRole("button", { name: "Remove analyst" })).toBeInTheDocument();
    fireEvent.focus(input);
    fireEvent.mouseDown(screen.getByRole("option", { name: /admin/ }));
    expect(changed).toHaveBeenLastCalledWith({ people: [], personas: ["analyst", "admin"], channels: [] });
    // A chosen persona is not offered again.
    fireEvent.focus(input);
    expect(screen.queryByRole("option", { name: /Analyst/ })).toBeNull();
  });

  it("says a deleted persona is sent nothing and an empty one tells nobody yet", () => {
    h.view = view({ unknown_personas: ["gone"], empty_personas: ["data-engineer"] });
    render(<Holder start={{ people: [], personas: ["gone", "data-engineer"], channels: [] }} />);
    expect(screen.getByText("gone: this persona was deleted. Remove it; nothing is sent to it.")).toBeInTheDocument();
    expect(screen.getByText("no members yet")).toBeInTheDocument();
    expect(screen.getByText("data-engineer: nobody in it is told until someone holds it.")).toBeInTheDocument();
  });

  it("adds a person by Enter, comma or leaving the field, and refuses what is not an address", () => {
    const changed = vi.fn();
    render(<Holder onChange={changed} />);
    const input = screen.getByRole("textbox", { name: "Add a person" });
    fireEvent.change(input, { target: { value: "not an address" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(screen.getByText("Enter an address, such as ops@example.com.")).toBeInTheDocument();
    expect(input).toHaveAttribute("aria-invalid", "true");
    expect(changed).not.toHaveBeenCalled();

    fireEvent.change(input, { target: { value: " Ops@Example.com " } });
    fireEvent.keyDown(input, { key: "," });
    expect(changed).toHaveBeenLastCalledWith({ people: ["ops@example.com"], personas: [], channels: [] });
    expect(screen.queryByText(/Enter an address/)).toBeNull();

    fireEvent.change(input, { target: { value: "lead@example.com" } });
    fireEvent.blur(input);
    expect(changed).toHaveBeenLastCalledWith({ people: ["ops@example.com", "lead@example.com"], personas: [], channels: [] });

    fireEvent.click(screen.getByRole("button", { name: "Remove ops@example.com" }));
    expect(changed).toHaveBeenLastCalledWith({ people: ["lead@example.com"], personas: [], channels: [] });
  });

  it("says an address with no account gets email only", () => {
    h.view = view({ people: ["oncall@partner.example.org"], no_account: ["oncall@partner.example.org"] });
    render(<Holder start={{ people: ["oncall@partner.example.org"], personas: [], channels: [] }} />);
    expect(screen.getByText("oncall@partner.example.org: no account here, so this address gets email only.")).toBeInTheDocument();
  });

  it("lists channels by name, offers no turned-off one, and keeps a deleted one to remove", () => {
    h.channels = [
      { name: "ops-email", kind: "email", enabled: true, mode: "daily" },
      { name: "Alerts", kind: "slack", enabled: true },
      { name: "pager", kind: "webhook", enabled: false },
    ];
    const changed = vi.fn();
    render(<Holder start={{ people: [], personas: [], channels: ["zz-gone", "aa-gone"] }} onChange={changed} />);
    const boxes = screen.getAllByRole("checkbox").map((b) => b.getAttribute("aria-label"));
    // #2389: the list reads in name order, case aside, and missing ones follow in name order.
    expect(boxes).toEqual(["Post to Alerts", "Post to ops-email", "Post to pager", "Post to aa-gone", "Post to zz-gone"]);
    expect(screen.getByLabelText("Post to pager")).toBeDisabled();
    expect(screen.getAllByText("This channel was deleted. Remove it; nothing is sent to it.")).toHaveLength(2);
    expect(screen.getByText("Posted once when it starts and once when it clears.")).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText("Post to Alerts"));
    expect(changed).toHaveBeenLastCalledWith({ people: [], personas: [], channels: ["zz-gone", "aa-gone", "Alerts"] });
    fireEvent.click(screen.getByLabelText("Post to zz-gone"));
    expect(changed).toHaveBeenLastCalledWith({ people: [], personas: [], channels: ["aa-gone", "Alerts"] });
  });

  it("says where channels come from when there are none", () => {
    render(<Holder />);
    expect(screen.getByText("No channels yet. Add one in Notification Channels to post this alert to it.")).toBeInTheDocument();
  });

  it("counts who is told today from the server's resolution, and names them on request", () => {
    const people = Array.from({ length: 9 }, (_, i) => `p${i}@example.com`);
    h.view = view({ people, channels: 1 });
    render(<Holder start={{ people: [], personas: ["analyst"], channels: ["Alerts"] }} />);
    expect(h.asked[h.asked.length - 1]).toEqual({ people: [], personas: ["analyst"], channels: ["Alerts"] });
    expect(screen.getByTestId("told-summary")).toHaveTextContent("9 people and 1 channel are told today.");
    fireEvent.click(screen.getByRole("button", { name: "Show who" }));
    expect(screen.getByText("p0@example.com")).toBeInTheDocument();
    expect(screen.getByText("p6@example.com")).toBeInTheDocument();
    expect(screen.queryByText("p7@example.com")).toBeNull();
    expect(screen.getByText("and 2 more")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Hide who" }));
    expect(screen.queryByText("p0@example.com")).toBeNull();
  });

  it("says which kind of a person's email settings the alert follows", () => {
    render(<Holder />);
    expect(screen.getByText("Each person gets an Inbox row, and email by their own settings for Alerts.")).toBeInTheDocument();
    cleanup();
    render(<WhoIsTold value={NONE} kind="Connections" onChange={() => {}} />);
    expect(screen.getByText("Each person gets an Inbox row, and email by their own settings for Connections.")).toBeInTheDocument();
  });

  it("changes nothing when read-only", () => {
    h.channels = [{ name: "Alerts", kind: "slack", enabled: true }];
    render(<WhoIsTold value={{ people: ["a@example.com"], personas: ["analyst"], channels: ["Alerts"] }} onChange={vi.fn()} disabled />);
    expect(screen.getByRole("combobox", { name: "Add a persona" })).toBeDisabled();
    expect(screen.getByRole("textbox", { name: "Add a person" })).toBeDisabled();
    expect(screen.getByLabelText("Post to Alerts")).toBeDisabled();
    expect(screen.getByRole("button", { name: "Remove analyst" })).toBeDisabled();
  });
});

describe("WhoIsTold wording", () => {
  it("counts in the singular and plural", () => {
    expect(peopleText(1)).toBe("1 person");
    expect(peopleText(0)).toBe("0 people");
    expect(channelText(1)).toBe("1 channel");
    expect(channelText(3)).toBe("3 channels");
  });

  it("names a channel's kind, its digest and whether it is turned off", () => {
    expect(channelDetail({ name: "a", kind: "slack", enabled: true } as never)).toBe("Slack");
    expect(channelDetail({ name: "a", kind: "email", enabled: true, mode: "daily" } as never)).toBe("Email list, daily digest");
    expect(channelDetail({ name: "a", kind: "webhook", enabled: false } as never)).toBe("Incoming webhook, disabled in Channels");
  });
});

import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { GeneralFeedbackView } from "@/api/admin/types";

const save = vi.fn();
let view: GeneralFeedbackView;

vi.mock("@/api/admin/hooks", async (orig) => ({
  ...(await orig<typeof import("@/api/admin/hooks")>()),
  // Who the list tells, resolved as the server would (#2909).
  useAlertRecipients: (to: { people: string[]; personas: string[]; channels: string[] }) => ({
    data: {
      people: [...to.people, ...(to.personas.includes("admin") ? ["admin@example.com", "ops@example.com"] : [])],
      channels: to.channels.length,
      persona_options: view.persona_options,
      unknown_personas: [],
      empty_personas: view.persona_options.filter((p) => to.personas.includes(p.name) && p.people === 0).map((p) => p.name),
      unknown_channels: [],
      disabled_channels: [],
      no_account: [],
    },
  }),
  useGeneralFeedback: () => ({ data: view, isLoading: false, error: null, refetch: vi.fn() }),
  useSetGeneralFeedback: () => ({ mutate: save, isPending: false }),
  useNotificationChannels: () => ({ data: { channels: [{ name: "data-team", enabled: true }] }, isLoading: false }),
}));

import { GeneralFeedbackCard } from "./GeneralFeedbackCard";

const base: GeneralFeedbackView = {
  recipients: { people: [], personas: ["admin"], channels: [] },
  acknowledge_author: false,
  people: ["admin@example.com", "ops@example.com"],
  persona_options: [
    { name: "admin", display_name: "Administrator", people: 2 },
    { name: "analyst", display_name: "Data Analyst", people: 24 },
  ],
  warnings: [],
};

describe("GeneralFeedbackCard (#2603)", () => {
  beforeEach(() => {
    save.mockReset();
    view = { ...base };
  });

  it("says how many people a new post reaches and lists them on request", () => {
    render(<GeneralFeedbackCard isReadOnly={false} />);
    expect(screen.getByText("General feedback")).toBeInTheDocument();
    expect(screen.getByText("Default")).toBeInTheDocument();
    expect(screen.getByText("2 people", { selector: "strong" })).toBeInTheDocument();
    expect(screen.queryByText("ops@example.com")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show who" }));
    expect(screen.getByText("ops@example.com")).toBeInTheDocument();
  });

  it("saves the personas, people, channels and acknowledgement it is given", () => {
    render(<GeneralFeedbackCard isReadOnly={false} />);
    const persona = screen.getByLabelText("Add a persona");
    fireEvent.change(persona, { target: { value: "analyst" } });
    fireEvent.keyDown(persona, { key: "Enter" });
    const person = screen.getByLabelText("Add a person");
    fireEvent.change(person, { target: { value: "requests@example.com" } });
    fireEvent.keyDown(person, { key: "Enter" });
    fireEvent.click(screen.getByRole("checkbox", { name: "Post to data-team" }));
    fireEvent.click(screen.getByRole("checkbox", { name: /Tell the author it was received/ }));
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    expect(save).toHaveBeenCalledWith(
      {
        recipients: { people: ["requests@example.com"], personas: ["admin", "analyst"], channels: ["data-team"] },
        acknowledge_author: true,
      },
      expect.anything(),
    );
  });

  it("warns when the saved list reaches nobody, naming the persona with no people", () => {
    view = {
      ...base,
      people: [],
      persona_options: [{ name: "admin", display_name: "Administrator", people: 0 }],
      warnings: ["reaches_nobody"],
      updated_by: "admin@example.com",
      updated_at: "2026-11-10T12:00:00Z",
    };
    render(<GeneralFeedbackCard isReadOnly={false} />);
    expect(screen.getByText("A new post reaches nobody.")).toBeInTheDocument();
    expect(screen.getByText(/Administrator has no people with an address/)).toBeInTheDocument();
    expect(screen.getByText(/admin: nobody in it is told until someone holds it/)).toBeInTheDocument();
    expect(screen.queryByText("Default")).toBeNull();
  });

  it("is read-only when the settings cannot be written", () => {
    render(<GeneralFeedbackCard isReadOnly />);
    expect(screen.getByLabelText("Add a persona")).toBeDisabled();
    expect(screen.queryByRole("button", { name: /Save/ })).toBeNull();
  });
});

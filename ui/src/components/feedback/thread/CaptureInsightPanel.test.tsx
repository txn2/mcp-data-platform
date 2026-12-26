import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

const mutate = vi.fn();
let state: { isPending: boolean; isError: boolean; error: Error | null };

vi.mock("@/api/portal/hooks", () => ({
  useCaptureThreadInsight: () => ({ mutate, ...state }),
}));

import { CaptureInsightPanel } from "./CaptureInsightPanel";

const longText = "a".repeat(4357);
const onClose = vi.fn();
const show = (text: string) => render(<CaptureInsightPanel threadId="t1" text={text} onClose={onClose} />);
const button = () => screen.getByRole("button", { name: "Send to Knowledge" });
const field = () => screen.getByLabelText<HTMLTextAreaElement>("What was learned?");

beforeEach(() => {
  mutate.mockClear();
  onClose.mockClear();
  state = { isPending: false, isError: false, error: null };
});

describe("CaptureInsightPanel", () => {
  it("starts with what was said, and sends the text as it stands in the box", () => {
    show("a correction worth keeping");
    expect(field()).toHaveValue("a correction worth keeping");
    fireEvent.click(button());
    expect(mutate).toHaveBeenCalledWith({ threadId: "t1", content: "a correction worth keeping" }, expect.anything());
  });

  it("keeps the whole text over the limit, says why and blocks the sending", () => {
    show(longText);
    expect(field()).toHaveValue(longText);
    expect(screen.getByText("4,357 of 4,000")).toBeInTheDocument();
    expect(screen.getByText("357 too many. Shorten it to send it.")).toBeInTheDocument();
    expect(button()).toBeDisabled();
    fireEvent.submit(field().closest("form")!);
    expect(mutate).not.toHaveBeenCalled();
  });

  it("sends the shortened text", () => {
    show(longText);
    fireEvent.change(field(), { target: { value: "the part worth keeping" } });
    fireEvent.click(button());
    expect(mutate).toHaveBeenCalledWith({ threadId: "t1", content: "the part worth keeping" }, expect.anything());
  });

  it("blocks text under the minimum, so an empty field never means the server's own choice", () => {
    show(longText);
    fireEvent.change(field(), { target: { value: "" } });
    expect(screen.getByText("Write at least 10 characters.")).toBeInTheDocument();
    expect(button()).toBeDisabled();
  });

  it("disables the field while it is sent, and says so", () => {
    state = { isPending: true, isError: false, error: null };
    show("a correction worth keeping");
    expect(field()).toBeDisabled();
    expect(screen.getByRole("button", { name: "Sending…" })).toBeInTheDocument();
  });

  it("shows the server's message for a refusal and keeps the text", () => {
    state = { isPending: false, isError: true, error: new Error("content must be at most 4000 characters (got 4357)") };
    show("a correction worth keeping");
    expect(screen.getByRole("alert")).toHaveTextContent("content must be at most 4000 characters (got 4357)");
    expect(field()).toHaveValue("a correction worth keeping");
  });

  it("closes on Cancel", () => {
    show("a correction worth keeping");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onClose).toHaveBeenCalled();
  });
});

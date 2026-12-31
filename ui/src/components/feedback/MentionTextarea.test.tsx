import { useState } from "react";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { screen, fireEvent, act } from "@testing-library/react";

import { signIn } from "@/test/applicationHarness";
import { renderWithQuery as render } from "@/test/serve";

vi.mock("@/api/portal/hooks", () => ({
  useMentionCandidates: vi.fn(),
  useMentionEligibility: vi.fn(() => ({})),
  useDirectoryNames: vi.fn(() => ({ "marcus.johnson@example.com": "Marcus Johnson" })),
}));

import { COMPOSER_MAX_HEIGHT_PX, MentionTextarea } from "./MentionTextarea";
import { useMentionCandidates, useMentionEligibility } from "@/api/portal/hooks";

const mockCandidates = vi.mocked(useMentionCandidates);
const mockEligibility = vi.mocked(useMentionEligibility);

const target = { type: "asset", id: "a1" } as const;

const marcus = {
  email: "marcus.johnson@example.com",
  first_name: "Marcus",
  last_name: "Johnson",
  confirmed: true,
};

// Controlled wrapper: the composer is a controlled input, so the test holds the
// value the way the real forms do.
function Harness({ initial = "" }: { initial?: string }) {
  const [value, setValue] = useState(initial);
  return <MentionTextarea target={target} value={value} onChange={setValue} aria-label="Reply" tools />;
}

// The picker opens off a debounced query, so tests advance timers after typing.
function typeInto(text: string, caret = text.length) {
  const box = screen.getByLabelText("Reply");
  fireEvent.change(box, { target: { value: text, selectionStart: caret } });
  act(() => {
    vi.advanceTimersByTime(200);
  });
  return box;
}

afterEach(() => {
  vi.useRealTimers();
});

beforeEach(() => {
  signIn("sarah.chen@example.com", false);
  vi.useFakeTimers();
  mockCandidates.mockReturnValue({ data: { candidates: [marcus] } } as never);
  mockEligibility.mockReturnValue({});
});

describe("MentionTextarea", () => {
  it("offers audience candidates once an @ is typed", () => {
    render(<Harness />);
    expect(screen.queryByRole("listbox")).not.toBeInTheDocument();

    typeInto("cc @mar");
    expect(screen.getByRole("listbox")).toBeInTheDocument();
    expect(screen.getByText("Marcus Johnson")).toBeInTheDocument();
  });

  it("inserts the chosen person as a @local(domain) token", () => {
    render(<Harness />);
    typeInto("cc @mar");
    fireEvent.click(screen.getByText("Marcus Johnson"));

    expect(screen.getByLabelText("Reply")).toHaveValue("cc @marcus.johnson(example.com) ");
    expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  });

  it("picks the highlighted suggestion on Enter", () => {
    render(<Harness />);
    const box = typeInto("@mar");
    fireEvent.keyDown(box, { key: "Enter" });

    expect(box).toHaveValue("@marcus.johnson(example.com) ");
  });

  it("closes the picker on Escape without inserting", () => {
    render(<Harness />);
    const box = typeInto("@mar");
    fireEvent.keyDown(box, { key: "Escape" });

    expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
    expect(box).toHaveValue("@mar");
  });

  it("does not open the picker inside an email address", () => {
    render(<Harness />);
    typeInto("write to bob@exa");
    expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  });

  it("marks someone in the audience as being notified", () => {
    mockEligibility.mockReturnValue({ "marcus.johnson@example.com": true });
    render(<Harness initial="@marcus.johnson(example.com) please review" />);

    expect(screen.getByText(/Notifying marcus.johnson@example.com/)).toBeInTheDocument();
  });

  // The decision on a name outside the audience is to accept the comment and
  // deliver nothing, so the composer has to say so before the comment is sent.
  it("warns that someone outside the audience will not be notified", () => {
    mockEligibility.mockReturnValue({ "outsider@example.com": false });
    render(<Harness initial="@outsider(example.com) take a look" />);

    expect(screen.getByText(/not on the list of people this item is shared with and will not be notified\. Share the item with them first\./)).toBeInTheDocument();
    expect(screen.getByText(/Share the item with them first/)).toBeInTheDocument();
  });

  // Mentioning yourself notifies nobody, and the server drops it, so the
  // composer must not claim the author lacks access to their own item.
  it("says nothing about a mention of the author themselves", () => {
    mockEligibility.mockReturnValue({});
    render(<Harness initial="@sarah.chen(example.com) note to self" />);

    expect(screen.queryByText(/not on the list of people this item is shared with and will not be notified\. Share the item with them first\./)).not.toBeInTheDocument();
    expect(screen.queryByText(/Notifying/)).not.toBeInTheDocument();
    expect(mockEligibility).toHaveBeenCalledWith(expect.anything(), []);
  });

  it("says nothing about delivery while eligibility is unknown", () => {
    mockEligibility.mockReturnValue({ "marcus.johnson@example.com": undefined });
    render(<Harness initial="@marcus.johnson(example.com) hi" />);

    expect(screen.queryByText(/Notifying/)).not.toBeInTheDocument();
    expect(screen.queryByText(/does not have access/)).not.toBeInTheDocument();
  });
});

describe("MentionTextarea preview (#2214)", () => {
  beforeEach(() => {
    mockCandidates.mockReturnValue({ data: { candidates: [] } } as unknown as ReturnType<typeof useMentionCandidates>);
  });

  it("shows the body as it will read, with a deliverable mention as a chip, and goes back to writing", () => {
    mockEligibility.mockReturnValue({ "marcus.johnson@example.com": true });
    render(<Harness initial={"**Done**, @marcus.johnson(example.com)"} />);
    fireEvent.click(screen.getByRole("button", { name: "Preview" }));
    const preview = screen.getByTestId("comment-preview");
    expect(preview.querySelector("strong")).toHaveTextContent("Done");
    expect(screen.getByText("@Marcus Johnson")).toBeInTheDocument();
    expect(screen.getByLabelText("Reply")).not.toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Write" }));
    expect(screen.queryByTestId("comment-preview")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Reply")).toBeVisible();
  });

  it("says that there is nothing to see yet", () => {
    render(<Harness />);
    fireEvent.click(screen.getByRole("button", { name: "Preview" }));
    expect(screen.getByTestId("comment-preview")).toHaveTextContent("Nothing to show yet.");
  });
});

// #2513: the composer for a new thread and a reply.
describe("MentionTextarea as the composer", () => {
  function FormHarness({ onSubmit }: { onSubmit: () => void }) {
    const [value, setValue] = useState("");
    return (
      <form
        onSubmit={(e) => {
          e.preventDefault();
          onSubmit();
        }}
      >
        <MentionTextarea target={target} value={value} onChange={setValue} aria-label="Reply" />
      </form>
    );
  }

  it("starts at four rows and is full width", () => {
    render(<Harness />);
    const box = screen.getByLabelText("Reply");
    expect(box).toHaveAttribute("rows", "4");
    expect(box.className).toContain("w-full");
  });

  // Whoever types on at once would otherwise write at the end of the text.
  it("has the cursor where a key or a button leaves it before the next letter is typed", () => {
    render(<Harness initial={"- Turn the key\n- Count the float"} />);
    const box = screen.getByLabelText<HTMLTextAreaElement>("Reply");
    const at = () => [box.selectionStart, box.selectionEnd];
    box.setSelectionRange(14, 14);
    fireEvent.keyDown(box, { key: "Enter" });
    expect(box).toHaveValue("- Turn the key\n- \n- Count the float");
    expect(at()).toEqual([17, 17]);
    fireEvent.click(screen.getByRole("button", { name: "Bold" }));
    expect(box).toHaveValue("- Turn the key\n- **bold words**\n- Count the float");
    expect(at()).toEqual([19, 29]);
    expect(box).toHaveFocus();
  });

  it("submits its form on Cmd+Enter and on Ctrl+Enter, and Enter alone does not", () => {
    const onSubmit = vi.fn();
    render(<FormHarness onSubmit={onSubmit} />);
    const box = screen.getByLabelText("Reply");
    fireEvent.keyDown(box, { key: "Enter" });
    expect(onSubmit).not.toHaveBeenCalled();
    fireEvent.keyDown(box, { key: "Enter", metaKey: true });
    fireEvent.keyDown(box, { key: "Enter", ctrlKey: true });
    expect(onSubmit).toHaveBeenCalledTimes(2);
  });

  it("sends on Ctrl+Enter even while the mention picker is open", () => {
    const onSubmit = vi.fn();
    render(<FormHarness onSubmit={onSubmit} />);
    const box = typeInto("cc @mar");
    expect(screen.getByRole("listbox")).toBeInTheDocument();
    fireEvent.keyDown(box, { key: "Enter", ctrlKey: true });
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });

  // jsdom has no layout, so the content height is stubbed: the box takes the
  // height of its content up to the cap, then holds the cap and scrolls.
  it("grows with its content up to the cap, then scrolls", () => {
    let content = 96;
    const scroll = vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockImplementation(() => content);
    const offset = vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(() => 2);
    try {
      render(<Harness />);
      const box = screen.getByLabelText("Reply");
      expect(box.style.height).toBe("98px");
      expect(box.style.overflowY).toBe("hidden");

      content = 200;
      fireEvent.change(box, { target: { value: "a\nb\nc\nd\ne\nf\ng" } });
      expect(box.style.height).toBe("202px");

      content = COMPOSER_MAX_HEIGHT_PX + 100;
      fireEvent.change(box, { target: { value: "a\n".repeat(40) } });
      expect(box.style.height).toBe(`${COMPOSER_MAX_HEIGHT_PX}px`);
      expect(box.style.overflowY).toBe("auto");
    } finally {
      scroll.mockRestore();
      offset.mockRestore();
    }
  });
});

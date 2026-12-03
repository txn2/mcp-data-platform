import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import type { AssetMarkEvent } from "@/api/portal/types";

// The Published version menu and note (#2510). The hooks are stubbed so each
// test states what the server answered and reads what the page sends.

const calls: { name: string; args: unknown }[] = [];
const server: { answer: Record<string, unknown>; fail: boolean; pending: boolean } = { answer: {}, fail: false, pending: false };
const errors: Record<string, Error | null> = {};

function mutation(name: string) {
  return () => ({
    mutate: (args: unknown, opts?: { onSuccess?: (r: unknown) => void }) => {
      calls.push({ name, args });
      if (server.fail) {
        errors[name] = new Error("refused");
        return;
      }
      opts?.onSuccess?.(server.answer);
    },
    reset: () => {
      errors[name] = null;
    },
    get isPending() {
      return server.pending;
    },
    get error() {
      return errors[name] ?? null;
    },
  });
}

vi.mock("@/api/portal/hooks/publishedVersion", async (orig) => ({
  ...(await orig<typeof import("@/api/portal/hooks/publishedVersion")>()),
  usePublishVersion: mutation("publish"),
  usePublishLatest: mutation("latest"),
  useStopPinning: mutation("stop"),
}));

import { PublishedVersionMenu, PublishedVersionNote, publishedSentence, type PublishedAsset } from "./PublishedVersion";
import { describeMarkEvent } from "./AssetMarksSidebar";

const pinned: PublishedAsset = { id: "a1", current_version: 5, published_version: 3 };

// A Radix menu opens on pointerdown with the primary button, not on click.
function openMenu() {
  fireEvent.pointerDown(screen.getByTestId("asset-published-menu"), { button: 0, ctrlKey: false, pointerType: "mouse" });
}

beforeEach(() => {
  calls.length = 0;
  server.answer = {};
  server.fail = false;
  server.pending = false;
  for (const k of Object.keys(errors)) errors[k] = null;
});

describe("Published version menu", () => {
  it("names the published version and offers this version, the latest and Stop pinning", () => {
    render(<PublishedVersionMenu asset={pinned} viewing={4} />);
    expect(screen.getByTestId("asset-published-menu")).toHaveTextContent("Published: v3");
    openMenu();
    expect(screen.getByRole("menuitem", { name: /Publish version 4/ })).toHaveTextContent("The version you are viewing");
    expect(screen.getByRole("menuitem", { name: /Publish latest/ })).toHaveTextContent("Version 5, the newest");
    expect(screen.getByRole("menuitem", { name: /Stop pinning/ })).not.toHaveAttribute("aria-disabled");
    expect(screen.getByTestId("asset-published-summary")).toHaveTextContent(
      "Readers see version 3. You and other editors keep working on newer versions.",
    );
  });

  it("publishes the version on screen and says what readers now see, and the status it set", () => {
    server.answer = { id: "a1", current_version: 5, published_version: 4, status: { value: "published" } };
    render(<PublishedVersionMenu asset={pinned} viewing={4} />);
    openMenu();
    fireEvent.click(screen.getByRole("menuitem", { name: /Publish version 4/ }));
    expect(calls).toEqual([{ name: "publish", args: { id: "a1", version: 4 } }]);
    expect(screen.getByTestId("asset-published-result")).toHaveTextContent("Readers now see version 4. Status set to Published.");
  });

  it("publishes the latest, and offers no separate item for the version on screen when it is the newest", () => {
    server.answer = { id: "a1", current_version: 5, published_version: 5, status: { value: "deprecated" } };
    render(<PublishedVersionMenu asset={{ ...pinned, status: { value: "deprecated", set_by: "a", set_at: "" } }} viewing={5} />);
    openMenu();
    expect(screen.queryByRole("menuitem", { name: /Publish version/ })).toBeNull();
    fireEvent.click(screen.getByRole("menuitem", { name: /Publish latest/ }));
    expect(calls).toEqual([{ name: "latest", args: "a1" }]);
    expect(screen.getByTestId("asset-published-result")).toHaveTextContent(/^Readers now see version 5\.$/);
  });

  it("marks the published version as chosen and the latest as nothing to do when they are the same", () => {
    render(<PublishedVersionMenu asset={{ ...pinned, published_version: 5 }} viewing={5} />);
    openMenu();
    expect(screen.getByRole("menuitem", { name: /Publish latest/ })).toHaveAttribute("aria-disabled", "true");
  });

  it("offers no Stop pinning on an asset that is not pinned, and says readers see the newest", () => {
    render(<PublishedVersionMenu asset={{ id: "a1", current_version: 5 }} viewing={5} />);
    expect(screen.getByTestId("asset-published-menu")).toHaveTextContent("Published version");
    openMenu();
    expect(screen.getByRole("menuitem", { name: /Stop pinning/ })).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("asset-published-summary")).toHaveTextContent("Not pinned: readers see the newest version.");
  });

  it("asks before it stops pinning, then says readers see each new version", () => {
    server.answer = { id: "a1", current_version: 5 };
    render(<PublishedVersionMenu asset={pinned} viewing={5} />);
    openMenu();
    fireEvent.click(screen.getByRole("menuitem", { name: /Stop pinning/ }));
    const dialog = screen.getByRole("dialog", { name: "Stop pinning version 3?" });
    expect(dialog).toHaveTextContent("Readers will see version 5 now, and every version saved after it.");
    fireEvent.click(within(dialog).getByRole("button", { name: "Stop pinning" }));
    expect(calls).toEqual([{ name: "stop", args: "a1" }]);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByTestId("asset-published-result")).toHaveTextContent("Readers now see each new version as soon as it is saved.");
  });

  it("says why it offers nothing on an asset whose application release sets its version", () => {
    render(<PublishedVersionMenu asset={{ ...pinned, released_version: 2 }} viewing={5} />);
    expect(screen.getByTestId("asset-published-menu")).toHaveTextContent("Published version");
    openMenu();
    expect(screen.queryAllByRole("menuitem")).toHaveLength(0);
    expect(screen.getByTestId("asset-published-released")).toHaveTextContent(
      "This asset's version is set by its application's release. Readers see version 2 until the application's next release.",
    );
  });

  it("says a failed publish left readers where they were, and tries again", () => {
    server.fail = true;
    render(<PublishedVersionMenu asset={pinned} viewing={5} />);
    openMenu();
    fireEvent.click(screen.getByRole("menuitem", { name: /Publish latest/ }));
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("Version 5 could not be published. Readers still see version 3.");
    server.fail = false;
    fireEvent.click(within(alert).getByRole("button", { name: "Try again" }));
    expect(calls.map((c) => c.name)).toEqual(["latest", "latest"]);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("says a failed publish of an unpinned asset left readers on the newest", () => {
    server.fail = true;
    render(<PublishedVersionMenu asset={{ id: "a1", current_version: 5 }} viewing={4} />);
    openMenu();
    fireEvent.click(screen.getByRole("menuitem", { name: /Publish version 4/ }));
    expect(screen.getByRole("alert")).toHaveTextContent("Version 4 could not be published. Readers still see the newest version.");
  });

  it("shows the stop's failure in its dialog", () => {
    server.fail = true;
    render(<PublishedVersionMenu asset={pinned} viewing={5} />);
    openMenu();
    fireEvent.click(screen.getByRole("menuitem", { name: /Stop pinning/ }));
    const dialog = screen.getByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Stop pinning" }));
    expect(within(dialog).getByRole("alert")).toHaveTextContent("refused");
  });

  it("says a publish is in progress and holds the menu", () => {
    const { rerender } = render(<PublishedVersionMenu asset={pinned} viewing={5} />);
    openMenu();
    server.pending = true;
    fireEvent.click(screen.getByRole("menuitem", { name: /Publish latest/ }));
    rerender(<PublishedVersionMenu asset={pinned} viewing={5} />);
    expect(screen.getByRole("status")).toHaveTextContent("Publishing version 5…");
    expect(screen.getByTestId("asset-published-menu")).toBeDisabled();
  });
});

describe("Published version note", () => {
  it("tells an editor on the newest which version readers see, opens it and publishes the latest", () => {
    const onView = vi.fn();
    render(<PublishedVersionNote asset={pinned} viewing={5} onViewVersion={onView} />);
    const note = screen.getByTestId("asset-published-note");
    expect(note).toHaveTextContent("You are viewing version 5. Readers see version 3, the published version.");
    fireEvent.click(within(note).getByRole("button", { name: "View version 3" }));
    expect(onView).toHaveBeenCalledWith(3);
    fireEvent.click(within(note).getByRole("button", { name: "Publish latest" }));
    expect(calls).toEqual([{ name: "latest", args: "a1" }]);
  });

  it("offers no Publish latest on an older version, and no link where the page shows no history", () => {
    const { rerender } = render(<PublishedVersionNote asset={pinned} viewing={4} onViewVersion={vi.fn()} />);
    expect(screen.queryByRole("button", { name: "Publish latest" })).toBeNull();
    rerender(<PublishedVersionNote asset={pinned} viewing={5} />);
    expect(screen.queryByRole("button", { name: /View version/ })).toBeNull();
    expect(screen.getByRole("button", { name: "Publish latest" })).toBeInTheDocument();
  });

  it("tells an editor on the published version how many are newer and opens the newest", () => {
    const onView = vi.fn();
    const { rerender } = render(<PublishedVersionNote asset={pinned} viewing={3} onViewVersion={onView} />);
    expect(screen.getByTestId("asset-published-note")).toHaveTextContent(
      "You are viewing version 3, the published version. There are 2 newer versions.",
    );
    fireEvent.click(screen.getByRole("button", { name: "View latest" }));
    expect(onView).toHaveBeenCalledWith(null);
    rerender(<PublishedVersionNote asset={{ ...pinned, published_version: 4 }} viewing={4} onViewVersion={onView} />);
    expect(screen.getByTestId("asset-published-note")).toHaveTextContent("There is 1 newer version.");
  });

  it("says nothing on an asset not pinned behind its newest, or set by a release", () => {
    const { container, rerender } = render(<PublishedVersionNote asset={{ id: "a1", current_version: 5 }} viewing={5} />);
    expect(container).toBeEmptyDOMElement();
    rerender(<PublishedVersionNote asset={{ ...pinned, published_version: 5 }} viewing={5} />);
    expect(container).toBeEmptyDOMElement();
    rerender(<PublishedVersionNote asset={{ ...pinned, released_version: 2 }} viewing={5} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("says a failed Publish latest left readers on the published version", () => {
    server.fail = true;
    const { rerender } = render(<PublishedVersionNote asset={pinned} viewing={5} />);
    fireEvent.click(screen.getByRole("button", { name: "Publish latest" }));
    rerender(<PublishedVersionNote asset={pinned} viewing={5} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Version 5 could not be published. Readers still see version 3.");
  });
});

describe("history and sentences", () => {
  it("says when a publish set the status, and not when it was already Published", () => {
    const pub = { value: "published" as const, set_by: "a", set_at: "" };
    expect(publishedSentence({}, { current_version: 5, published_version: 3, status: pub })).toBe(
      "Readers now see version 3. Status set to Published.",
    );
    expect(publishedSentence({ status: pub }, { current_version: 5, published_version: 3, status: pub })).toBe("Readers now see version 3.");
  });

  it("describes each published-version change in the status history", () => {
    const e = (x: Partial<AssetMarkEvent>): AssetMarkEvent => ({ kind: "published", actor: "a", at: "", ...x });
    expect(describeMarkEvent(e({ to: "3" }))).toBe("Published version 3");
    expect(describeMarkEvent(e({ from: "3", to: "5" }))).toBe("Published version 3 → 5");
    expect(describeMarkEvent(e({ from: "5" }))).toBe("Stopped pinning version 5");
  });
});

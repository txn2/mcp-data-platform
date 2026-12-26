import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { Thread } from "@/api/portal/types";

let external = false;
const mutate = vi.fn();
vi.mock("@/api/portal/hooks", () => ({
  useUpdateThread: () => ({ mutate, isPending: false, isError: false }),
}));
vi.mock("@/hooks/usePortalAccess", () => ({
  usePortalAccess: () => ({ external }),
}));

import { ThreadHeader } from "./ThreadHeader";

const thread = { id: "t1", kind: "correction", status: "open", visibility: "internal" } as Thread;
type Over = Partial<Parameters<typeof ThreadHeader>[0]>;
const show = (over: Over = {}) => render(<ThreadHeader thread={thread} mayModerate onBack={vi.fn()} onDelete={vi.fn<() => void>()} {...over} />);
const openMore = () => fireEvent.pointerDown(screen.getByRole("button", { name: "More actions for this thread" }), { button: 0, ctrlKey: false, pointerType: "mouse" });
const item = (name: RegExp) => screen.queryByRole("menuitem", { name });

beforeEach(() => {
  external = false;
  mutate.mockReset();
});

describe("ThreadHeader", () => {
  it("names the kind and says where it stands", () => {
    show();
    expect(screen.getByRole("heading", { name: "Correction" })).toBeInTheDocument();
    expect(screen.getByText("Open")).toBeInTheDocument();
  });

  it("asks before visitors can read a thread, and does not ask to hide it again", () => {
    const { unmount } = show({ messages: 4 });
    openMore();
    fireEvent.click(item(/Show to visitors/)!);
    expect(screen.getByRole("dialog")).toHaveTextContent("Anyone with a link to this item will be able to read all 4 messages");
    expect(mutate).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Show to visitors" }));
    expect(mutate).toHaveBeenCalledWith({ id: "t1", visibility: "shared" }, expect.anything());
    unmount();
    show({ thread: { ...thread, visibility: "shared" } });
    openMore();
    fireEvent.click(item(/Hide from visitors/)!);
    expect(mutate).toHaveBeenLastCalledWith({ id: "t1", visibility: "internal" }, expect.anything());
  });

  it("says whether it must be closed, and deletes, from the menu", () => {
    const onDelete = vi.fn<() => void>();
    show({ onDelete });
    openMore();
    fireEvent.click(item(/Require resolution/)!);
    expect(mutate).toHaveBeenCalledWith({ id: "t1", requires_resolution: true }, expect.anything());
    openMore();
    fireEvent.click(item(/Delete/)!);
    expect(onDelete).toHaveBeenCalled();
  });

  it("offers an external moderator no choice of who sees it", () => {
    external = true;
    show();
    openMore();
    expect(item(/visitors/)).toBeNull();
    expect(item(/Delete/)).toBeInTheDocument();
  });

  it("offers no menu to someone who only reads", () => {
    show({ mayModerate: false, onDelete: undefined });
    expect(screen.queryByRole("button", { name: "More actions for this thread" })).toBeNull();
  });

  // #2705: on a phone's sheet the row also closes the panel. The handle above
  // it changes the size.
  it("closes the panel from a sheet", () => {
    const onClose = vi.fn();
    show({ sheet: { size: "full", setSize: vi.fn() }, onClose });
    fireEvent.click(screen.getByRole("button", { name: "Close feedback" }));
    expect(onClose).toHaveBeenCalled();
  });
});

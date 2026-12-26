import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";

import { Toasts } from "@/components/ui/toast";
import { hushToast } from "@/lib/toast";
import { threadHandlers } from "@/mocks/handlers/threads";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { serve, type SentRequest, renderWithQuery } from "@/test/serve";
import { signIn } from "@/test/applicationHarness";
import { http, HttpResponse } from "msw";
import { ThreadDetail } from "../ThreadDetail";

// Deleting a conversation or a message, and bringing it back (#3307, #3308).

let sent: SentRequest[];
beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  sent = serve(...threadHandlers, ...sharedHandlers);
});
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
});

const show = (id: string) => {
  const onDeleted = vi.fn();
  renderWithQuery(<><ThreadDetail threadId={id} canModerate onBack={vi.fn()} onDeleted={onDeleted} /><Toasts /></>);
  return onDeleted;
};
const chooseDelete = async (menu: RegExp) => {
  fireEvent.pointerDown((await screen.findAllByRole("button", { name: menu }))[0]!, { button: 0, ctrlKey: false, pointerType: "mouse" });
  fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
};
const of = (method: string) => sent.filter((r) => r.method === method).map((r) => r.path);

it("deletes the conversation at once, and brings it back", async () => {
  const onDeleted = show("thr-week");
  await chooseDelete(/^More actions for this thread$/);
  await waitFor(() => expect(onDeleted).toHaveBeenCalled());
  expect(of("DELETE")).toEqual(["/api/v1/portal/threads/thr-week"]);
  expect(await screen.findByText("Conversation deleted")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Undo" }));
  expect(await screen.findByText("Conversation restored")).toBeInTheDocument();
});

it("says so when the server refuses, and stays", async () => {
  serve(http.delete("/api/v1/portal/threads/:id", () => HttpResponse.json({ detail: "the database did not answer" }, { status: 500 })), ...threadHandlers);
  const onDeleted = show("thr-week");
  await chooseDelete(/^More actions for this thread$/);
  expect(await screen.findByText(/The message could not be deleted: the database did not answer/i)).toBeInTheDocument();
  expect(onDeleted).not.toHaveBeenCalled();
});

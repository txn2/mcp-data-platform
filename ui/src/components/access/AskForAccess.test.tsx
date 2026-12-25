import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";

import { serve, renderWithQuery } from "@/test/serve";
import { AskForAccess } from "./AskForAccess";

const PAGE = "/api/v1/portal/access-requests/portal";

afterEach(cleanup);

it("asks for a section of the portal, and goes on once it is open", async () => {
  let open = false;
  const asked: unknown[] = [];
  serve(
    http.get(PAGE, ({ request }) => HttpResponse.json({ has_access: open && new URL(request.url).searchParams.get("section") === "automations", owner_email: "" })),
    http.post(PAGE, async ({ request }) => {
      asked.push(await request.json());
      open = true;
      return HttpResponse.json({}, { status: 201 });
    }),
  );
  const onOpen = vi.fn();
  renderWithQuery(<AskForAccess target={{ type: "portal", section: "automations" }} onOpen={onOpen} />);
  fireEvent.click(await screen.findByRole("button", { name: "Ask for access" }));
  fireEvent.click(await screen.findByRole("button", { name: "Go on" }));
  expect(asked).toEqual([{ section: "automations" }]);
  expect(onOpen).toHaveBeenCalled();
});

it("needs to be told what somebody who is in already wants more of", async () => {
  const asked: unknown[] = [];
  serve(
    http.get(PAGE, () => HttpResponse.json({ has_access: true, owner_email: "" })),
    http.post(PAGE, async ({ request }) => {
      asked.push(await request.json());
      return HttpResponse.json({}, { status: 201 });
    }),
  );
  renderWithQuery(<AskForAccess target={{ type: "portal" }} />);
  fireEvent.click(await screen.findByRole("button", { name: "Send the request" }));
  expect(await screen.findByText("Say what you need.")).toBeInTheDocument();
  expect(asked).toEqual([]);
  fireEvent.change(screen.getByLabelText(/What do you need/), { target: { value: "The sites, to update the store pages." } });
  fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
  await waitFor(() => expect(asked).toEqual([{ message: "The sites, to update the store pages." }]));
});

import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { WaitsOn } from "@/api/portal/hooks/waiting";
import { Toasts } from "@/components/ui/toast";
import { hushToast } from "@/lib/toast";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { HeldBy, HolderButtons } from "./Holder";

// Whose a request is by hand (#3710).

const HOLDER = "/api/v1/portal/waiting/approval/r1/holder";
const MARCUS = "marcus.johnson@example.com";
const ME = "sarah.chen@example.com";
const QUEUE: WaitsOn = { people: [], why: "queue", queue: "administrators" };
const TAKEN: WaitsOn = { people: [MARCUS], why: "taken", queue: "administrators", by: MARCUS, at: new Date().toISOString() };
const nameOf = (email: string) => ({ [MARCUS]: "Marcus Johnson" })[email] ?? email;

const people = http.get(`${HOLDER}/people`, () => HttpResponse.json({ people: [{ email: ME, name: "Sarah Chen" }, { email: MARCUS, name: "Marcus Johnson" }] }));
const answers = (body: object, status = 200) => http.post(HOLDER, () => HttpResponse.json(body, { status }));

function open(on: WaitsOn, main: boolean, ...handlers: HttpHandler[]) {
  const sent = serve(...handlers, people);
  renderAt("/approvals/r1", () => <><HeldBy on={on} nameOf={nameOf} /><HolderButtons of={{ kind: "approval", id: "r1" }} on={on} nameOf={nameOf} main={main} /><Toasts /></>);
  return () => sent.filter((r) => r.method !== "GET").map(({ method, path, body }) => ({ method, path, body }));
}
const press = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

beforeEach(() => signIn(ME, true));
afterEach(() => {
  cleanup();
  act(() => hushToast());
  vi.unstubAllGlobals();
});

it("takes a request of the group", async () => {
  const changes = open(QUEUE, true, answers({ changes: [] }));
  expect(screen.queryByRole("button", { name: /^Remind/ })).toBeNull();
  press("Take it");
  expect(await screen.findByText("This request is yours now")).toBeInTheDocument();
  expect(changes()).toEqual([{ method: "POST", path: HOLDER, body: {} }]);
});

it("tells the server who had it, and says who was faster", async () => {
  const changes = open(TAKEN, false, answers({ detail: "Lisa Chang took this request 1 minute ago" }, 409));
  expect(screen.getByText(/^Taken by Marcus Johnson/)).toBeInTheDocument();
  press("Take it");
  expect(await screen.findByText(/Lisa Chang took this request/)).toBeInTheDocument();
  expect(changes()).toEqual([{ method: "POST", path: HOLDER, body: { held_by: MARCUS } }]);
});

async function hand(notified: boolean) {
  const changes = open(QUEUE, true, answers({ changes: [], notified }));
  press("Hand to…");
  const sheet = await screen.findByRole("dialog", { name: "Hand to another person" });
  fireEvent.click(await within(sheet).findByRole("combobox"));
  expect(await screen.findByRole("option", { name: /Marcus Johnson/ })).toBeInTheDocument();
  expect(screen.queryByRole("option", { name: /Sarah Chen/ })).toBeNull();
  fireEvent.click(screen.getByRole("option", { name: /Marcus Johnson/ }));
  fireEvent.change(within(sheet).getByRole("textbox", { name: /^Message/ }), { target: { value: "You know this site." } });
  fireEvent.click(within(sheet).getByRole("button", { name: "Hand over" }));
  await waitFor(() => expect(changes()).toEqual([{ method: "POST", path: HOLDER, body: { person: MARCUS, note: "You know this site." } }]));
}

it("hands it to a person who may decide it", async () => {
  await hand(true);
  expect(await screen.findByText("Handed to Marcus Johnson, who was notified")).toBeInTheDocument();
});

it("says so when that person could not be notified", async () => {
  await hand(false);
  expect(await screen.findByText("Handed to Marcus Johnson. No notification could be sent")).toBeInTheDocument();
});

it("reminds the person it waits on, once", async () => {
  const changes = open({ ...TAKEN, days: 6 }, false, http.post(`${HOLDER}/remind`, () => HttpResponse.json({ people: [MARCUS], again_at: new Date().toISOString() })));
  expect(screen.getByText("Waiting on Marcus Johnson for 6 days")).toBeInTheDocument();
  press("Remind Marcus");
  expect(await screen.findByText("Marcus Johnson was reminded")).toBeInTheDocument();
  expect(changes()).toHaveLength(1);
  cleanup();
  open({ ...TAKEN, reminded_at: new Date().toISOString() }, true);
  expect(screen.getByRole("button", { name: /^Reminded/ })).toBeDisabled();
});

it("puts back what the reader has by hand, and nothing else", async () => {
  const changes = open({ people: [ME], why: "handed", by: MARCUS, at: new Date().toISOString() }, true, http.delete(HOLDER, () => HttpResponse.json({ changes: [] })));
  expect(screen.getByText(/^Marcus Johnson handed this to you/)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Take it" })).toBeNull();
  press("Put back");
  expect(await screen.findByText("Put back for the others")).toBeInTheDocument();
  expect(changes()).toEqual([{ method: "DELETE", path: HOLDER, body: undefined }]);
  cleanup();
  open({ people: [ME], why: "owner", owned: "site" }, true);
  expect(screen.queryByRole("button", { name: "Put back" })).toBeNull();
});

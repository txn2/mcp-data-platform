import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { choose, openPage, signIn } from "../../testLibrary";
import { TagsPage } from "./TagsPage";

beforeEach(() => signIn(true));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const AT = "/api/v1/admin/tags";
/** Counting is a POST too, and changes nothing. */
const changes = (sent: { method: string; path: string }[]) => sent.filter((r) => r.method !== "GET" && r.path !== `${AT}/count`);
const open = (...first: Parameters<typeof openPage>[2][]) => openPage("/admin/tags", (at) => <TagsPage {...at} />, ...first);
const field = () => screen.findByRole("textbox", { name: /^New name/ });

describe("Tags", () => {
  it("does not rename a tag to itself", async () => {
    const sent = open();
    await choose(/^Actions for /, "Rename…");
    const name = (await field()) as HTMLInputElement;
    fireEvent.click(screen.getByRole("button", { name: "Rename" }));
    expect(await screen.findByText(name.value ? "This is the current name." : "Enter a name.")).toBeTruthy();
    expect(changes(sent)).toEqual([]);
  });

  it("keeps the form and what is written when the server refuses", async () => {
    open(http.post(`${AT}/rename`, () => HttpResponse.json({ detail: "the database is away" }, { status: 503 })));
    await choose(/^Actions for /, "Rename…");
    fireEvent.change(await field(), { target: { value: "harbor-visit" } });
    fireEvent.click(screen.getByRole("button", { name: "Rename" }));
    expect(await screen.findByText("The tag could not be changed.")).toBeTruthy();
    expect(((await field()) as HTMLInputElement).value).toBe("harbor-visit");
  });

  it("asks before a tag is taken off assets", async () => {
    const sent = open();
    await choose(/^Actions for /, /^Remove from/);
    await waitFor(() => expect(screen.getByRole("dialog", { name: /^Remove / })).toBeTruthy());
    expect(changes(sent)).toEqual([]);
  });
});

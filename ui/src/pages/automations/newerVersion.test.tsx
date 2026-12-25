import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { choose, chooseIn, press, said, sentTo, type } from "@/test/doing";
import { dialog, open, saveInBetween, startWithMocks, tick } from "./testAutomations";
import { inText } from "./words";

// Somebody saves a version while another person decides about the one before it
// (#3584). Nothing is approved or changed that was not on the screen.

startWithMocks();

const newer = (version: number) => screen.findByText(new RegExp(`There is a version ${version} now, and you read version ${version - 1}`));

it("writes the reader small inside a sentence, and nobody else", () => {
  expect(["You", "Young Lee", "Sam Lee"].map(inText)).toEqual(["you", "Young Lee", "Sam Lee"]);
});

describe("a version saved in between", () => {
  it("is not approved for calls: what it changed is shown, and it is decided again", async () => {
    const sent = open("/automations/au-limit/handlers");
    await press("Approve version 3…");
    saveInBetween("au-limit");
    fireEvent.click(within(await dialog("Approve version 3?")).getByRole("button", { name: "Approve version 3" }));
    expect(await newer(4)).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "What version 4 changed" })).toBeInTheDocument();
    expect(screen.getByText(/saved version 4/)).toHaveTextContent("Kevin Wilson saved version 4");
    expect(said()).toBeUndefined();
    fireEvent.click(within(await dialog("Approve version 4?")).getByRole("button", { name: "Approve version 4" }));
    await waitFor(() => expect(said()).toMatch(/^Version 4 is approved/));
    expect(sentTo(sent, "PUT", /au-limit-h1$/).map((s) => s.body)).toEqual([{ approve: true, version: 3 }, { approve: true, version: 4 }]);
  });

  it("takes the tick for the old version away in the form of a policy", async () => {
    const sent = open("/automations/au-refunds/handlers?open=au-refunds-h4");
    fireEvent.click((await screen.findAllByRole("button", { name: "Change…" }))[0]!);
    await tick(/^Approve version 3/);
    saveInBetween("au-refunds");
    await press("Save");
    expect(await newer(4)).toBeInTheDocument();
    const again = await screen.findByRole("checkbox", { name: /^Approve version 4/ });
    expect(again).not.toBeChecked();
    await tick(/^Approve version 4/);
    await press("Save");
    await waitFor(() => expect(said()).toMatch(/^Saved/));
    expect(sentTo(sent, "PUT", /au-refunds-h4$/).map((s) => s.body)).toMatchObject([{ approve: true, version: 3 }, { approve: true, version: 4 }]);
  });

  it("is not approved with a form that is opened to everyone", async () => {
    const sent = open("/automations/au-region/handlers");
    await chooseIn("Add handler…", /^Form/);
    fireEvent.click(await screen.findByRole("radio", { name: /^Anyone, without a check/ }));
    expect(await screen.findByText("When you publish it, you also approve version 9 for everyone.")).toBeInTheDocument();
    await type(/^Address/, "region-questions");
    await choose(/^Answers are kept in/, /store-database/);
    saveInBetween("au-region");
    await press("Publish");
    expect(await newer(10)).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "What version 10 changed" })).toBeInTheDocument();
    expect(screen.getByText("When you publish it, you also approve version 10 for everyone.")).toBeInTheDocument();
    expect(said()).toBeUndefined();
    await press("Publish");
    await waitFor(() => expect(said()).toBe("The form is published. Version 10 is approved for everyone"));
    expect(sentTo(sent, "POST", /au-region\/handlers$/).map((s) => s.body)).toMatchObject([{ auth_mode: "public", version: 9 }, { auth_mode: "public", version: 10 }]);
  });

  it("stops going back to an old one", async () => {
    const sent = open("/automations/au-region/versions?version=2");
    await press("Go back to this version…");
    fireEvent.change(await screen.findByRole("textbox", { name: /^What is different/ }), { target: { value: "The old order of the regions." } });
    saveInBetween("au-region");
    fireEvent.click(within(await dialog("Go back to version 2?")).getByRole("button", { name: "Go back to version 2" }));
    expect(await newer(10)).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "What version 10 changed" })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /^What is different/ })).toHaveValue("The old order of the regions.");
    fireEvent.click(within(await dialog("Go back to version 2?")).getByRole("button", { name: "Go back to version 2" }));
    await waitFor(() => expect(said()).toMatch(/^Version 11 is saved, with the code of version 2/));
    expect(sentTo(sent, "POST", /restore$/)).toHaveLength(2);
  });

  it("stops taking a newer version of a library", async () => {
    open("/automations/au-region/libraries");
    await press(/^Use (version|a newer version)/);
    saveInBetween("au-region");
    const asked = await dialog(/^Use (a newer )?version/);
    await waitFor(() => expect(within(asked).getByRole("button", { name: /^Use version/ })).toBeEnabled());
    fireEvent.click(within(asked).getByRole("button", { name: /^Use version/ }));
    expect(await newer(10)).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "What version 10 changed" })).toBeInTheDocument();
  });
});

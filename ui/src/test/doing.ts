import { fireEvent, screen, waitFor } from "@testing-library/react";

import { useToastState } from "@/lib/toast";
import type { SentRequest } from "./serve";

// What a person does on a page, by the names they read.

export const box = (name: string | RegExp) => screen.findByRole("textbox", { name });

/** Types into a field and leaves it, so that it is checked. */
export async function type(name: string | RegExp, value: string): Promise<void> {
  const el = await box(name);
  fireEvent.change(el, { target: { value } });
  fireEvent.blur(el);
}

export const secret = (name: string) => screen.findByLabelText(name, { selector: "input" });
export const typeSecret = async (name: string, value: string) => fireEvent.change(await secret(name), { target: { value } });
export const press = async (name: string | RegExp) => fireEvent.click(await screen.findByRole("button", { name }));

/** Opens a picker and chooses. Empty it is a box to search in, and with a choice a button that opens the list. */
export async function choose(field: RegExp, option: RegExp): Promise<void> {
  const el = await waitFor(() => screen.queryByRole("combobox", { name: field }) ?? screen.getByRole("button", { name: field }));
  fireEvent.focus(el);
  fireEvent.click(el);
  fireEvent.click(await screen.findByRole("option", { name: option }));
}

export async function chooseIn(menu: string | RegExp, item: string | RegExp): Promise<void> {
  fireEvent.keyDown(await screen.findByRole("button", { name: menu }), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}

/** What the last message at the bottom says. */
export const said = () => useToastState.getState().shown?.text;
/** Takes back what the last message is about. */
export const undo = () => useToastState.getState().shown?.undo?.();

export const sentTo = (sent: SentRequest[], method: string, path: RegExp) => sent.filter((s) => s.method === method && path.test(s.path));

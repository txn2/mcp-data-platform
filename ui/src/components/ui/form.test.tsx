import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { afterEach, expect, it, vi } from "vitest";

import { OpenFields, SaveBar } from "@/components/patterns/SaveBar";
import { useSaveKey } from "@/lib/useSaveKey";
import { RadioField, SwitchField } from "./choice-field";
import { Form, type OpenField } from "./form";
import { FormFold } from "./form-fold";
import { TextField } from "./text-field";

afterEach(cleanup);

const lines = (v: string) => (v === "nobody" ? "Choose a line that is in use." : "");

/** An editor with a field that is needed, a choice that can be wrong, and a field that is folded away. */
function Editor({ onSent = () => {}, start = "nobody" }: { onSent?: () => void; start?: string }) {
  const [name, setName] = useState("");
  const [line, setLine] = useState(start);
  const [port, setPort] = useState("");
  const [open, setOpen] = useState<OpenField[]>([]);
  return (
    <Form aria-label="Editor" onSubmit={onSent} onOpenFields={setOpen}>
      <TextField label="Name" required value={name} onChange={setName} />
      <RadioField label="Line" value={line} onChange={setLine} check={lines} options={[{ value: "nobody", label: "The old line" }, { value: "main", label: "The main line" }]} />
      <FormFold label="More options" about="For a server in your own network."><TextField label="Port" required value={port} onChange={setPort} /></FormFold>
      <OpenFields title="Before you can save:" fields={open} />
      <SaveBar add="Add server" isNew dirty busy={false} changes={[]} open={open} onCancel={() => {}} />
    </Form>
  );
}

it("tells which fields are missing and which are wrong, and leads to one that is folded away", async () => {
  render(<Editor />);
  expect(screen.getByRole("status")).toHaveTextContent("2 still needed, 1 needs a change");
  const port = screen.getByLabelText(/^Port/);
  expect(port).not.toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Port" }));
  await waitFor(() => expect(port).toHaveFocus());
  expect(port).toBeVisible();
  expect(screen.getByRole("button", { name: "More options" })).toHaveAttribute("aria-expanded", "true");
});

it("is not sent while a choice is wrong, and says why", async () => {
  const sent = vi.fn();
  render(<Editor onSent={sent} />);
  fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "Reports" } });
  fireEvent.change(screen.getByLabelText(/^Port/), { target: { value: "443" } });
  await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("1 field needs a change"));
  fireEvent.click(screen.getByRole("button", { name: "Add server" }));
  expect(await screen.findByText("Choose a line that is in use.")).toBeInTheDocument();
  expect(sent).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("radio", { name: "The main line" }));
  await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Everything needed is here."));
  fireEvent.click(screen.getByRole("button", { name: "Add server" }));
  expect(sent).toHaveBeenCalledTimes(1);
});

it("says who needs what is folded away, until it is open", () => {
  render(<FormFold label="More options" about="For a server in your own network.">inside</FormFold>);
  expect(screen.getByText("inside")).not.toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "More options" }));
  expect(screen.getByText("inside")).toBeVisible();
  expect(screen.queryByText("For a server in your own network.")).toBeNull();
});

it("names a switch that stands alone for those who cannot see its row", () => {
  render(<SwitchField alone label="Weekly sales, on or off" value onChange={() => {}} />);
  expect(screen.getByRole("switch", { name: "Weekly sales, on or off" })).toBeChecked();
  expect(screen.getByText("Weekly sales, on or off").parentElement).toHaveClass("sr-only");
});

it.each([
  [[], "You have not changed anything."],
  [["Address"], "Changed: Address"],
  [["Address", "Name", "Port", "User"], "Changed: Address, Name and 2 more"],
])("says what is changed: %j", (changes, says) => {
  render(<SaveBar add="Add" isNew={false} dirty={changes.length > 0} busy={false} changes={changes} open={[]} onCancel={() => {}} />);
  expect(screen.getByRole("status")).toHaveTextContent(says);
  expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(changes.length === 0);
});

it("says what takes a while", () => {
  render(<SaveBar add="Add" isNew dirty busy busyText="The mail server is asked first." changes={[]} open={[]} onCancel={() => {}} />);
  expect(screen.getByRole("status")).toHaveTextContent("The mail server is asked first.");
  expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
});

it("saves with the key of the computer, and with what is typed now", () => {
  const saved = vi.fn();
  function Page() {
    const [n, setN] = useState(1);
    useSaveKey(() => saved(n));
    return <button type="button" onClick={() => setN(2)}>Change</button>;
  }
  const { unmount } = render(<Page />);
  fireEvent.click(screen.getByRole("button"));
  expect(fireEvent.keyDown(window, { key: "s", metaKey: true })).toBe(false);
  fireEvent.keyDown(window, { key: "s", ctrlKey: true });
  fireEvent.keyDown(window, { key: "s" });
  expect(saved.mock.calls).toEqual([[2], [2]]);
  unmount();
  fireEvent.keyDown(window, { key: "s", ctrlKey: true });
  expect(saved).toHaveBeenCalledTimes(2);
});

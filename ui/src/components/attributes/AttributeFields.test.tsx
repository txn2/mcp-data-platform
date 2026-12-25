import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen } from "@testing-library/react";

import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { serveAttributes } from "@/test/attributeHarness";
import { sentEntries, type DraftEntry, type EditableAttribute } from "./attributeDraft";
import { AttributeField } from "./AttributeFields";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

/** Draws the field and answers what a save would send. */
function draw(attribute: EditableAttribute): () => unknown {
  let held: DraftEntry[] = [];
  function One() {
    const [entries, setEntries] = useState<DraftEntry[]>([]);
    held = entries;
    return <AttributeField attribute={attribute} entries={entries} onChange={setEntries} />;
  }
  serveAttributes();
  signIn("admin@example.com", false);
  renderWithQuery(<One />);
  return () => sentEntries(attribute, held);
}

describe("the field of an attribute", () => {
  it("sends an amount with the currency that is shown, also where the attribute names none", () => {
    const sent = draw({ key: "fee", label: "Fee", type: "money", visibility: "readers" });
    expect(screen.getByRole("combobox", { name: /^Currency/ })).toHaveTextContent("USD");
    fireEvent.change(screen.getByLabelText("Fee"), { target: { value: "185" } });
    expect(sent()).toEqual({ amount: "185", currency: "USD" });
  });

  it("takes the address of a person the portal does not know yet", async () => {
    const sent = draw({ key: "buyer", label: "Buyer", type: "person", visibility: "readers" });
    const box = screen.getByRole("combobox", { name: "Buyer" });
    fireEvent.click(box);
    const search = screen.queryByRole("searchbox") ?? box;
    fireEvent.change(search, { target: { value: "casey@supplier.example" } });
    fireEvent.click(await screen.findByRole("option", { name: /casey@supplier\.example/ }));
    expect(sent()).toEqual({ value: "casey@supplier.example", label: "" });
  });
});

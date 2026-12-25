import { useState } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";

import { CheckField, ChecksField } from "./choice-field";
import { Form } from "./form";
import { NumberField, SizeField } from "./quantity-field";

afterEach(cleanup);

let value: number | null;

function Level() {
  const [v, setV] = useState<number | null>(90);
  value = v;
  return <NumberField label="Critical, connections" short="Critical at" empty="Off" max={100} unit="%" unitBelow also={(n) => (n < 80 ? "Critical has to be higher than the warning, 80%." : "")} value={v} onChange={setV} />;
}

const leave = (box: HTMLElement) => fireEvent.blur(box);

describe("a number whose empty box means something", () => {
  it("is null when empty, says what that means, and is not a mistake", () => {
    render(<Level />);
    const box = screen.getByRole("textbox", { name: "Critical, connections" });
    expect(screen.getByText("Critical at")).toBeTruthy();
    fireEvent.change(box, { target: { value: "" } });
    leave(box);
    expect(value).toBeNull();
    expect(box.getAttribute("placeholder")).toBe("Off");
    expect(box.getAttribute("aria-invalid")).not.toBe("true");
    expect(screen.queryByText("Optional")).toBeNull();
  });

  it("says what is wrong beside another value once it was left", async () => {
    render(<Level />);
    const box = screen.getByRole("textbox", { name: "Critical, connections" });
    fireEvent.change(box, { target: { value: "70" } });
    leave(box);
    expect(await screen.findByText("Critical has to be higher than the warning, 80%.")).toBeTruthy();
  });
});

describe("a size", () => {
  it("is held in bytes, up to terabytes", () => {
    render(<SizeField label="Most" units={["GB", "TB"]} value={2 * 1024 ** 4} onChange={() => undefined} />);
    expect(screen.getByRole("textbox", { name: /Most/ })).toHaveProperty("value", "2");
    expect(screen.getByRole("combobox", { name: "Most, unit" }).textContent).toContain("TB");
  });
});

describe("a box that has to be ticked", () => {
  it("stops the form, and says why", async () => {
    let went = 0;
    render(
      <Form aria-label="Use it" onSubmit={() => { went++; }}>
        <CheckField label="Use the newest version" needed="Say yes to the newest version." value={false} onChange={() => undefined} />
        <button type="submit">Use it</button>
      </Form>,
    );
    fireEvent.click(screen.getByRole("button", { name: "Use it" }));
    expect((await screen.findAllByText("Say yes to the newest version.")).length).toBeGreaterThan(0);
    expect(went).toBe(0);
  });
});

it("says beside a choice how many there are of it", () => {
  render(<ChecksField label="Kinds" value={["page"]} onChange={() => {}} options={[{ value: "page", label: "Pages", end: "12" }, { value: "memory", label: "Memories" }]} />);
  expect(screen.getByText("12")).toBeInTheDocument();
  expect(screen.getByRole("checkbox", { name: /Pages/ })).toBeChecked();
});

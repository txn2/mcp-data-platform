import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";

import { CallArgumentsCard, KeepCallArgumentsField } from "./CallArgumentsCard";

const at = (iso: string) =>
  new Date(iso).toLocaleString(undefined, { month: "short", day: "numeric", year: "numeric", hour: "numeric", minute: "2-digit" });
const OFF = "2026-12-18T14:14:00Z";
const ON = "2027-01-06T09:30:00Z";
const AGAIN = "2027-02-01T08:00:00Z";
const by = "pat@example.com";

afterEach(cleanup);

const card = () => screen.getByTestId("call-arguments");

describe("CallArgumentsCard", () => {
  it("says what records keep by default", () => {
    render(<CallArgumentsCard state={{ kept: true, changes: [] }} />);
    expect(card()).toHaveTextContent("Kept");
    expect(card()).toHaveTextContent("keep the path, query, headers and body that were sent.");
    expect(card()).not.toHaveTextContent("Turned");
  });

  it("says since when they are not kept, and who turned it off", () => {
    render(<CallArgumentsCard state={{ kept: false, changes: [{ kept: false, by, at: OFF }] }} />);
    expect(card()).toHaveTextContent("Not kept");
    expect(card()).toHaveTextContent(`are not kept. Calls made before ${at(OFF)} keep their arguments.`);
    expect(card()).toHaveTextContent(`Turned off by ${by}, ${at(OFF)}`);
  });

  it("says which calls have none after it is turned back on", () => {
    render(<CallArgumentsCard state={{ kept: true, changes: [{ kept: false, by, at: OFF }, { kept: true, by, at: ON }] }} />);
    expect(card()).toHaveTextContent(`Calls made from ${at(OFF)} to ${at(ON)} have none.`);
    expect(card()).toHaveTextContent(`Turned on by ${by}, ${at(ON)}`);
  });

  it("does not say earlier calls keep theirs when some do not", () => {
    render(
      <CallArgumentsCard
        state={{ kept: false, changes: [{ kept: false, by, at: OFF }, { kept: true, by, at: ON }, { kept: false, by, at: AGAIN }] }}
      />,
    );
    expect(card()).toHaveTextContent(`Calls made since ${at(AGAIN)} have none. Calls made from ${at(OFF)} to ${at(ON)} have none.`);
    expect(card()).not.toHaveTextContent("keep their arguments");
  });

  it("names nobody when the configuration file decides it", () => {
    render(<CallArgumentsCard state={{ kept: true, changes: [{ kept: false, by, at: OFF }] }} />);
    expect(card()).not.toHaveTextContent("Turned");
    cleanup();
    render(<CallArgumentsCard state={{ kept: false, changes: [] }} />);
    expect(card()).toHaveTextContent("Not kept");
    expect(card()).not.toHaveTextContent("Calls made");
  });
});

describe("KeepCallArgumentsField", () => {
  function Form({ config, savedKeeps, onChange }: { config: Record<string, unknown>; savedKeeps: boolean; onChange: (c: unknown) => void }) {
    const [value, setValue] = useState(config);
    return (
      <KeepCallArgumentsField
        config={value}
        savedKeeps={savedKeeps}
        onChange={(c) => {
          setValue(c);
          onChange(c);
        }}
      />
    );
  }

  it("is on by default, and turning it off says what saving does", () => {
    const onChange = vi.fn();
    render(<Form config={{ base_url: "https://api.example.com" }} savedKeeps onChange={onChange} />);
    const toggle = screen.getByRole("switch", { name: "Keep call arguments" });
    expect(toggle).toBeChecked();
    expect(screen.queryByText(/After you save/)).not.toBeInTheDocument();
    fireEvent.click(toggle);
    expect(onChange).toHaveBeenCalledWith({ base_url: "https://api.example.com", keep_call_arguments: false });
    expect(screen.getByText("After you save, what callers send here can't be looked up")).toBeInTheDocument();
    expect(screen.getByText(/A script that prints, saves or returns a value still stores it\./)).toBeInTheDocument();
  });

  it("says nothing more once it is saved off, and turning it on says so outright", () => {
    const onChange = vi.fn();
    render(<Form config={{ keep_call_arguments: false }} savedKeeps={false} onChange={onChange} />);
    expect(screen.queryByText(/After you save/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("switch"));
    expect(onChange).toHaveBeenCalledWith({ keep_call_arguments: true });
  });
});

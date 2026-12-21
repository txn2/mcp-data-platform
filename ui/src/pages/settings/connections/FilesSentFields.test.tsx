import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";

import { FilesSentFields, fileSizeError, secondsOf } from "./FilesSentFields";

afterEach(cleanup);

function Form({ config, onChange }: { config: Record<string, unknown>; onChange: (c: unknown) => void }) {
  const [value, setValue] = useState(config);
  return (
    <FilesSentFields
      config={value}
      onChange={(c) => {
        setValue(c);
        onChange(c);
      }}
    />
  );
}

describe("FilesSentFields", () => {
  it("shows both settings and saves them as numbers", () => {
    const onChange = vi.fn();
    render(<Form config={{ base_url: "https://api.example.com", max_file_mb: 100, call_timeout: "1m30s" }} onChange={onChange} />);
    const size = screen.getByLabelText("Largest file (MB)");
    expect(size).toHaveValue(100);
    expect(size).toHaveAccessibleDescription(
      "From 1 to 2048. A call that sends a larger stored file is refused before anything is sent.",
    );
    expect(screen.getByLabelText("Request timeout (seconds)")).toHaveValue(90);

    fireEvent.change(size, { target: { value: "250" } });
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ max_file_mb: 250, call_timeout: "1m30s" }));
    fireEvent.change(screen.getByLabelText("Request timeout (seconds)"), { target: { value: "120" } });
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ max_file_mb: 250, call_timeout: 120 }));
    fireEvent.change(size, { target: { value: "" } });
    expect(onChange.mock.lastCall?.[0]).not.toHaveProperty("max_file_mb", expect.anything());
  });

  it("says what is wrong with a size out of range, in place of the help", () => {
    render(<Form config={{ max_file_mb: 9000 }} onChange={vi.fn()} />);
    const size = screen.getByLabelText("Largest file (MB)");
    expect(size).toBeInvalid();
    expect(size).toHaveAccessibleDescription("Enter a size from 1 to 2048.");
    fireEvent.change(size, { target: { value: "2048" } });
    expect(size).toBeValid();
    expect(screen.queryByText("Enter a size from 1 to 2048.")).toBeNull();
  });
});

describe("fileSizeError", () => {
  it.each([
    [undefined, true], ["", true], [null, true], [1, true], [2048, true], ["250", true],
    [0, false], [2049, false], [-1, false], [1.5, false], ["lots", false],
  ])("%s is taken: %s", (max_file_mb, taken) => {
    expect(fileSizeError({ max_file_mb }) === null).toBe(taken);
  });
});

describe("secondsOf", () => {
  it.each([["60s", "60"], ["5m", "300"], ["500ms", "0.5"], ["1h", "3600"], [45, "45"], [undefined, ""]])("reads %s as %s", (timeout, want) => {
    expect(secondsOf(timeout)).toBe(want);
  });
});

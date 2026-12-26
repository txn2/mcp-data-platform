import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { expect, it } from "vitest";

import type { Config } from "@/api/admin/hooks/connectionEditor";
import type { OneConnection } from "@/api/admin/hooks/connectionList";
import { EditorContext, type Editor } from "./context";
import { NumberOf } from "./fields";

function Depth({ over }: { over: boolean }) {
  const start: Config = { max_query_depth: 5000 };
  const [config, setConfig] = useState(start);
  const connection = { over_limit: over ? [{ key: "max_query_depth", label: "Most levels in a query", most: "1,000" }] : [] } as unknown as OneConnection;
  const editor = { connection, start, config, set: (part: Config) => setConfig({ ...config, ...part }) } as unknown as Editor;
  return <EditorContext value={editor}><NumberOf k="max_query_depth" label="Most levels in a query" min={1} max={1000} /></EditorContext>;
}

const SAID = /over the limit of 1,000. It works, and can stay/;
const NO_WAY_BACK = /you cannot go back to the earlier value/;

it("keeps a saved value over the limit until it is changed", async () => {
  render(<Depth over />);
  const box = screen.getByRole("textbox");
  expect(screen.getByText(SAID)).toBeInTheDocument();
  fireEvent.blur(box);
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  fireEvent.change(box, { target: { value: "4000" } });
  fireEvent.blur(box);
  expect(await screen.findByRole("alert")).toHaveTextContent("from 1 to 1,000");
  expect(screen.queryByText(SAID)).not.toBeInTheDocument();
});

it("says before saving that there is no way back to a value over the limit", () => {
  render(<Depth over />);
  expect(screen.queryByText(NO_WAY_BACK)).not.toBeInTheDocument();
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "800" } });
  expect(screen.getByText(NO_WAY_BACK)).toBeInTheDocument();
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "5000" } });
  expect(screen.queryByText(NO_WAY_BACK)).not.toBeInTheDocument();
});

it("says nothing of a value that is not over it", () => {
  render(<Depth over={false} />);
  expect(screen.queryByText(SAID)).not.toBeInTheDocument();
});

import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

vi.mock("@/api/portal/hooks", () => ({ useDirectoryNames: () => ({}) }));

import { CommentBody } from "@/components/feedback/CommentBody";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { withTask } from "./tasks";

// Everything that looks like a task and is none, between the ones that are.
const LINES = [
  "- [ ] first", "",
  "```md", "- [ ] in backticks", "```", "",
  "~~~", "- [ ] in tildes", "~~~", "",
  "    - [ ] indented code", "",
  "<!--", "- [ ] in an HTML comment", "-->", "",
  "<details>", "- [ ] in HTML", "</details>", "",
  "<details>", "", "- [ ] second, after HTML", "", "</details>", "",
  "- [ ]", "- [ ] ", "- [x] third", "  1. [ ] fourth, inside it", "",
  "> * [ ] fifth, quoted", "",
  "+", "  [ ] sixth, under its sign",
];
const ORDER = ["first", "second", "third", "fourth", "fifth", "sixth"];

const BOTH = {
  comment: (text: string, onTask: (at: number, on: boolean) => void) => <CommentBody body={text} onTask={onTask} />,
  description: (text: string, onTask: (at: number, on: boolean) => void) => <MarkdownRenderer content={text} bare onTask={onTask} />,
};

describe.each(Object.entries(BOTH))("the boxes of a %s", (_, draw) => {
  it.each(["\n", "\r\n"])("change the task they stand beside, whatever else the text holds (%j)", (end) => {
    const text = LINES.join(end);
    const pressed: string[] = [];
    render(draw(text, (at, on) => pressed.push(withTask(text, at, on))));
    const boxes = screen.getAllByRole("checkbox", { name: "Task" });
    expect(boxes).toHaveLength(ORDER.length);
    boxes.forEach((box, i) => {
      const word = ORDER[i]!;
      const [was, now] = word === "third" ? ["[x]", "[ ]"] : ["[ ]", "[x]"];
      fireEvent.click(box);
      expect(pressed.pop()).toBe(text.replace(`${was} ${word}`, `${now} ${word}`));
    });
  });
});

it("leaves a text alone where no task starts", () => {
  expect(withTask("- one\n- [ ] two", 0, true)).toBe("- one\n- [ ] two");
  expect(withTask("- one\n- [ ] two", 6, true)).toBe("- one\n- [x] two");
});

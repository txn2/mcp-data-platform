import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { GLOSSARY } from "@/lib/glossary";
import { Word } from "./word";

describe("a word that is explained (#3266)", () => {
  it("opens its sentence when it is pressed, and Escape closes it", () => {
    render(<p>Give this <Word term="Persona">persona</Word> a tool.</p>);
    const word = screen.getByRole("button", { name: "persona" });
    expect(screen.queryByText(GLOSSARY.Persona, { exact: false })).toBeNull();
    fireEvent.click(word);
    expect(screen.getByRole("status")).toHaveTextContent(`Persona. ${GLOSSARY.Persona}`);
    fireEvent.keyDown(word, { key: "Escape" });
    expect(word).toHaveAttribute("aria-expanded", "false");
  });

  it("is a sentence or a few, and the guide lists the same ones", () => {
    const guide = readFileSync(resolve(__dirname, "../../../../docs/reference/portal-writing.md"), "utf8");
    const listed = guide.slice(guide.indexOf("## Words")).split("\n").filter((l) => l.startsWith("| ") && !l.startsWith("| Word "));
    expect(listed).toEqual(Object.entries(GLOSSARY).map(([term, says]) => `| ${term} | ${says} |`));
    for (const says of Object.values(GLOSSARY)) expect(says).toMatch(/^[A-Z].*\.$/);
  });
});

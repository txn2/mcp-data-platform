import { describe, expect, it } from "vitest";

import { addLink, addPicture, countCharacters, countWords, isAddress, markdownTools, pressEnter, pressTab, wholeAddress, wordsToLink, type MarkdownTool, type Writing } from "./documentMarkdown";

/** A text with its selection written in it: [ and ] around it, or one ^ for the cursor. */
function read(marked: string): Writing {
  if (marked.includes("^")) {
    const at = marked.indexOf("^");
    return { text: marked.replace("^", ""), from: at, to: at };
  }
  const from = marked.indexOf("«");
  return { text: marked.replace("«", "").replace("»", ""), from, to: marked.indexOf("»") - 1 };
}
function show({ text, from, to }: Writing): string {
  if (from === to) return `${text.slice(0, from)}^${text.slice(from)}`;
  return `${text.slice(0, from)}«${text.slice(from, to)}»${text.slice(to)}`;
}

describe("the buttons", () => {
  it.each<[MarkdownTool, string, string]>([
    ["bold", "a ^", "a **«bold words»**"],
    ["bold", "a «word » b", "a **«word»**  b"],
    ["bold", "a **«word»** b", "a «word» b"],
    ["bold", "a «**word**» b", "a «word» b"],
    ["bold", "a **«bold words»**", "a ^"],
    ["bold", "a **word^**", "a **word**^"],
    ["bold", "«one\n- two\n\n---\nthree»", "«**one**\n- **two**\n\n---\n**three**»"],
    ["bold", "«**one**\n- **two**»", "«one\n- two»"],
    ["bold", "```\nx^y\n```", "```\nxy\n```\n\n**«bold words»**\n"],
    ["italic", "a «word» b", "a *«word»* b"],
    ["italic", "a **«word»** b", "a ***«word»*** b"],
    ["italic", "a ***«word»*** b", "a **«word»** b"],
    ["italic", "«**word**»", "*«**word**»*"],
    ["code", "a «word» b", "a `«word»` b"],
    ["code", "`word^`", "`word`^"],
    ["code", "«one\ntwo»", "\n```\n«one\ntwo»\n```\n"],
    ["heading", "Sales^", "## Sales^"],
    ["heading", "## Sales^", "### Sales^"],
    ["heading", "### Sales^", "Sales^"],
    ["heading", "- Sales^", "## Sales^"],
    ["bullets", "one^", "- one^"],
    ["bullets", "«one\n\n2. two\n»", "«- one\n\n- two»\n"],
    ["bullets", "«- one\n- two»", "«one\ntwo»"],
    ["numbers", "«one\n- two»", "«1. one\n2. two»"],
    ["numbers", "«1. one\n2. two»", "«one\ntwo»"],
    ["quote", "«one\n> two»", "«> one\n> two»"],
    ["quote", "> one^", "one^"],
    ["bullets", "| a | b^ |\n| --- | --- |", "| a | b |\n| --- | --- |\n\n- ^\n"],
    ["table", "text^", "text\n\n| «Column 1» | Column 2 |\n| --- | --- |\n|  |  |\n"],
    ["diagram", "^", "```mermaid\nflowchart LR\n«Start --> Finish»\n```\n"],
    ["line", "text\n^", "text\n\n---\n^\n"],
  ])("%s turns %j into %j", (tool, before, after) => {
    expect(show(markdownTools[tool](read(before)))).toBe(after);
  });
});

describe("Enter", () => {
  it.each([
    ["- one^", "- one\n- ^"],
    ["  9. one^ two", "  9. one\n  10. ^ two"],
    ["- one\n- ^", "- one\n^"],
    ["| a^ | b |\n| --- | --- |\n| c | d |", "| a | b |\n| --- | --- |\n| ^ |  |\n| c | d |"],
    ["![Store^ map](x.png)", "![Store map](x.png)\n^"],
  ])("turns %j into %j", (before, after) => {
    expect(show(pressEnter(read(before))!)).toBe(after);
  });
  it.each(["plain^", "- «one»", "```\n- one^\n```"])("is an ordinary new line in %j", (text) => expect(pressEnter(read(text))).toBeNull());
});

describe("links and pictures", () => {
  const link = { words: "Our [rules]", address: "https://example.com/a(b)" };
  const made = "[Our rules](https://example.com/a%28b%29)";
  it.each([
    ["See^", `See ${made}^`],
    ["See ^them", `See ${made}^ them`],
    ["See «them»", `See ${made}^`],
    ["`«them»`", "[`Our rules`](https://example.com/a%28b%29)^"],
    ["[a^b](x)", `[ab](x) ${made}^`],
    ["```\na^b\n```", `\`\`\`\nab\n\`\`\`\n\n${made}^`],
  ])("a link in %j gives %j", (before, after) => expect(show(addLink(read(before), link))).toBe(after));

  it("starts with the words that were selected, unless they are a link already", () => {
    expect(wordsToLink(read("a «b\nc»"))).toBe("b c");
    expect(wordsToLink(read("[«a»](x)"))).toBe("");
  });
  it("selects the name of a new picture", () => {
    expect(show(addPicture(read("a^"), { name: "Store map", address: "map 1.png" }))).toBe("a\n\n![«Store map»](map%201.png)\n");
  });
  it.each([["https://a.example/x", true], ["www.example.com", true], ["example.com/x", true], ["mailto:a@example.com", true], ["example.com", false], ["store sales", false], ["javascript:alert(1)", false], ["data:text/html,x", false]])("%s is an address: %s", (typed, is) => expect(isAddress(typed)).toBe(is));
  it("adds the https:// that was left out", () => expect(wholeAddress(" example.com/x ")).toBe("https://example.com/x"));
});

describe("counting", () => {
  it("counts words in any language, not marks or code", () => expect(countWords("# Weekly sales\n\n| a | 1 |\n| --- | --- |\n\n```\nx y\n```\nÅ")).toBe(5));
  it("counts an emoji once", () => expect(countCharacters("a😀b")).toBe(3));
});

describe("Tab in a list", () => {
  /** The cursor is where the bar is. */
  const tab = (written: string, back = false) => {
    const from = written.indexOf("|");
    const next = pressTab({ text: written.replace("|", ""), from, to: from }, back);
    return next && `${next.text.slice(0, next.from)}|${next.text.slice(next.from)}`;
  };
  it.each([
    ["goes under the item above", "- one\n- tw|o", "- one\n  - tw|o"],
    ["goes under what a number needs", "1. one\n2. tw|o\n3. three", "1. one\n   1. tw|o\n3. three"],
    ["continues the numbers there", "1. one\n   1. a\n   2. b\n2. tw|o", "1. one\n   1. a\n   2. b\n   3. tw|o"],
    ["passes what is deeper", "- one\n  - a\n    - b\n- tw|o", "- one\n  - a\n    - b\n  - tw|o"],
    ["takes what is under it along", "- one\n- tw|o\n  - a\n- three", "- one\n  - tw|o\n    - a\n- three"],
    ["keeps a task", "- [ ] one\n- [x] tw|o", "- [ ] one\n  - [x] tw|o"],
  ])("%s", (_, before, after) => expect(tab(before)).toBe(after));
  it.each([
    ["the first item", "- on|e"],
    ["one that is as deep as it can be", "- one\n  - tw|o"],
    ["the first of a new list", "- one\n\nWords\n\n- tw|o"],
    ["words", "one tw|o"],
    ["code", "```\n- one\n- tw|o\n```"],
  ])("leaves the box from %s", (_, text) => expect(tab(text)).toBeNull());
  it("comes back out with Shift", () => {
    expect(tab("1. one\n   1. tw|o\n      - a\n2. three", true)).toBe("1. one\n2. tw|o\n   - a\n2. three");
    expect(tab("- one\n  - a\n    - tw|o", true)).toBe("- one\n  - a\n  - tw|o");
    expect(tab("- tw|o", true)).toBeNull();
  });
  it("moves every chosen item", () => {
    const text = "- one\n- two\n- three\n- four";
    expect(pressTab({ text, from: text.indexOf("two"), to: text.indexOf("three") + 2 }, false)!.text).toBe("- one\n  - two\n  - three\n- four");
  });
});

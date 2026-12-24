import { describe, expect, it } from "vitest";

import { sourceLanguage } from "./documentLanguage";
import { checkedFor, findMistake } from "./documentMistakes";
import { tidy } from "./documentTidy";

const json = sourceLanguage("application/json");
const python = sourceLanguage("text/x-python");
const css = sourceLanguage("text/css");
const yaml = sourceLanguage("application/yaml");

describe("sourceLanguage", () => {
  it.each([
    ["text/x-python", undefined, "Python"],
    ["application/sql", undefined, "SQL"],
    ["text/plain", "styles.css", "CSS"],
    ["text/css; charset=utf-8", undefined, "CSS"],
    ["application/x-ndjson", undefined, "JSON Lines"],
    ["text/jsx", undefined, "React component"],
  ])("names %s %s", (type, file, name) => expect(sourceLanguage(type, file).name).toBe(name));

  it("says what is checked where it is not everything", () => {
    expect([json, python, css].map(checkedFor)).toEqual(["", "Checked for brackets, quotes and colons only", "Checked for brackets and quotes only"]);
  });
});

describe("a mistake in JSON", () => {
  it.each([
    ['{\n "a": 1\n "b": 2\n}', 2, "A comma is missing at the end of this line."],
    ['{"a": 1 "b": 2}', 1, 'A comma is missing before “"b"”.'],
    ['{\n "a": 1,\n}', 3, "There is a comma before this with nothing after it."],
    ["[1, 2, ]", 1, "There is a comma before this with nothing after it."],
    ["{'a': 1}", 1, 'Names need double quotes ("), not single ones.'],
    ['{"a": \'b\'}', 1, 'Text needs double quotes ("), not single ones.'],
    ['{"a" 1}', 1, "A colon is missing after this name."],
    ['{"a": }', 1, "A value is missing here."],
    ['{"a": True}', 1, "“True” is not a value. Use true, false, null, a number, or text in double quotes."],
    ['{\n"a": "b\n}', 2, "The text that starts here has no closing quote."],
    ['{"a": [1, 2}', 1, "This closes with }, but ] is needed."],
    ['{\n"a": [1,\n2', 3, "The file stops here before it is complete. A bracket or quote is still open."],
    ['"C:\\data"', 1, "\\d is not allowed inside text. To write a backslash, use two."],
    ['{"a": 01}', 1, "“01” is not a value. Use true, false, null, a number, or text in double quotes."],
    ["{} {}", 1, "There is something after the end of the file."],
  ])("%j", (text, line, why) => {
    expect(() => JSON.parse(text) as unknown).toThrow();
    expect(findMistake(text, json)).toEqual({ line, why });
  });

  it.each(['{"a": [1, -2.5e3, {}], "b": "\\u00e9 \\"x\\"", "c": null}', "[]", "1", ' "x" \n', ""])("finds none in %j", (text) => {
    expect(findMistake(text, json)).toBeNull();
  });

  it("follows a file that is nested deeper than the browser can", () => {
    expect(findMistake("[".repeat(200_000), json)).toBeNull();
  });

  it("checks each line of JSON Lines by itself", () => {
    const lines = sourceLanguage("application/x-ndjson");
    expect(findMistake('{"a":1}\n\n{"a":2}\n', lines)).toBeNull();
    expect(findMistake('{"a":1}\n{"a":}\n', lines)).toEqual({ line: 2, why: "A value is missing here." });
  });
});

describe("a mistake in Python", () => {
  it.each([
    ["x = (1,\n  2\ny = 3", 1, "The ( on this line is never closed."],
    ["x = [1)", 1, "The [ on this line is never closed."],
    ["x = 1)", 1, "This ) has no ( before it."],
    ["x = 1\ndef f(a)\n    return a", 2, "A colon is missing at the end of this “def” line."],
    ["if x == 'a'\n    pass", 1, "A colon is missing at the end of this “if” line."],
    ["for x in map(lambda y: y, z)\n    pass", 1, "A colon is missing at the end of this “for” line."],
    ["x = 'a\ny = 1", 1, "The text that starts here has no closing quote."],
    ['x = 1\ny = """a\nb', 2, "The text that starts here in triple quotes is never closed."],
  ])("%j", (text, line, why) => expect(findMistake(text, python)).toEqual({ line, why }));

  it.each([
    'def f(\n    a,\n    b: int = 1,\n) -> dict:\n    """It\'s (fine"""\n    return {"a": a}\n',
    "if a and \\\n   b:\n    pass",
    "x = 1 if y else 2  # it's (open",
    "for_each = 1\nwith_x = f'{a!r}'\nelse_ = {'if': 1}",
    "x = lambda a: a\nmatch = r'\\d'\nprint('it\\'s')",
    "if x: y = 1\nelse: y = 2",
    "class A: ...\nasync def f(): pass",
    "x = [\n  1,\n\n  2,\n]",
  ])("finds none in %j", (text) => expect(findMistake(text, python)).toBeNull());
});

describe("a mistake in CSS", () => {
  it.each([
    ["a {\n  color: red;\n", 1, "The { on this line is never closed."],
    ["a { color: red; } }", 1, "This } has no { before it."],
    ["a { content: 'x; }\nb {}", 1, "The text that starts here has no closing quote."],
    ["a {}\n/* never\n", 2, "The comment that starts here is never closed."],
  ])("%j", (text, line, why) => expect(findMistake(text, css)).toEqual({ line, why }));

  it("finds none in a comment or an address with signs in it", () => {
    expect(findMistake("/* it's {\n */ a { background: url(data:image/svg+xml;utf8,<svg id='a'>) }\nb::after { content: \"\\\"\"; }", css)).toBeNull();
  });
});

describe("a mistake in YAML", () => {
  it.each([
    ["stores:\n  - id: 1\n    name Riverside\n", 3, "A colon is missing between the name and the value."],
    ["a: 1\nb 2", 2, "A colon is missing between the name and the value."],
    ["a:\n\tb: 1", 2, "This line is indented with a tab. Use spaces."],
    ["a: [1, 2\nb: 3", 1, "The [ on this line is never closed."],
    ["a: 'x\nb: 3", 1, "The text that starts here has no closing quote."],
    ['a: "x', 1, "The text that starts here has no closing quote."],
  ])("%j", (text, line, why) => expect(findMistake(text, yaml)).toEqual({ line, why }));

  it.each([
    "stores:\n  - id: 101\n    open: true\n  - id: 102\n",
    "a: |\n  text with no colon\n  it's (fine\nb: 1",
    "- a\n- b: 1\n  c: 2\n- - x\n  - y",
    "a: [1,\n  2]\nb: {c: 1}\n",
    'a: "one\n  two"\nb: 1',
    "%YAML 1.2\n---\na: 1\n...\n---\nplain text",
    "a: it's fine # not 'open\n# remark\nb: &x !!str 5",
    "text: this goes on\n  to the next line\nb: 1",
    "'quoted name': 1\n\"another: one\": 2",
  ])("finds none in %j", (text) => expect(findMistake(text, yaml)).toBeNull());
});

describe("tidy", () => {
  it("takes spaces off the ends of Python lines, and tabs off their start", async () => {
    expect(await tidy("def f():  \n\treturn 1 \t\n\n\t\tx = 'a\tb'  # why  \n", "python")).toBe("def f():\n    return 1\n\n        x = 'a\tb'  # why\n");
  });

  it("leaves a text over several lines as it is", async () => {
    const text = 'x = """a  \n\tb  \n"""\n';
    expect(await tidy(text, "python")).toBe(text);
  });

  it("indents CSS, and refuses what it cannot read", async () => {
    expect(await tidy("a{color:red;b:1}", "css")).toBe("a {\n  color: red;\n  b: 1;\n}\n");
    await expect(tidy("a { color: red", "css")).rejects.toThrow();
  });
});

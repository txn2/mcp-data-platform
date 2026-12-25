import { describe, expect, it } from "vitest";

import type { Variable } from "@/api/applications/variables";
import { checkName, cleanName, draftsOf, goneSecrets, isMissing, lineFor, linesOf, readValue, valuesFrom } from "./valueParts";

const ENVIRONMENTS = ["dev", "test", "prod"];
const variable = (values: Record<string, string>, more: object = {}) => ({ name: "KEY", version: 1, values: Object.entries(values).map(([environment, value]) => ({ environment, value, ...more })) }) as unknown as Variable;

it("knows a value that is one secret from a text that names one", () => {
  expect(readValue(" {{secret:shop-key}} ")).toEqual({ secret: "shop-key" });
  expect(readValue("{{totp:shop-code}}")).toEqual({ secret: "shop-code" });
  expect(readValue("Bearer {{secret:shop-key}}")).toEqual({ text: "Bearer {{secret:shop-key}}" });
});

describe("what each environment gets", () => {
  it("is the value for all where it has none of its own, and the same ones stand together", () => {
    const lines = linesOf(variable({ "": "a", prod: "b" }), ENVIRONMENTS);
    expect(lines.map((l) => [l.environments, l.value?.value])).toEqual([[["dev", "test"], "a"], [["prod"], "b"]]);
  });
  it("is said once when it is the same everywhere", () => {
    expect(linesOf(variable({ "": "a" }), ENVIRONMENTS)).toMatchObject([{ environments: [], value: { value: "a" } }]);
  });
  it("can be missing", () => {
    expect(isMissing(variable({ dev: "a" }), ENVIRONMENTS)).toBe(true);
    expect(isMissing(variable({ "": "" }), ENVIRONMENTS)).toBe(false);
  });
});

it("names the secrets that are gone", () => {
  expect(goneSecrets(variable({ "": "{{secret:a}}" }, { secrets: [{ name: "a", exists: false }, { name: "b", exists: true }] }))).toEqual(["a"]);
});

describe("editing", () => {
  it("sends back what it was given", () => {
    const values = { "": "a", dev: "{{secret:shop-key}}", test: "{{totp:shop-code}}", prod: "" };
    expect(valuesFrom(draftsOf(variable(values), ENVIRONMENTS))).toEqual(values);
  });
  it("starts with one text for all of them, and an environment without its own value is left out", () => {
    const drafts = draftsOf(undefined, ENVIRONMENTS);
    expect(drafts[""]!.kind).toBe("text");
    expect(valuesFrom({ ...drafts, prod: { kind: "secret", text: "", secret: "{{secret:shop-key}}" } })).toEqual({ "": "", prod: "{{secret:shop-key}}" });
  });
});

it("makes a name of what is typed, and says how automations read it", () => {
  expect(cleanName("supplier key-2")).toBe("SUPPLIER_KEY_2");
  expect(checkName("2_KEY")).not.toBe("");
  expect(checkName("KEY_2")).toBe("");
  expect(lineFor("SUPPLIER_KEY")).toBe('key = platform.env("SUPPLIER_KEY")');
  expect(lineFor("PART_2")).toBe('value = platform.env("PART_2")');
});

import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const SRC = join(__dirname, "../..");
const sources = (readdirSync(SRC, { recursive: true }) as string[]).filter((f) => /\.tsx?$/.test(f) && !f.includes(".test."));

// Tailwind's outline-none also says what style the widths after it are drawn
// in, so "outline-none focus-visible:outline-2" draws nothing at all: somebody
// using the keyboard cannot see where they are. The style has to be named.
describe("the outline around what has the keyboard", () => {
  it("names its style wherever it sets a width", () => {
    const bare: string[] = [];
    for (const f of sources) {
      for (const m of readFileSync(join(SRC, f), "utf8").matchAll(/([\w-]+):outline-2(?![\w-])/g)) {
        const line = m.input.slice(m.input.lastIndexOf("\n", m.index) + 1, m.input.indexOf("\n", m.index));
        if (!line.includes(`${m[1]}:outline-solid`)) bare.push(`${f}: ${m[0]}`);
      }
    }
    expect(bare).toEqual([]);
  });
});

import { afterEach, describe, expect, it } from "vitest";

import { placedId } from "@/lib/filePlace";
import { setReferenceScheme } from "@/lib/refScheme";
import { arrivedOnly, holdFor, isWaiting, placeAt, placed, placedIn, settled, without, withoutFiles } from "./placed";

const file = (id: string, held?: string, name = "desk.png") => ({ id, name, size: 1, at: 0, held });
const [A, DESK, DESK_2] = [holdFor("a.png", ""), holdFor("desk.png", ""), holdFor("desk.png", holdFor("desk.png", ""))];
afterEach(() => setReferenceScheme("mcp"));

describe("a picture in a text", () => {
  it("is put on lines of its own where the cursor is", () => {
    expect(placeAt("Before after", 6, [A])).toEqual({ text: `Before\n\n${A}\n\nafter`, at: 8 + A.length + 2 });
    expect(placeAt("", 0, [A, DESK]).text).toBe(`${A}\n\n${DESK}\n\n`);
  });

  it("gives two of one name their own places, whichever is there first", () => {
    expect([DESK, DESK_2]).toEqual(["![Uploading desk.png…]()", "![Uploading desk.png (2)…]()"]);
    const second = settled(`${DESK}\n\nbetween\n\n${DESK_2}`, [file("two", DESK_2)]);
    expect(second).toBe(`${DESK}\n\nbetween\n\n${placed(file("two"))}`);
    expect(settled(second, [file("one", DESK), file("lib")])).toBe(`${placed(file("one"))}\n\nbetween\n\n${placed(file("two"))}`);
  });

  it("is known by any scheme of this platform", () => {
    expect([...placedIn("![a](mcp:resource:x1) [b](mcp:resource:x2) ![c](https://example.com/c.png)")]).toEqual(["x1"]);
    setReferenceScheme("acme");
    expect([...placedIn("![a](acme:resource:x1) ![b](mcp:resource:x2) ![c](other:resource:x3)")]).toEqual(["x1", "x2"]);
    expect(placedId("acme:resource:../x")).toBeUndefined();
    expect(placedId("acme:asset:x1")).toBeUndefined();
  });

  it("leaves no place behind when it is taken out or never arrived", () => {
    const text = `One\n\n${DESK}\n\nTwo\n\n${DESK_2}\n\nThree`;
    expect(without(text, DESK_2)).toBe(`One\n\n${DESK}\n\nTwo\n\nThree`);
    expect(without(text)).toBe(text);
    expect(isWaiting(text)).toBe(true);
    expect(arrivedOnly(`${text}\n\n${placed(file("x"))}`)).toBe(`One\n\nTwo\n\nThree\n\n${placed(file("x"))}`);
    expect(isWaiting(arrivedOnly(text))).toBe(false);
  });

  it("leaves the text once it is gone, and the others stay", () => {
    const text = `One\n\n${placed(file("old"))}\n\nTwo ${placed(file("new"))}\n\n${placed(file("old"))}`;
    expect(withoutFiles(text, [file("old")])).toBe(`One\n\nTwo ${placed(file("new"))}\n\n`);
    expect(withoutFiles(text, [])).toBe(text);
  });
});

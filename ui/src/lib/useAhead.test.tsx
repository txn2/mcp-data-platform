import { act, renderHook } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import { useAhead, wordsKey } from "./useAhead";

function setUp() {
  return renderHook(() => {
    const [there, setThere] = useState("");
    return { there, setThere, box: useAhead(there, wordsKey) };
  }).result;
}

type Box = ReturnType<typeof setUp>;

/** As a page does it: the address and the field hear of it together. */
const send = (box: Box, words: string) => {
  box.current.box.sent(words);
  box.current.setThere(words.trim());
};

describe("what is typed while the address follows", () => {
  it("keeps what was typed after the words were sent", () => {
    const box = setUp();
    act(() => box.current.box.set("ret"));
    act(() => { send(box, "ret"); box.current.box.set("retu"); });
    expect(box.current.there).toBe("ret");
    expect(box.current.box.value).toBe("retu");
  });

  it("keeps the space before the next word", () => {
    const box = setUp();
    act(() => box.current.box.set("sales "));
    act(() => send(box, "sales "));
    expect(box.current.box.value).toBe("sales ");
  });

  it("shows what a link or Back brings", () => {
    const box = setUp();
    act(() => box.current.box.set("sales"));
    act(() => send(box, "sales"));
    act(() => box.current.setThere("orders"));
    expect(box.current.box.value).toBe("orders");
    act(() => box.current.setThere("sales"));
    expect(box.current.box.value).toBe("sales");
  });

  it("goes back to the address when the words were not taken", () => {
    const box = setUp();
    act(() => box.current.box.set("sales"));
    act(() => box.current.box.sent("sales"));
    expect(box.current.box.value).toBe("");
  });
});

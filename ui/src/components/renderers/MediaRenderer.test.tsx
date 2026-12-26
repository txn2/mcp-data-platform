import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { AudioRenderer, VideoRenderer } from "./MediaRenderer";

afterEach(() => { cleanup(); Reflect.deleteProperty(HTMLMediaElement.prototype, "error"); });

const file = { contentUrl: "/content", contentType: "audio/mpeg", fileName: "call.mp3" };

describe("a recording", () => {
  it.each([["sound", AudioRenderer], ["video", VideoRenderer]])("shows its player: %s", (_, Player) => {
    render(<Player {...file} />);
    expect(screen.getByLabelText("call.mp3", { selector: "audio, video" })).toHaveAttribute("src", "/content");
    expect(screen.queryByText("This browser cannot play the file")).toBeNull();
  });

  it("says so when it cannot be played", () => {
    render(<AudioRenderer {...file} />);
    fireEvent.error(screen.getByLabelText("call.mp3", { selector: "audio, video" }));
    expect(screen.getByText("This browser cannot play the file")).toBeInTheDocument();
  });

  it("says so when it had failed before the page was drawn", () => {
    // jsdom plays nothing, and so has no error of its own to take the place of.
    Object.defineProperty(HTMLMediaElement.prototype, "error", { configurable: true, get: () => ({ code: 4 }) });
    render(<AudioRenderer {...file} />);
    expect(screen.getByText("This browser cannot play the file")).toBeInTheDocument();
  });
});

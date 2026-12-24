import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, fireEvent, act, within } from "@testing-library/react";
import { HtmlRenderer } from "./HtmlRenderer";
import { DocActionsContext, type DocAction } from "./docActions";
import { useAuthStore } from "@/stores/auth";
import { OPEN_LINK_MESSAGE, withAssetLinks } from "@/lib/assetLinks";

const DECK = `<!DOCTYPE html><html><head><script src="/portal/vendor/reveal/reveal.js"></script></head><body><div class="reveal"><div class="slides"><section>One</section></div></div></body></html>`;
const DASHBOARD = `<!DOCTYPE html><html><head><title>Revenue</title></head><body><h1>Revenue</h1></body></html>`;

afterEach(() => {
  vi.restoreAllMocks();
});

/** jsdom has no fullscreen API; this stands one up for a test that needs it. */
function enableFullscreen(): void {
  Object.defineProperty(document, "fullscreenEnabled", { configurable: true, value: true });
}

/** The presented frame: the one without the modals grant. */
function presentedFrame(container: HTMLElement): HTMLIFrameElement {
  return container.querySelector('iframe[sandbox="allow-scripts allow-downloads"]')!;
}

describe("HtmlRenderer", () => {
  it("frames the document as srcdoc, sandboxed without a same-origin grant, with fullscreen permitted", () => {
    const { container } = render(<HtmlRenderer content={DECK} />);
    const frame = container.querySelector("iframe");
    expect(frame).not.toBeNull();
    // srcdoc, not a blob: URL, so a root-relative script path in the artifact
    // resolves against the page (#1767).
    expect(frame).toHaveAttribute("srcdoc", withAssetLinks(DECK));
    expect(frame).not.toHaveAttribute("src");
    // allow-downloads lets a download the reader starts go ahead (#2127);
    // there is still no allow-same-origin.
    expect(frame).toHaveAttribute("sandbox", "allow-scripts allow-downloads");
    expect(frame).toHaveAttribute("allow", "fullscreen; autoplay; encrypted-media; picture-in-picture");
  });

  it("offers no Present control where the browser cannot fullscreen", () => {
    Object.defineProperty(document, "fullscreenEnabled", { configurable: true, value: false });
    render(<HtmlRenderer content={DECK} />);
    expect(screen.queryByRole("button", { name: /present/i })).toBeNull();
  });

  it("Present fullscreens the frame and moves focus into it", () => {
    enableFullscreen();
    const requestFullscreen = vi.fn(() => Promise.resolve());
    HTMLIFrameElement.prototype.requestFullscreen = requestFullscreen;
    const { container } = render(<HtmlRenderer content={DECK} />);
    const frame = presentedFrame(container);
    const focus = vi.spyOn(frame, "focus");

    fireEvent.click(screen.getByRole("button", { name: /present/i }));

    expect(requestFullscreen).toHaveBeenCalledTimes(1);
    expect(focus).toHaveBeenCalledTimes(1);
  });

  it("a refused fullscreen request still hands the keyboard to the frame", async () => {
    enableFullscreen();
    HTMLIFrameElement.prototype.requestFullscreen = vi.fn(() => Promise.reject(new Error("denied")));
    const { container } = render(<HtmlRenderer content={DECK} />);
    const frame = presentedFrame(container);
    const focus = vi.spyOn(frame, "focus");

    fireEvent.click(screen.getByRole("button", { name: /present/i }));
    await Promise.resolve();

    expect(focus).toHaveBeenCalledTimes(1);
  });

  it("renders the controls in the page's slot when it has one, above the frame otherwise (#1769)", () => {
    enableFullscreen();
    const slot = document.createElement("div");
    document.body.appendChild(slot);
    const { container, unmount } = render(<HtmlRenderer content={DECK} controlsSlot={slot} />);
    expect(slot.querySelector("button")).not.toBeNull();
    // The slides are turned beside the frame. Present and Export PDF are the page's.
    expect(within(slot).getByRole("button", { name: "Present" })).toBeInTheDocument();
    expect(within(container).queryByRole("button", { name: "Present" })).toBeNull();
    unmount();
    slot.remove();

    const inline = render(<HtmlRenderer content={DECK} pdfUrl="/api/v1/portal/assets/a1/pdf" />);
    const buttons = inline.container.querySelectorAll("button");
    expect([...buttons].map((b) => b.getAttribute("aria-label") ?? b.textContent)).toEqual(["Present", "Export PDF", "Previous slide", "Next slide", "All slides"]);
    // The controls come before the frame in the document, so a reader tabbing
    // through the page reaches them first.
    expect(buttons[0]!.compareDocumentPosition(presentedFrame(inline.container)) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("offers All slides only for a document on the served runtime, and asks the runtime for it by message", () => {
    const { container, unmount } = render(<HtmlRenderer content={DASHBOARD} />);
    expect(screen.queryByRole("button", { name: "All slides" })).toBeNull();
    unmount();

    const deck = render(<HtmlRenderer content={DECK} />);
    const frame = presentedFrame(deck.container);
    const postMessage = vi.spyOn(frame.contentWindow!, "postMessage");
    const focus = vi.spyOn(frame, "focus");

    fireEvent.click(screen.getByRole("button", { name: "All slides" }));

    expect(postMessage).toHaveBeenCalledWith(JSON.stringify({ method: "toggleOverview", args: [] }), "*");
    expect(focus).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "Next slide" }));
    expect(postMessage).toHaveBeenLastCalledWith(JSON.stringify({ method: "next", args: [] }), "*");
    expect(container.querySelector("iframe")).toBeNull();
  });

  it("Export PDF downloads the document's PDF from the route beside its content (#1983)", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(new Blob(["%PDF-1.7"]), {
        status: 200,
        headers: { "Content-Type": "application/pdf", "Content-Disposition": 'inline; filename="Q3 review.pdf"' },
      }),
    );
    const createURL = vi.fn(() => "blob:pdf");
    URL.createObjectURL = createURL;
    URL.revokeObjectURL = vi.fn();
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);

    render(<HtmlRenderer content={DECK} pdfUrl="/api/v1/portal/assets/a1/pdf" />);
    const button = screen.getByRole("button", { name: /export pdf/i });
    expect(button).toHaveAttribute("title", expect.stringMatching(/one page per slide/));
    await act(async () => {
      fireEvent.click(button);
    });

    expect(fetchMock).toHaveBeenCalledWith("/api/v1/portal/assets/a1/pdf", { credentials: "same-origin" });
    expect(createURL).toHaveBeenCalledTimes(1);
    expect(click).toHaveBeenCalledTimes(1);
    const anchor = click.mock.contexts[0] as HTMLAnchorElement;
    expect(anchor.download).toBe("Q3 review.pdf");
    expect(document.querySelector("iframe[sandbox*='allow-modals']")).toBeNull();
    expect(screen.getByRole("button", { name: /export pdf/i })).toBeEnabled();
  });

  it("says why when the PDF could not be made", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response("The PDF renderer is not available. Try again shortly.", { status: 503 }),
    );
    render(<HtmlRenderer content={DASHBOARD} pdfUrl="/portal/view/tok/pdf" />);
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: /export pdf/i }));
    });
    expect(screen.getByRole("alert")).toHaveTextContent("The PDF renderer is not available");
  });

  it("offers no Export PDF without a PDF route", () => {
    render(<HtmlRenderer content={DECK} />);
    expect(screen.queryByRole("button", { name: /export pdf/i })).toBeNull();
  });
});

describe("HtmlRenderer video embeds (#2069)", () => {
  const PLAYER = `<!DOCTYPE html><html><head></head><body><iframe src="https://www.youtube.com/embed/M7lc1UVf-VE"></iframe></body></html>`;

  afterEach(() => {
    useAuthStore.setState({ user: null });
  });

  it("enforces the deployment's embed hosts inside the frame in the portal", () => {
    useAuthStore.setState({ user: { user_id: "u1", roles: [], is_admin: false, embed_hosts: ["https://fast.wistia.net"] } });
    const { container } = render(<HtmlRenderer content={DASHBOARD} />);
    const doc = container.querySelector("iframe")!.getAttribute("srcdoc")!;
    expect(doc).toContain(
      `<meta http-equiv="Content-Security-Policy" content="frame-src 'self' blob: data: https://fast.wistia.net; media-src 'self' blob: data: https://fast.wistia.net">`,
    );
    expect(doc.indexOf("Content-Security-Policy")).toBeLessThan(doc.indexOf("<title>"));
  });

  it("adds no policy where no list was given: the share page's header carries it", () => {
    const { container } = render(<HtmlRenderer content={DASHBOARD} />);
    expect(container.querySelector("iframe")).toHaveAttribute("srcdoc", withAssetLinks(DASHBOARD));
  });

  it("opens a card's video only for a message from its own frame naming a YouTube or Vimeo id", () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    const { container } = render(<HtmlRenderer content={PLAYER} />);
    const frame = container.querySelector("iframe")!;
    expect(frame.getAttribute("srcdoc")).toContain(`data-mcp-video="youtube:M7lc1UVf-VE"`);

    act(() => {
      window.dispatchEvent(new MessageEvent("message", { data: { type: "mcp:open-video", video: "youtube:M7lc1UVf-VE" }, source: window }));
    });
    expect(open).not.toHaveBeenCalled();

    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", { data: { type: "mcp:open-video", video: "https://evil.example.com" }, source: frame.contentWindow }),
      );
    });
    expect(open).not.toHaveBeenCalled();

    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", { data: { type: "mcp:open-video", video: "youtube:M7lc1UVf-VE" }, source: frame.contentWindow }),
      );
    });
    expect(open).toHaveBeenCalledWith("https://www.youtube.com/watch?v=M7lc1UVf-VE", "_blank", "noopener,noreferrer");
  });
});

describe("HtmlRenderer links (#2501)", () => {
  it("frames the document with the link handler ahead of its own scripts", () => {
    const { container } = render(<HtmlRenderer content={DECK} />);
    const doc = container.querySelector("iframe")!.getAttribute("srcdoc")!;
    expect(doc.indexOf(OPEN_LINK_MESSAGE)).toBeGreaterThan(-1);
    expect(doc.indexOf(OPEN_LINK_MESSAGE)).toBeLessThan(doc.indexOf("reveal.js"));
  });

  it("opens a link only for its own frame and only for http, https and mailto", () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    const { container } = render(<HtmlRenderer content={DASHBOARD} />);
    const frame = container.querySelector("iframe")!;
    const send = (url: string, source: Window | null) =>
      act(() => {
        window.dispatchEvent(new MessageEvent("message", { data: { type: OPEN_LINK_MESSAGE, url }, source }));
      });

    send("https://example.com/", window);
    send("javascript:alert(1)", frame.contentWindow);
    send("data:text/html,x", frame.contentWindow);
    send("file:///etc/passwd", frame.contentWindow);
    expect(open).not.toHaveBeenCalled();

    send("https://example.com/", frame.contentWindow);
    send("mailto:a@example.com", frame.contentWindow);
    expect(open.mock.calls).toEqual([
      ["https://example.com/", "_blank", "noopener,noreferrer"],
      ["mailto:a@example.com", "_blank", "noopener,noreferrer"],
    ]);
  });
});

// #2601: on a phone the asset page takes the document's own controls as data,
// for its More menu, and the renderer draws no buttons of its own.
describe("HtmlRenderer handing its controls to the page", () => {
  it("registers Present, All slides and Export PDF and renders none of them", () => {
    enableFullscreen();
    const register = vi.fn();
    render(
      <DocActionsContext.Provider value={register}>
        <HtmlRenderer content={DECK} pdfUrl="/api/v1/portal/assets/a1/pdf" />
      </DocActionsContext.Provider>,
    );
    const last = register.mock.calls[register.mock.calls.length - 1]![0] as DocAction[];
    expect(last.map((a) => a.label)).toEqual(["Present", "All slides", "Export PDF"]);
    expect(screen.queryByRole("button", { name: /present/i })).toBeNull();
    expect(screen.queryByRole("group", { name: "Slides" })).toBeNull();
    expect(screen.queryByRole("button", { name: /export pdf/i })).toBeNull();
  });

  it("takes them back when it goes", () => {
    const register = vi.fn();
    const { unmount } = render(
      <DocActionsContext.Provider value={register}>
        <HtmlRenderer content={DASHBOARD} pdfUrl="/pdf" />
      </DocActionsContext.Provider>,
    );
    unmount();
    expect(register).toHaveBeenLastCalledWith([]);
  });
});

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import {
  DownloadButton,
  NOTICES_HEADER,
  isStandaloneType,
  readNotices,
  standaloneFileName,
  standaloneUrlFor,
  storedSourceUrlFor,
} from "./StandaloneDownload";

describe("standalone download URLs", () => {
  it("puts the standalone route beside each content route a page downloads from", () => {
    expect(standaloneUrlFor("/api/v1/portal/assets/a1/content")).toBe("/api/v1/portal/assets/a1/standalone");
    expect(standaloneUrlFor("/portal/view/tok/content")).toBe("/portal/view/tok/standalone");
    expect(standaloneUrlFor("/portal/view/tok/items/a1/content")).toBe("/portal/view/tok/items/a1/standalone");
    expect(standaloneUrlFor("/api/v1/portal/assets/a1/content?x=1")).toBe("/api/v1/portal/assets/a1/standalone");
  });

  it("has none for a version or a signed URL, which download as stored", () => {
    expect(standaloneUrlFor("/api/v1/portal/assets/a1/versions/3/content")).toBeNull();
    expect(standaloneUrlFor("/api/v1/portal/content/abc?sig=x")).toBeNull();
    expect(standaloneUrlFor("/api/v1/admin/assets/a1/content")).toBeNull();
  });

  it("asks the content route for the source as stored", () => {
    expect(storedSourceUrlFor("/portal/view/tok/content")).toBe("/portal/view/tok/content?source=stored");
    expect(storedSourceUrlFor("/a/content?x=1")).toBe("/a/content?x=1&source=stored");
  });

  it("names the file for the asset, with .html", () => {
    expect(standaloneFileName("Quarterly deck.jsx")).toBe("Quarterly deck.html");
    expect(standaloneFileName("deck")).toBe("deck.html");
  });

  it("offers it for HTML and JSX alone", () => {
    expect(isStandaloneType("text/html")).toBe(true);
    expect(isStandaloneType("text/jsx")).toBe(true);
    expect(isStandaloneType("text/csv")).toBe(false);
    expect(isStandaloneType("application/pdf")).toBe(false);
  });

  it("reads the notices header and ignores what it cannot read", () => {
    const header = encodeURIComponent(JSON.stringify([{ url: "https://cdn.example.org/a.js", reason: "could not be fetched" }]));
    expect(readNotices(header)).toEqual([{ url: "https://cdn.example.org/a.js", reason: "could not be fetched" }]);
    expect(readNotices(null)).toEqual([]);
    expect(readNotices("%%%")).toEqual([]);
    expect(readNotices(encodeURIComponent('{"url":"x"}'))).toEqual([]);
  });
});

describe("DownloadButton", () => {
  const fetchMock = vi.fn();
  const clicked: string[] = [];

  beforeEach(() => {
    fetchMock.mockReset();
    clicked.length = 0;
    vi.stubGlobal("fetch", fetchMock);
    URL.createObjectURL = vi.fn(() => "blob:x");
    URL.revokeObjectURL = vi.fn();
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      clicked.push(this.download);
    });
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("is a plain link for any other type, as before", () => {
    render(<DownloadButton contentUrl="/api/v1/portal/assets/a1/content" name="data.csv" contentType="text/csv" />);
    const link = screen.getByRole("link", { name: /download/i });
    expect(link.getAttribute("href")).toBe("/api/v1/portal/assets/a1/content");
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("saves the standalone file with no dialog when nothing was left out", async () => {
    fetchMock.mockResolvedValue(new Response("<html></html>", { status: 200 }));
    render(<DownloadButton contentUrl="/api/v1/portal/assets/a1/content" name="deck.html" contentType="text/html" />);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    await waitFor(() => expect(clicked).toEqual(["deck.html"]));
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/portal/assets/a1/standalone", expect.objectContaining({ credentials: "include", headers: {} }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("names the files left as URLs after saving", async () => {
    const notices = encodeURIComponent(JSON.stringify([{ url: "http://127.0.0.1/x.png", reason: "could not be fetched: refused" }]));
    fetchMock.mockResolvedValue(new Response("<html></html>", { status: 200, headers: { [NOTICES_HEADER]: notices } }));
    render(<DownloadButton contentUrl="/portal/view/tok/content" name="dash.jsx" contentType="text/jsx" />);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    const card = await screen.findByTestId("download-status");
    expect(card).toHaveTextContent("Downloaded, with parts missing");
    expect(card).toHaveTextContent("1 part could not be put in the file. It shows only when you are online.");
    fireEvent.click(within(card).getByRole("button", { name: "What is missing?" }));
    expect(within(card).getByRole("list", { name: "Missing parts" })).toHaveTextContent("127.0.0.1/x.png");
    expect(clicked).toEqual(["dash.html"]);
  });

  it("offers the source as stored when the asset reads platform data, and Cancel saves nothing", async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ error: "platform_data", reasons: ["it embeds a form, which submits to the platform"] }), { status: 409 }),
    );
    render(<DownloadButton contentUrl="/api/v1/portal/assets/a1/content" name="survey.html" contentType="text/html" />);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    expect(await screen.findByText("An offline copy would not work")).toBeTruthy();
    expect(screen.getByText(/embeds a form/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(clicked).toEqual([]);

    fetchMock.mockResolvedValueOnce(new Response(JSON.stringify({ reasons: ["x"] }), { status: 409 }));
    fetchMock.mockResolvedValueOnce(new Response("<html>stored</html>", { status: 200 }));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    await act(async () => fireEvent.click(await screen.findByRole("button", { name: "Get the original file" })));
    await waitFor(() => expect(clicked).toEqual(["survey.html"]));
    expect(fetchMock).toHaveBeenLastCalledWith("/api/v1/portal/assets/a1/content?source=stored", expect.objectContaining({ credentials: "include", headers: {} }));
  });

  it("says why a JSX asset did not build", async () => {
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ error: "build_failed", reasons: ['imports "lodash"'] }), { status: 422 }));
    render(<DownloadButton contentUrl="/api/v1/portal/assets/a1/content" name="a.jsx" contentType="text/jsx" />);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    expect(await screen.findByText("The offline copy could not be made")).toBeTruthy();
    expect(screen.getByText(/lodash/)).toBeTruthy();
  });

  it("says a page with data would have no numbers, and one too large that it is", async () => {
    fetchMock.mockResolvedValueOnce(new Response(JSON.stringify({ reasons: ["it calls an endpoint, which answers it only from the platform"] }), { status: 409 }));
    render(<DownloadButton contentUrl="/api/v1/portal/assets/a1/content" name="a.jsx" contentType="text/jsx" />);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    expect(await screen.findByText("An offline copy would have no numbers")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    fetchMock.mockResolvedValueOnce(new Response("too large", { status: 413 }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    expect(await screen.findByText("Too large for one file")).toBeTruthy();
  });

  it("stops when it is canceled: nothing is saved, and it can be started again", async () => {
    let signal: AbortSignal | undefined;
    let answer!: (r: Response) => void;
    fetchMock.mockImplementationOnce((_: string, init: RequestInit) => {
      signal = init.signal!;
      return new Promise<Response>((resolve) => (answer = resolve));
    });
    render(<DownloadButton contentUrl="/api/v1/portal/assets/a1/content" name="deck.html" contentType="text/html" />);
    fireEvent.click(screen.getByRole("button", { name: "Download" }));
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    expect(signal!.aborted).toBe(true);
    expect(screen.queryByTestId("download-status")).toBeNull();
    // An answer that was already on its way is dropped.
    await act(async () => answer(new Response("<html></html>", { status: 200 })));
    expect(clicked).toEqual([]);
    fetchMock.mockResolvedValueOnce(new Response("<html></html>", { status: 200 }));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    await waitFor(() => expect(clicked).toEqual(["deck.html"]));
  });

  it("counts down after too many downloads, and then lets it be tried again", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    fetchMock.mockResolvedValueOnce(new Response("busy", { status: 429, headers: { "Retry-After": "2" } }));
    render(<DownloadButton contentUrl="/portal/view/tok/content" name="deck.html" contentType="text/html" />);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    expect(await screen.findByText("Too many downloads at once", { selector: "[aria-hidden]" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Try again" })).toBeDisabled();
    await act(async () => vi.advanceTimersByTimeAsync(3000));
    expect(screen.getByText("You can try again now.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Try again" })).toBeEnabled();
    vi.useRealTimers();
  });

  it("sends the page's own read headers", async () => {
    fetchMock.mockResolvedValue(new Response("<html></html>", { status: 200 }));
    render(
      <DownloadButton
        contentUrl="/api/v1/portal/assets/a1/content"
        name="deck.html"
        contentType="text/html"
        authHeaders={() => ({ "X-API-Key": "k" })}
      />,
    );
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/portal/assets/a1/standalone", expect.objectContaining({ headers: { "X-API-Key": "k" } }));
  });

  // #2614: a failure has Try again, not silence.
  it("says when the platform could not be reached, and Try again starts it over", async () => {
    fetchMock.mockRejectedValueOnce(new Error("offline"));
    render(<DownloadButton contentUrl="/api/v1/portal/assets/a1/content" name="a.html" contentType="text/html" />);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    const toast = await screen.findByTestId("download-failure");
    expect(toast).toHaveTextContent("Your connection dropped. Check that you are online, then try again.");
    fetchMock.mockResolvedValueOnce(new Response("<html></html>", { status: 200 }));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Try again" })));
    await waitFor(() => expect(clicked).toEqual(["a.html"]));
    expect(screen.queryByTestId("download-failure")).toBeNull();
  });

  it("says what to do when the server failed, and offers the original file", async () => {
    fetchMock.mockResolvedValue(new Response("boom", { status: 500 }));
    render(<DownloadButton contentUrl="/api/v1/portal/assets/a1/content" name="a.html" contentType="text/html" />);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Download" })));
    expect(await screen.findByTestId("download-failure")).toHaveTextContent("Something went wrong on our side. Try again in a minute.");
    expect(screen.getByRole("button", { name: "Get the original file" })).toBeEnabled();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("button", { name: "Download" })).not.toHaveAttribute("aria-disabled");
  });

  it("says it is preparing until the platform answers, and a second click starts nothing", async () => {
    let answer!: (r: Response) => void;
    fetchMock.mockReturnValue(new Promise<Response>((resolve) => (answer = resolve)));
    render(<DownloadButton contentUrl="/api/v1/portal/assets/a1/content" name="deck.html" contentType="text/html" />);
    fireEvent.click(screen.getByRole("button", { name: "Download" }));
    const busy = await screen.findByRole("button", { name: "Downloading…" });
    expect(busy).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("download-status")).toHaveTextContent("Preparing the file…");
    fireEvent.click(busy);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    await act(async () => answer(new Response("<html></html>", { status: 200 })));
    await waitFor(() => expect(clicked).toEqual(["deck.html"]));
    expect(screen.getByRole("button", { name: "Download" })).not.toHaveAttribute("aria-disabled");
  });
});

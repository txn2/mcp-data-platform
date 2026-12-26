import { describe, it, expect, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import { ContentRenderer } from "./ContentRenderer";

// LAZY_RENDERER_WAIT bounds a wait on a renderer ContentRenderer loads with
// lazy(): the dynamic import resolves in milliseconds alone and past the
// default 1s under verify's parallel lanes, which failed the JSON case there.
const LAZY_RENDERER_WAIT = { timeout: 5_000 };

const CONTENT_URL = "/api/v1/portal/assets/a1/content";

describe("ContentRenderer routing", () => {
  it("renders a JSON asset as a searchable tree, not raw text", () => {
    // The motivating case of issue #1007: a stored application/json asset used
    // to land in a plain <pre> block.
    render(
      <ContentRenderer
        contentType="application/json"
        content='{"total":1,"results":[{"id":1,"name":"acme"}]}'
        fileName="export.json"
      />,
    );

    return waitFor(() => {
      expect(screen.getByRole("tree", { name: /json document/i })).toBeInTheDocument();
      expect(screen.getByLabelText("Search names and values")).toBeInTheDocument();
    }, LAZY_RENDERER_WAIT);
  });

  it("reclassifies a mislabeled asset from its content", () => {
    // An asset stored before the server settled types still carries
    // application/octet-stream; the client rules give it the JSON viewer anyway.
    render(
      <ContentRenderer
        contentType="application/octet-stream"
        content='{"results":[{"id":1}]}'
        contentUrl={CONTENT_URL}
      />,
    );

    return waitFor(() => {
      expect(screen.getByRole("tree", { name: /json document/i })).toBeInTheDocument();
    }, LAZY_RENDERER_WAIT);
  });

  it("renders an image from the content URL", async () => {
    render(
      <ContentRenderer
        contentType="image/png"
        contentUrl={CONTENT_URL}
        fileName="chart.png"
        sizeBytes={4096}
      />,
    );

    const img = await screen.findByAltText("chart.png", {}, LAZY_RENDERER_WAIT);
    expect(img).toHaveAttribute("src", CONTENT_URL);
    expect(await screen.findByLabelText("Zoom in", {}, LAZY_RENDERER_WAIT)).toBeInTheDocument();
  });

  it("renders audio and video players pointed at the content URL", async () => {
    const { unmount } = render(
      <ContentRenderer contentType="audio/mpeg" contentUrl={CONTENT_URL} fileName="clip.mp3" />,
    );
    await waitFor(() => {
      expect(document.querySelector("audio")).toHaveAttribute("src", CONTENT_URL);
    }, LAZY_RENDERER_WAIT);
    unmount();

    render(<ContentRenderer contentType="video/mp4" contentUrl={CONTENT_URL} fileName="clip.mp4" />);
    await waitFor(() => {
      expect(document.querySelector("video")).toHaveAttribute("src", CONTENT_URL);
    }, LAZY_RENDERER_WAIT);
  });

  it("renders a PDF through our own viewer, not the browser's plugin", async () => {
    // The plugin honoured the document's /OpenAction, so a file exported with
    // "print on open" raised the print dialog at a reader who had asked only
    // to look at it (#1783). Sandboxing was no answer -- Chrome refuses to
    // instantiate the plugin inside any sandboxed frame. The viewer is PDF.js
    // now, which executes no document-level action at all.
    render(<ContentRenderer contentType="application/pdf" contentUrl={CONTENT_URL} fileName="report.pdf" />);

    // The viewer is loaded on first use, which on a loaded machine takes
    // longer than the default second.
    const frame = await screen.findByLabelText("report.pdf", {}, LAZY_RENDERER_WAIT);
    expect(frame.tagName).not.toBe("OBJECT");
    expect(document.querySelector('object[type="application/pdf"]')).toBeNull();
    // Download stays reachable whatever the viewer does with the document.
    expect(screen.getAllByRole("link", { name: /Download/ })[0]).toHaveAttribute(
      "href",
      CONTENT_URL,
    );
  });

  it("shows a metadata card for an unrecognized binary type, never raw bytes", () => {
    render(
      <ContentRenderer
        contentType="application/zip"
        contentUrl={CONTENT_URL}
        fileName="bundle.zip"
        sizeBytes={2048}
      />,
    );

    expect(screen.getByText(/No preview available for this file type/i)).toBeInTheDocument();
    expect(screen.getByRole("group", { name: "bundle.zip" })).toHaveTextContent("ZIP archive, 2 KB");
    expect(screen.getByRole("link", { name: /download/i })).toHaveAttribute("href", CONTENT_URL);
  });

  it("opens an Excel workbook as its sheets, read from the content route (#2952)", async () => {
    const fetchMock = vi.fn(async () =>
      new Response(
        JSON.stringify({
          sheets: [{ name: "Sheet1", hidden: false, rows: 2, columns: 2, header_row: 1, comments: [] }],
          page: { sheet: "Sheet1", from: 1, rows: [{ n: 1, cells: ["Item", "Amount"] }, { n: 2, cells: ["Hosting", "$1,200.00"] }], has_more: false, next: 0 },
        }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      ),
    );
    vi.stubGlobal("fetch", fetchMock);
    try {
      render(
      <ContentRenderer
        contentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
        contentUrl={CONTENT_URL}
        fileName="sales.xlsx"
        sizeBytes={2048}
      />,
    );

      await waitFor(() => expect(screen.getByText("Hosting")).toBeInTheDocument(), LAZY_RENDERER_WAIT);
      expect(String((fetchMock.mock.calls[0] as unknown[])[0])).toBe(`${CONTENT_URL}?sheets=1&row=1&rows=500`);
      const link = screen.getByRole("link", { name: /download/i });
      expect(link).toHaveAttribute("href", CONTENT_URL);
      expect(link).toHaveAttribute("download", "sales.xlsx");
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("falls back to the metadata card when a URL family has no URL", () => {
    render(<ContentRenderer contentType="image/png" fileName="chart.png" sizeBytes={10} />);
    expect(screen.getByText(/No preview available for this file type/i)).toBeInTheDocument();
  });

  // Every family's viewer is loaded on demand (#1355), so the table arrives a
  // tick after the render rather than during it.
  it("renders a CSV asset as a table", async () => {
    render(<ContentRenderer contentType="text/csv" content={"id,name\n1,acme\n"} fileName="rows.csv" />);
    expect(await screen.findByRole("table", {}, LAZY_RENDERER_WAIT)).toBeInTheDocument();
    expect(screen.getByText("acme")).toBeInTheDocument();
  });

  it("renders a TSV asset with the same table viewer", async () => {
    render(
      <ContentRenderer
        contentType="text/tab-separated-values"
        content={"id\tname\n1\tacme\n"}
        fileName="rows.tsv"
      />,
    );
    expect(await screen.findByRole("table", {}, LAZY_RENDERER_WAIT)).toBeInTheDocument();
    expect(screen.getByText("acme")).toBeInTheDocument();
  });

  it("renders content declared text/plain that sniffs as HTML as text, not markup", async () => {
    // The client half of the active-type rule. Rendering this as HTML would
    // execute author-controlled markup on the platform's own origin.
    const html = "<!DOCTYPE html>\n<b id=\"payload\">not markup</b>";
    const { container } = render(<ContentRenderer contentType="text/plain" content={html} />);

    await waitFor(() => expect(container.querySelector("pre")).not.toBeNull(), LAZY_RENDERER_WAIT);
    expect(container.querySelector("#payload")).toBeNull();
    expect(container.querySelector("pre")?.textContent).toContain("<b id=");
  });
});

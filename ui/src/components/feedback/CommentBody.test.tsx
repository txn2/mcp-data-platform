import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

vi.mock("@/api/portal/hooks", () => ({
  useDirectoryNames: vi.fn(),
}));

const drawn = vi.fn();
vi.mock("@/components/renderers/MermaidBlock", async () => {
  const { useEffect } = await import("react");
  return {
    default: function Drawn({ content }: { content: string }) {
      useEffect(() => { drawn(content); }, [content]);
      return <figure>{content}</figure>;
    },
  };
});

import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { CommentBody } from "./CommentBody";
import { useDirectoryNames } from "@/api/portal/hooks";

const mockNames = vi.mocked(useDirectoryNames);

beforeEach(() => {
  mockNames.mockReturnValue({ "marcus.johnson@example.com": "Marcus Johnson" });
});

describe("CommentBody mentions", () => {
  // The body stores an address; the reader sees a name. Storing the name would
  // go stale, so the chip resolves it at render time.
  it("renders a delivered mention as a name chip", () => {
    render(
      <CommentBody
        body="@marcus.johnson(example.com) please review"
        mentions={["marcus.johnson@example.com"]}
      />,
    );

    expect(screen.getByText("@Marcus Johnson")).toBeInTheDocument();
    expect(screen.getByText("@Marcus Johnson")).toHaveAttribute(
      "title",
      "marcus.johnson@example.com",
    );
    expect(screen.getByText(/please review/)).toBeInTheDocument();
  });

  it("falls back to the address when the directory does not know the person", () => {
    render(
      <CommentBody
        body="@outside.contractor(example.com) fyi"
        mentions={["outside.contractor@example.com"]}
      />,
    );
    expect(screen.getByText("@outside.contractor@example.com")).toBeInTheDocument();
  });

  // A token naming someone outside the audience was never recorded and
  // notified nobody, so chipping it would tell every reader they were tagged.
  it("leaves an undelivered mention as plain text", () => {
    const { container } = render(
      <CommentBody body="@outside.contractor(example.com) fyi" mentions={[]} />,
    );
    expect(container.querySelector(".text-primary")).toBeNull();
    expect(container.textContent).toContain("@outside.contractor(example.com) fyi");
  });

  it("renders a body with no mentions as plain text", () => {
    render(<CommentBody body="looks good to me" />);
    expect(screen.getByText("looks good to me")).toBeInTheDocument();
  });
});

describe("CommentBody Markdown (#2214)", () => {
  it("renders emphasis, code, lists, headings and tables rather than their syntax", () => {
    const { container } = render(
      <CommentBody body={"## Changed\n\n**Fixed** the `join`.\n\n- one\n- two\n\n| a | b |\n| - | - |\n| 1 | 2 |"} />,
    );
    expect(container.querySelector("h2")).toHaveTextContent("Changed");
    expect(container.querySelector("strong")).toHaveTextContent("Fixed");
    expect(container.querySelector("code")).toHaveTextContent("join");
    expect(container.querySelectorAll("li")).toHaveLength(2);
    expect(container.querySelector("table")).not.toBeNull();
    expect(container.textContent).not.toContain("**");
  });

  it("keeps a plain-text body's single line breaks", () => {
    const { container } = render(<CommentBody body={"first line\nsecond line"} />);
    expect(container.querySelectorAll("br")).toHaveLength(1);
    expect(container.textContent).toContain("first line");
    expect(container.textContent).toContain("second line");
  });

  it("drops raw HTML and does not follow a script link", () => {
    const { container } = render(
      <CommentBody body={'<img src=x onerror="alert(1)"> [click](javascript:alert(1)) [ok](https://example.com)'} />,
    );
    expect(container.querySelector("img")).toBeNull();
    const links = [...container.querySelectorAll("a")];
    expect(links.some((a) => (a.getAttribute("href") ?? "").startsWith("javascript:"))).toBe(false);
    const ok = links.find((a) => a.textContent === "ok");
    expect(ok).toHaveAttribute("href", "https://example.com");
    expect(ok).toHaveAttribute("rel", "noopener noreferrer");
  });

  it("leaves a mention inside code as written", () => {
    const { container } = render(
      <CommentBody body="`@marcus.johnson(example.com)`" mentions={["marcus.johnson@example.com"]} />,
    );
    expect(container.querySelector(".text-primary")).toBeNull();
    expect(container.querySelector("code")).toHaveTextContent("@marcus.johnson(example.com)");
  });

  it("chips a delivered mention inside emphasis", () => {
    render(<CommentBody body="**ping @marcus.johnson(example.com)**" mentions={["marcus.johnson@example.com"]} />);
    expect(screen.getByText("@Marcus Johnson")).toBeInTheDocument();
  });
});

describe("CommentBody of any discussion (#3596)", () => {
  it.each([
    ["<script>alert(1)</script>\n\nafter", "script"],
    ["<svg onload=alert(1)></svg>after", "svg"],
    ["<iframe src=https://example.com></iframe>\n\nafter", "iframe"],
    ["<a href=\"javascript:alert(1)\" onclick=alert(1)>x</a>after", "a[href], [onclick]"],
    ["[x](javascript:alert(1)) [y](JaVaScRiPt:alert(1)) [z](data:text/html,<script>alert(1)</script>) after", "a[href^='java' i], a[href^='data' i]"],
    ["![x](javascript:alert(1)) after", "img, button"],
  ])("does nothing with %s", (body, forbidden) => {
    const { container } = render(<CommentBody body={body} />);
    expect(container.querySelector(forbidden)).toBeNull();
    expect(container.textContent).toContain("after");
  });

  it("loads a picture from elsewhere only when it is asked for", () => {
    const { container } = render(<CommentBody body="![The desk](https://pictures.example.com/desk.png)" />);
    expect(container.querySelector("img")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Load the picture from pictures.example.com: The desk" }));
    expect(container.querySelector("img")).toHaveAttribute("src", "https://pictures.example.com/desk.png");
    expect(container.querySelector("img")).toHaveAttribute("referrerpolicy", "no-referrer");
  });

  it("makes the number of a work item a link in its own project, and nothing else", () => {
    const { container } = render(<CommentBody body="OPS-27 waits, not XOPS-27, OPS-27b or `OPS-28`" refs={{ key: "OPS", project: "prj 1" }} />);
    const links = [...container.querySelectorAll("a")];
    expect(links.map((a) => a.textContent)).toEqual(["OPS-27"]);
    expect(links[0]!.getAttribute("href")).toMatch(/\/projects\/prj%201\/work\/OPS-27$/);
    expect(links[0]).not.toHaveAttribute("target");
  });

  it.each([
    ["asset", "/assets/x1"], ["collection", "/collections/x1"], ["prompt", "/prompts/x1"], ["knowledge_page", "/knowledge/pages/x1"], ["resource", "/resources/x1"], ["script", "/automations/x1"],
  ])("opens the %s that a link names, under the words of the link", (kind, path) => {
    const { container } = render(<CommentBody body={`See [the **May** plan](mcp:${kind}:x1).`} />);
    const link = container.querySelector("a")!;
    expect(link.getAttribute("href")!.endsWith(path)).toBe(true);
    expect(link).toHaveTextContent("the May plan");
    expect(link).not.toHaveAttribute("target");
  });

  it("shows only the words of a link that has no page, or that leaves its place", () => {
    const { container } = render(<CommentBody body={"[the warehouse](mcp:connection:(trino,main)) [up](mcp:asset:../../admin) ![a picture](mcp:asset:x1)"} />);
    expect(container.querySelector("a, img, button")).toBeNull();
    expect(container.textContent).toBe("the warehouse up a picture");
  });

  it("draws a diagram as a description does, once", async () => {
    drawn.mockClear();
    const body = "Before\n\n```mermaid\nflowchart LR\nA[\"one\\ntwo\"] --> B\n```\n\n```sql\nSELECT 1\n```";
    const { container, rerender } = render(<CommentBody body={body} />);
    expect(await screen.findByRole("figure")).toHaveTextContent("flowchart LR");
    rerender(<CommentBody body={body} mentions={[]} className="mt-1" />);
    expect(drawn).toHaveBeenCalledTimes(1);
    expect(container.querySelectorAll("pre")).toHaveLength(1);
    render(<MarkdownRenderer content={body} bare />);
    expect((await screen.findAllByRole("figure")).map((f) => f.textContent)).toEqual(Array(2).fill(container.querySelector("figure")!.textContent));
  });

  it.each([
    'flowchart LR\nA@{ shape: image, img: "https://pictures.example.com/a.png" }',
    'flowchart LR\nA@{ "\\x69mg": "https://pictures.example.com/a.png" }',
    'flowchart LR\nA["<IMG src=https://pictures.example.com/a.png>"] --> B',
    "flowchart LR\nA[<picture><source\nsrcset='https://pictures.example.com/a.png'></picture>] --> B",
    "flowchart LR\nA --> B\nclassDef x fill:URL(https://pictures.example.com/a.svg)",
    "---\nconfig:\n  themeCSS: '@import \"https://pictures.example.com/a.css\"'\n---\nflowchart LR\nA --> B",
  ])("draws a diagram that may load something from elsewhere only when it is asked for: %s", async (source) => {
    drawn.mockClear();
    render(<CommentBody body={`\`\`\`mermaid\n${source}\n\`\`\``} />);
    const ask = screen.getByRole("button", { name: "Load the diagram, with pictures from elsewhere" });
    expect(drawn).not.toHaveBeenCalled();
    fireEvent.click(ask);
    expect(await screen.findByRole("figure")).toBeInTheDocument();
  });

  it.each([
    "flowchart LR\nA[One<br/>two] <--> B[<b>Three</b>]",
    "classDiagram\nclass Shape {\n<<interface>>\n+area() int\n}",
  ])("draws a diagram with tags that load nothing at once: %s", async (source) => {
    render(<CommentBody body={`\`\`\`mermaid\n${source}\n\`\`\``} />);
    expect(await screen.findByRole("figure")).toBeInTheDocument();
  });

  it("shows a comment from before Markdown as it was typed", () => {
    const old = "2 * 3 * 4 = 24\n_low_ stock, see <b>north</b>\n1. not a list\n# not a heading";
    const { container } = render(<CommentBody plain body={old} />);
    expect(screen.getByTestId("comment-body").textContent).toBe(old);
    expect(container.querySelector("em, strong, b, ol, h1")).toBeNull();
    expect(screen.getByTestId("comment-body")).toHaveClass("whitespace-pre-wrap");
  });
});

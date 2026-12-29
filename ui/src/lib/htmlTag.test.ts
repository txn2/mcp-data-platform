import { describe, expect, it } from "vitest";

import { passQueryToForms } from "@/components/renderers/formFrames";
import { firstInHead, openTag } from "./htmlTag";
import { withVideoCards } from "./videoCards";

describe("openTag", () => {
  it("finds the tag by its whole name, in any case", () => {
    const html = `<header>x</header><HEAD class="a">`;
    expect(openTag(html, "head")).toEqual({ start: 18, end: html.length });
    expect(openTag("<p>x</p>", "head")).toBeNull();
    expect(openTag("<head", "head")).toBeNull();
  });

  it("goes on from where it is told", () => {
    expect(openTag("<a><a>", "a", 1)).toEqual({ start: 3, end: 6 });
  });
});

describe("firstInHead", () => {
  it("goes in the head, else at the start of html, after the doctype, or first", () => {
    expect(firstInHead("<!doctype html><html><head><title>", "+")).toBe("<!doctype html><html><head>+<title>");
    expect(firstInHead("<html lang=en><body>", "+")).toBe("<html lang=en><head>+</head><body>");
    expect(firstInHead(" <!DOCTYPE html><p>", "+")).toBe(" <!DOCTYPE html>+<p>");
    expect(firstInHead("<p>", "+")).toBe("+<p>");
  });
});

// Each of these took from half a minute to a minute for 1 MB, and four times as long for twice that (#3704).
describe("the steps that rewrite a document do not slow down with the square of its size", () => {
  const MB = 1024 * 1024;
  const soon = (work: () => void) => {
    const from = performance.now();
    work();
    expect(performance.now() - from).toBeLessThan(5_000);
  };

  it("reads addresses that stand in one piece beside a form's page", () => {
    const data = "1,https://example.com/a,".repeat((8 * MB) / 24);
    const page = `<iframe src="https://p.example.com/forms/a?form_embed=m"></iframe><script>var d=\`${data}\`</script>`;
    soon(() => expect(passQueryToForms(page, "t=1", true, "https://here.example.com")).toBe(page.replace("https://p.example.com/forms/a?form_embed=m", "https://here.example.com/forms/a?form_embed=m&amp;t=1")));
  });

  it("reads tags that have no end beside a video", () => {
    const page = `<iframe src="https://www.youtube.com/embed/M7lc1UVf-VE"></iframe>${"<iframe src ".repeat((8 * MB) / 12)}`;
    soon(() => expect(withVideoCards(page)).toContain('data-mcp-video="youtube:M7lc1UVf-VE"'));
  });
});

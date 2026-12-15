import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { screen, fireEvent, within } from "@testing-library/react";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { SiteDetailPage } from "./SiteDetailPage";
import { accessibilityLine, reportsBody, screenBody, screenError, scrolledLine, OPENING_REPORTS } from "./SiteCaptureReport";
import { serveSites } from "./siteTestServer";

// A capture at a width a person types (#3075), what the page loaded and
// where its steps left it (#3075), and the accessibility problems the rules
// find, listed beside the picture (#3076); a platform request a capture does
// not make says why (#3074).

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => resetSitesMock());

async function open(path = "/pricing") {
  const sent = serveSites();
  signIn("admin@example.com", true);
  renderWithQuery(<SiteDetailPage site="marketing" tab="environments" onNavigate={vi.fn()} />);
  fireEvent.click(within(await screen.findByTestId("env-prod")).getByRole("button", { name: "Capture" }));
  const dialog = await screen.findByRole("dialog", { name: "Capture a page of prod" });
  fireEvent.change(within(dialog).getByLabelText("Path"), { target: { value: path } });
  return { sent, dialog };
}

const captured = (sent: { path: string; body?: unknown }[]) => sent.find((r) => r.path.endsWith("/capture"))?.body;

function check(dialog: HTMLElement, ...labels: string[]) {
  for (const l of labels) fireEvent.click(within(dialog).getByRole("checkbox", { name: new RegExp(`^${l}`) }));
}

describe("a capture at a width (#3075)", () => {
  it("sets the width and an optional height in place of a size", async () => {
    const { sent, dialog } = await open();
    fireEvent.click(within(dialog).getByRole("button", { name: "Width" }));
    expect(within(dialog).getByText("320 to 2560")).toBeInTheDocument();
    expect(within(dialog).getByText("480 to 2000. Left empty, a desktop's.")).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "Capture" })).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText("Width (px)"), { target: { value: "1100" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));

    const shot = await within(dialog).findByTestId("captured");
    expect(captured(sent)).toEqual({ path: "/pricing", width: 1100, full_page: false });
    expect(within(shot).getByTestId("picture-line")).toHaveTextContent("PNG · 1100 × 800 px");
    expect(within(dialog).queryByTestId("capture-accessibility")).toBeNull();
  });

  it("refuses a width out of range before it is sent, naming the limits", async () => {
    const { sent, dialog } = await open();
    fireEvent.click(within(dialog).getByRole("button", { name: "Width" }));
    fireEvent.change(within(dialog).getByLabelText("Width (px)"), { target: { value: "3000" } });
    expect(within(dialog).getByRole("alert")).toHaveTextContent("Width must be from 320 to 2560 px.");
    expect(within(dialog).getByRole("button", { name: "Capture" })).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText("Width (px)"), { target: { value: "1100" } });
    fireEvent.change(within(dialog).getByLabelText("Height (px), optional"), { target: { value: "100" } });
    expect(within(dialog).getByRole("alert")).toHaveTextContent("Height must be from 480 to 2000 px.");
    fireEvent.submit(within(dialog).getByLabelText("Path").closest("form")!);
    expect(captured(sent)).toBeUndefined();
  });
});

describe("what a capture also reports (#3075, #3076)", () => {
  it("lists the problems beside the picture, the files loaded and where the steps left the page", async () => {
    const { sent, dialog } = await open();
    check(dialog, "Accessibility problems", "Files the page loaded", "Keep the page where the steps leave it");
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));

    const shot = await within(dialog).findByTestId("captured");
    expect(captured(sent)).toMatchObject({ accessibility: true, loaded: true, keep_scroll: true });
    const card = within(shot).getByTestId("capture-accessibility");
    expect(within(card).getByRole("heading", { name: "Accessibility" })).toBeInTheDocument();
    expect(within(card).getByTestId("accessibility-line")).toHaveTextContent("4 problems · 2 serious, 1 moderate, 1 minor");
    const alt = within(card).getByTestId("problem-image-alt");
    expect(alt).toHaveTextContent("Serious");
    expect(alt).toHaveTextContent("Images must have alternate text");
    expect(alt).toHaveTextContent("image-alt · 2 elements");
    expect(within(alt).getByText("main > section.hero > img")).toBeInTheDocument();
    expect(within(card).getByTestId("problem-heading-order")).toHaveTextContent("heading-order · 1 element");
    expect(within(shot).getByTestId("picture-line")).toHaveTextContent("scrolled 2,310 px down");
    const loaded = within(shot).getByTestId("capture-loaded");
    expect(loaded).toHaveTextContent("5 files loaded");
    expect(loaded).toHaveTextContent("/img/hero-1280.webp 200");
    expect(loaded).toHaveTextContent("Pictures chose: /img/hero-1280.webp for img.hero");
  });

  it("says when the rules found nothing, and when they could not run", async () => {
    let { dialog } = await open("/fixed");
    check(dialog, "Accessibility problems");
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    let card = await within(dialog).findByTestId("capture-accessibility");
    expect(card).toHaveTextContent("No problems found by the rules.");
    expect(card).toHaveTextContent("See the launch checklist in Knowledge.");
    fireEvent.keyDown(dialog, { key: "Escape" });

    ({ dialog } = await open("/broken"));
    check(dialog, "Accessibility problems");
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    card = await within(dialog).findByTestId("capture-accessibility");
    expect(card).toHaveTextContent("The check could not run on this page. The picture was drawn.");
  });

  it("gives each screen its own tab with All three", async () => {
    const { dialog } = await open();
    fireEvent.click(within(dialog).getByRole("button", { name: "All three" }));
    check(dialog, "Accessibility problems");
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    const card = await within(dialog).findByTestId("capture-accessibility");
    expect(within(card).getByTestId("accessibility-line")).toHaveTextContent("4 problems on phone · 2 serious");
    fireEvent.click(within(card).getByRole("button", { name: "Tablet · 4" }));
    expect(within(card).getByTestId("accessibility-line")).toHaveTextContent("4 problems on tablet");
  });

  it("says why a platform address was not loaded", async () => {
    const { dialog } = await open("/forms");
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    const shot = await within(dialog).findByTestId("captured");
    expect(shot).toHaveTextContent("https://platform.example.com/api/v1/portal/me Not loaded by a capture: only form pages and endpoint reads at the platform's address are");
    expect(shot).toHaveTextContent("/media/team.jpg 404");
  });
});

describe("report helpers", () => {
  it("send nothing unless asked", () => {
    expect(reportsBody(OPENING_REPORTS)).toEqual({});
    expect(screenBody({ width: "1100", height: "" })).toEqual({ width: 1100 });
    expect(screenBody({ width: "1100", height: "900" })).toEqual({ width: 1100, height: 900 });
  });

  it("check a screen as typed", () => {
    expect(screenError({ width: "320", height: "" })).toBe("");
    expect(screenError({ width: "2560", height: "2000" })).toBe("");
    expect(screenError({ width: "", height: "" })).toBe("Width must be from 320 to 2560 px.");
    expect(screenError({ width: "11.5", height: "" })).toBe("Width must be from 320 to 2560 px.");
    expect(screenError({ width: "1100", height: "x" })).toBe("Height must be from 480 to 2000 px.");
  });

  it("say a list cut off, and a picture at the top", () => {
    const problems = Array.from({ length: 100 }, (_, i) => ({ rule: `r${i}`, impact: "moderate" as const, help: "", elements: 1, selectors: [] }));
    expect(accessibilityLine({ problems, total: 212, by_impact: { serious: 40, moderate: 150, minor: 22 } })).toBe("The first 100 of 212 problems · 40 serious, 150 moderate, 22 minor");
    expect(accessibilityLine({ problems: problems.slice(0, 1), total: 1, by_impact: { moderate: 1 } })).toBe("1 problem · 1 moderate");
    expect(scrolledLine(0)).toBe("");
    expect(scrolledLine(undefined)).toBe("");
  });

  it("show a selector as text, never as markup", async () => {
    const { AccessibilityCard } = await import("./SiteCaptureReport");
    const { render } = await import("@testing-library/react");
    const a = { problems: [{ rule: "x", impact: "serious" as const, help: "<b>bold</b>", elements: 1, selectors: ['<img src=x onerror="alert(1)">'] }], total: 1, by_impact: { serious: 1 } };
    const { container } = render(<AccessibilityCard pictures={[{ size: "phone", y: 0, width: 1, height: 1, page_width: 1, page_height: 1, wider_than_screen: false, image: "", accessibility: a }]} />);
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("b")).toBeNull();
    expect(container).toHaveTextContent('<img src=x onerror="alert(1)">');
  });
});

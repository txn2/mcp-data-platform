import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { screen, fireEvent, within } from "@testing-library/react";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import type { SiteCapture } from "@/api/portal/hooks/sites";
import { SiteDetailPage } from "./SiteDetailPage";
import { captureName, pictureLine } from "./SiteCapture";
import { lookBody, MAX_STEPS, OPENING_LOOK } from "./SiteCaptureLook";
import { serveSites } from "./siteTestServer";

// Capture's options (#3029): dark colors, the picture of one element or an
// area, the picture's format, quality and width, and steps taken on the page
// first. A capture left as the dialog opens sends what it always sent.

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => resetSitesMock());

async function open() {
  const sent = serveSites();
  signIn("admin@example.com", true);
  renderWithQuery(<SiteDetailPage site="marketing" tab="environments" onNavigate={vi.fn()} />);
  fireEvent.click(within(await screen.findByTestId("env-prod")).getByRole("button", { name: "Capture" }));
  const dialog = await screen.findByRole("dialog", { name: "Capture a page of prod" });
  fireEvent.change(within(dialog).getByLabelText("Path"), { target: { value: "/pricing" } });
  return { sent, dialog };
}

const captured = (sent: { path: string; body?: unknown }[]) => sent.find((r) => r.path.endsWith("/capture"))?.body;

// holdCaptures keeps each capture request waiting until the returned
// function is called, so the dialog can be seen while it runs.
function holdCaptures(): () => void {
  const answer = globalThis.fetch as (input: string, init?: RequestInit) => Promise<Response>;
  let open: () => void = () => {};
  const gate = new Promise<void>((resolve) => (open = resolve));
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      if (String(input).endsWith("/capture")) await gate;
      return answer(input, init);
    }),
  );
  return () => open();
}

function addStep(dialog: HTMLElement, action: string, selector: string, text?: string) {
  fireEvent.click(within(dialog).getByRole("button", { name: "Add step" }));
  const n = within(dialog).getAllByTestId(/^capture-step-/).length;
  fireEvent.change(within(dialog).getByLabelText(`Step ${n}`), { target: { value: action } });
  fireEvent.change(within(dialog).getByLabelText(`Step ${n} selector`), { target: { value: selector } });
  if (text !== undefined) fireEvent.change(within(dialog).getByLabelText(`Step ${n} text`), { target: { value: text } });
}

describe("capture options (#3029)", () => {
  it("draws one element in dark colors as a WebP of a set width, and says what the picture is", async () => {
    const { sent, dialog } = await open();
    fireEvent.click(within(dialog).getByRole("button", { name: "Dark" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "One element" }));
    fireEvent.change(within(dialog).getByLabelText("CSS selector"), { target: { value: ".hero" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "WebP" }));
    expect(within(dialog).getByLabelText("Quality")).toHaveValue("80");
    fireEvent.change(within(dialog).getByLabelText("Width of the picture (px)"), { target: { value: "400" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));

    const shot = await within(dialog).findByTestId("captured");
    expect(captured(sent)).toEqual({ path: "/pricing", size: "phone", full_page: false, color_scheme: "dark", clip_selector: ".hero", format: "webp", quality: 80, output_width: 400 });
    expect(within(shot).getByTestId("picture-line")).toHaveTextContent("WebP · 400 × 150 px · 1 KB");
    expect(within(shot).getByRole("link", { name: "Download" })).toHaveAttribute("download", "marketing-prod-pricing-phone.webp");
    expect(within(shot).getByRole("button", { name: "Save to Resources" })).toBeEnabled();
  });

  it("draws an area of the page and shows Quality only for JPEG and WebP", async () => {
    const { sent, dialog } = await open();
    expect(within(dialog).queryByLabelText("Quality")).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: "An area" }));
    for (const [label, value] of [["X", "10"], ["Y", "20"], ["Width", "300"], ["Height", "200"]] as const) {
      fireEvent.change(within(dialog).getByLabelText(label), { target: { value } });
    }
    fireEvent.click(within(dialog).getByRole("button", { name: "JPEG" }));
    fireEvent.change(within(dialog).getByLabelText("Quality"), { target: { value: "60" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));

    await within(dialog).findByTestId("captured");
    expect(captured(sent)).toEqual({ path: "/pricing", size: "phone", full_page: false, clip: { x: 10, y: 20, width: 300, height: 200 }, format: "jpeg", quality: 60 });
  });

  it("takes steps before the picture and says it is running them", async () => {
    const { sent, dialog } = await open();
    const release = holdCaptures();
    addStep(dialog, "click", "#open-menu");
    addStep(dialog, "wait_for", ".menu");
    addStep(dialog, "fill", "input[name=q]", "pricing");
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));

    expect(await within(dialog).findByRole("status")).toHaveTextContent("Running 3 steps on /pricing, then drawing it as you.");
    expect(within(dialog).getByRole("button", { name: "Capturing…" })).toBeDisabled();
    release();
    await within(dialog).findByTestId("captured");
    expect((captured(sent) as { steps: unknown }).steps).toEqual([{ click: "#open-menu" }, { wait_for: ".menu" }, { fill: "input[name=q]", value: "pricing" }]);
  });

  it("names the step whose element never appeared, and draws nothing", async () => {
    const { dialog } = await open();
    addStep(dialog, "click", "#open-menu");
    addStep(dialog, "wait_for", ".never");
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));

    expect(await within(dialog).findByTestId("capture-refused")).toHaveTextContent('step 2 (wait_for ".never") did not appear within 10 seconds');
    expect(within(dialog).queryByTestId("captured")).toBeNull();
  });

  it("names a selector that matches nothing, and draws nothing", async () => {
    const { dialog } = await open();
    fireEvent.click(within(dialog).getByRole("button", { name: "One element" }));
    fireEvent.change(within(dialog).getByLabelText("CSS selector"), { target: { value: ".none" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));

    expect(await within(dialog).findByTestId("capture-refused")).toHaveTextContent('clip_selector ".none" matches no element on the page');
    expect(within(dialog).queryByTestId("captured")).toBeNull();
  });

  it("removes a step and stops adding at ten", async () => {
    const { dialog } = await open();
    for (let i = 0; i < MAX_STEPS; i++) addStep(dialog, "click", `#b${i}`);
    expect(within(dialog).getByRole("button", { name: "Add step" })).toBeDisabled();
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove step 1" }));
    expect(within(dialog).getAllByTestId(/^capture-step-/)).toHaveLength(MAX_STEPS - 1);
    expect(within(dialog).getByLabelText("Step 1 selector")).toHaveValue("#b1");
    expect(within(dialog).getByRole("button", { name: "Add step" })).toBeEnabled();
  });

  it("sends none of the options when they are left as the dialog opens", () => {
    expect(lookBody(OPENING_LOOK)).toEqual({});
    // An element with no selector, an area missing a side and a step with no
    // selector are not sent: the picture is of the page.
    expect(lookBody({ ...OPENING_LOOK, subject: "element", selector: "  " })).toEqual({});
    expect(lookBody({ ...OPENING_LOOK, subject: "area", area: { x: "0", y: "0", width: "10", height: "" } })).toEqual({});
    expect(lookBody({ ...OPENING_LOOK, steps: [{ action: "click", selector: " ", value: "" }] })).toEqual({});
    expect(lookBody({ ...OPENING_LOOK, format: "webp", quality: "" })).toEqual({ format: "webp", quality: 80 });
  });

  it("names and describes a picture by its format", () => {
    const shot = { path: "/", size: "desktop", width: 1280, height: 800, image: "data:image/webp;base64,AAAA" } as SiteCapture;
    expect(captureName("news", "dev", "/", shot)).toBe("news-dev-home-desktop.webp");
    expect(pictureLine(shot, false)).toBe("WebP · 1 KB");
    expect(pictureLine({ ...shot, image: "data:image/png;base64,AAAA" }, true)).toBe("PNG · 1280 × 800 px · 1 KB");
  });
});

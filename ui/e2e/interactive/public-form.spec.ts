import { readFileSync } from "fs";
import path from "path";
import { fileURLToPath } from "url";
import { test, expect, type Page } from "@playwright/test";

// The page a form is filled in on (#3534), run from its own source in
// internal/endpoint/epformpage over answers written here. What the platform
// itself answers is checked by test/acceptance/issue_3534_test.go.
const SOURCE = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../../internal/endpoint/epformpage");
const read = (name: string) => readFileSync(path.join(SOURCE, name), "utf8");

const CHOICES = (n: number) => Array.from({ length: n }, (_, i) => ({ value: `c${i}`, label: `Choice ${i}` }));
const FIELDS = [
  { name: "email", label: "Your email address", type: "email", required: true, max_length: 254 },
  { name: "secret", label: "Account number", type: "text", sensitive: true, max_length: 1000 },
  { name: "n", label: "Packages", type: "number", min: 1, max: 500 },
  { name: "how", label: "Who brought it?", type: "single_choice", required: true, choices: CHOICES(3) },
  { name: "store", label: "Store", type: "single_choice", choices: CHOICES(40) },
  { name: "agree", label: "I agree", type: "checkbox", required: true },
];

interface Answer { status: number; body: object; abort?: boolean }
interface Sent { send: string; person: string | undefined; body: string }
interface Setup { config?: object; spec?: object; answers?: Answer[] }

const OK: Answer = { status: 200, body: { confirmation: "Thank you.", number: "7F3A-21C9" } };

/** Opens a form whose endpoint gives answers one after another, the last again and again. */
async function open(page: Page, { config = {}, spec = {}, answers = [OK] }: Setup = {}) {
  const sent: Sent[] = [];
  const cfg = {
    endpoint: "x", url: "/endpoints/x", bot_check: false, checked_methods: [], viewer_param: "form_viewer", viewer_header: "X-Form-Viewer",
    theme_param: "form_theme", embed_param: "form_embed", height_message: "mcp-form:height", site: "Harbor Data", max_body: 1048576, send_header: "X-Form-Send", ...config,
  };
  const body = read("page.html").replace(/^.*?{{end}}/s, "").replace("{{.Config}}", JSON.stringify(cfg)).replace("{{.Solver}}", "/botcheck/solver.js").replace("{{.Script}}", "/forms/_/form.js");
  await page.route("**/forms/x*", (r) => r.fulfill({ contentType: "text/html", body: `<!doctype html><html lang="en"><title>x</title><style>[hidden]{display:none!important}${read("form.css")}</style><body><main>${body}</main></body></html>` }));
  await page.route("**/forms/_/form.js", (r) => r.fulfill({ contentType: "text/javascript", body: read("fields.js") + read("form.js") }));
  await page.route("**/botcheck/solver.js", (r) => r.fulfill({ contentType: "text/javascript", body: `window.checks=0;window.PlatformBotCheck={header:"X-Bot-Check",answer:()=>Promise.resolve("person-"+(++window.checks))}` }));
  await page.route("**/endpoints/x*", async (r) => {
    const q = r.request();
    if (q.method() === "GET") return r.fulfill({ json: { spec: { title: "Report a delivery", fields: FIELDS, min_fill_seconds: 2, ...spec }, form_token: "tok", token_field: "form_token", honeypot_field: "website" } });
    sent.push({ send: q.headers()["x-form-send"] ?? "", person: q.headers()["x-bot-check"], body: q.postData() ?? "" });
    const a = answers[Math.min(sent.length, answers.length) - 1] ?? OK;
    return a.abort ? r.abort() : r.fulfill({ status: a.status, json: a.body });
  });
  await page.goto("/forms/x?ref=42");
  return sent;
}

async function fill(page: Page) {
  await page.getByLabel("Your email address").fill("Ann <ann@example.com>");
  await page.getByRole("radio", { name: "Choice 1" }).check();
  await page.getByLabel("I agree").check();
}

const submit = (page: Page) => page.getByRole("button", { name: /Submit|Try again/ }).click();

test("a form is filled in, sent and confirmed with its number", async ({ page }) => {
  const sent = await open(page);
  await expect(page).toHaveTitle("Report a delivery - Harbor Data");
  await fill(page);
  await page.getByRole("combobox", { name: "Store" }).fill("choice 12");
  await page.keyboard.press("Enter");
  await page.getByLabel("Packages").fill("1");
  await submit(page);
  const done = page.getByRole("heading", { name: "Your answers were sent" });
  await expect(done).toBeFocused();
  await expect(page.getByText("7F3A-21C9")).toBeVisible();
  await page.getByText("What you sent").click();
  await expect(page.locator("dl")).toContainText("Choice 12");
  await expect(page.locator("dl"), "a sensitive answer is not shown again").not.toContainText("Account number");
  expect(JSON.parse(sent[0]?.body ?? "{}")).toMatchObject({ email: "ann@example.com", how: "c1", store: "c12", n: "1", agree: "true", form_token: "tok", website: "" });
});

test("what is missing is said beside each question and leads there", async ({ page }) => {
  const sent = await open(page);
  await page.getByLabel("Packages").fill("900");
  await submit(page);
  await expect(page.getByText("4 answers need a change")).toBeVisible();
  await expect(page.getByText("Type a number: 1 to 500.")).toBeVisible();
  await expect(page.locator("#f-agree-error")).toHaveText("Tick this box to send the form.");
  await page.getByRole("button", { name: "Packages" }).click();
  await expect(page.getByLabel("Packages")).toBeFocused();
  await page.getByLabel("Packages").fill("12");
  await expect(page.getByText("Type a number: 1 to 500.")).toBeHidden();
  expect(sent).toHaveLength(0);
});

test("answers sent again carry the same name until they arrived", async ({ page }) => {
  const sent = await open(page, { answers: [{ status: 0, body: {}, abort: true }, { status: 409, body: { error: "", reason: "arriving" } }, { status: 500, body: {} }, OK] });
  await fill(page);
  await submit(page);
  await expect(page.getByText("We do not know if your answers arrived.")).toBeVisible();
  await submit(page);
  await expect(page.getByText("This form does not work just now.")).toBeVisible();
  await page.getByLabel("Packages").fill("4");
  await submit(page);
  await expect(page.getByText("7F3A-21C9")).toBeVisible();
  const [broke, arriving, fault, changed] = sent.map((s) => s.send);
  expect(broke).toMatch(/^[0-9a-f]{32}$/);
  // The server tells changed answers from the ones sent before by themselves.
  expect([arriving, fault, changed]).toEqual([broke, broke, broke]);
  await page.getByRole("button", { name: "Send another" }).click();
  await fill(page);
  await submit(page);
  await expect(page.getByText("7F3A-21C9")).toBeVisible();
  expect(sent.at(-1)!.send).toMatch(/^[0-9a-f]{32}$/);
  expect(sent.at(-1)!.send).not.toBe(broke);
});

test("a cleared form is sent under a new name, one that was put back under its own", async ({ page }) => {
  const broken = { status: 0, body: {}, abort: true };
  const sent = await open(page, { answers: [broken, broken, OK] });
  await fill(page);
  await submit(page);
  await expect(page.getByText("We do not know if your answers arrived.")).toBeVisible();
  await page.getByRole("button", { name: "Clear the form" }).click();
  await page.getByRole("button", { name: "Undo" }).click();
  await submit(page);
  await expect(page.getByText("We do not know if your answers arrived.")).toBeVisible();
  // The next person at the same computer gives the same answers.
  await page.getByRole("button", { name: "Clear the form" }).click();
  await fill(page);
  await submit(page);
  await expect(page.getByText("7F3A-21C9")).toBeVisible();
  const [first, putBack, next] = sent.map((s) => s.send);
  expect(putBack).toBe(first);
  expect(next).toMatch(/^[0-9a-f]{32}$/);
  expect(next).not.toBe(first);
});

test("answers that are still being received for longer are not said to be lost", async ({ page }) => {
  // The page asks again by itself every two seconds first, fifteen times.
  await page.addInitScript(() => { const later = window.setTimeout.bind(window); window.setTimeout = ((f: () => void, ms?: number) => later(f, ms === 2000 ? 1 : ms)) as typeof window.setTimeout; });
  const arriving = { status: 409, body: { error: "", reason: "arriving" } };
  const sent = await open(page, { answers: [...Array.from({ length: 16 }, () => arriving), OK] });
  await fill(page);
  await submit(page);
  await expect(page.getByText("Your answers are still being received.")).toBeVisible();
  await expect(page.getByText("This form does not work just now.")).toBeHidden();
  await submit(page);
  await expect(page.getByText("7F3A-21C9")).toBeVisible();
  expect(new Set(sent.map((s) => s.send)).size).toBe(1);
});

test("what was typed is there again after a reload, sensitive answers are not", async ({ page }) => {
  await open(page);
  await fill(page);
  await page.getByLabel("Account number").fill("12-3456");
  await page.reload();
  await expect(page.getByLabel("Your email address")).toHaveValue("ann@example.com");
  await expect(page.getByRole("radio", { name: "Choice 1" })).toBeChecked();
  await expect(page.getByLabel("Account number")).toHaveValue("");
  await expect(page.getByText("Some answers are filled in already. Check them.")).toBeVisible();
  await page.getByRole("button", { name: "Clear the form" }).click();
  await expect(page.getByLabel("Your email address")).toHaveValue("");
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByLabel("Your email address")).toHaveValue("ann@example.com");
});

test("a form that was open too long is loaded again with its answers", async ({ page }) => {
  const sent = await open(page, { answers: [{ status: 400, body: { reason: "too_old" } }, OK] });
  await fill(page);
  await page.getByLabel("Account number").fill("12-3456");
  await submit(page);
  await expect(page.getByText("This form was open for more than a day,")).toBeVisible();
  await expect(page.getByLabel("Account number")).toHaveValue("12-3456");
  await submit(page);
  await expect(page.getByText("7F3A-21C9")).toBeVisible();
  // An earlier try may have arrived: under a new name the same answers would count twice.
  expect(sent[1]!.send).toBe(sent[0]!.send);
});

test("the check for a person is made while the form is filled in, anew for each sending", async ({ page }) => {
  const sent = await open(page, { config: { bot_check: true, checked_methods: ["POST"] }, answers: [{ status: 400, body: { reason: "early", wait_seconds: 40 } }, OK], spec: { min_fill_seconds: 60 } });
  await fill(page);
  await expect(page.getByText("Checked: you are a person")).toBeVisible();
  await submit(page);
  await expect(page.getByText("The form can be sent 1 minute after it was opened. Press Submit again in 40 seconds.")).toBeVisible();
  await submit(page);
  await expect(page.getByText("7F3A-21C9")).toBeVisible();
  expect(sent.map((s) => s.person)).toEqual(["person-1", "person-2"]);
});

test("an answer the form's code refuses is marked, and a text is never read as markup", async ({ page }) => {
  await open(page, { spec: { title: "<img src=x onerror=alert(1)>" }, answers: [{ status: 422, body: { errors: { email: "<b>Taken</b>", other: "Closed today" } } }] });
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("<img src=x onerror=alert(1)>");
  await fill(page);
  await submit(page);
  await expect(page.locator("#f-email-error")).toHaveText("<b>Taken</b>");
  await expect(page.getByText("Closed today")).toBeVisible();
});

test("a form leads on to a web page only", async ({ page }) => {
  await open(page, { answers: [{ status: 200, body: { redirect: "javascript:document.title='ran'" } }] });
  await fill(page);
  await submit(page);
  await expect(page.getByRole("heading", { name: "Your answers were sent" })).toBeVisible();
  await expect(page).not.toHaveTitle("ran");
});

test("a preview says so, shows the error of the code and keeps nothing", async ({ page }) => {
  await open(page, { config: { preview: true, automation: "/portal/automations/s1" }, answers: [{ status: 500, body: { error: "line 14: no store" } }, { status: 200, body: { redirect: "https://example.com/thanks" } }] });
  await expect(page.getByRole("note")).toContainText("Preview. Your code runs, but nothing is saved.");
  await expect(page.getByRole("link", { name: "Back to the automation" })).toHaveAttribute("href", "/portal/automations/s1");
  await fill(page);
  await submit(page);
  await expect(page.getByRole("region", { name: "Error in the code" })).toHaveText("line 14: no store");
  await submit(page);
  await expect(page.getByRole("heading", { name: "Accepted" })).toBeVisible();
  await expect(page.getByText("https://example.com/thanks")).toBeVisible();
  expect(await page.evaluate(() => Object.keys(localStorage))).toEqual([]);
});

test("in place of the form, a person is asked to sign in or told why not", async ({ page }) => {
  await open(page, { config: { sign_in: "/portal/auth/login?return_to=%2Fforms%2Fx", title: "Report a delivery" } });
  await expect(page.getByRole("heading", { name: "Sign in to fill in this form" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Sign in" })).toHaveAttribute("href", "/portal/auth/login?return_to=%2Fforms%2Fx");
  await page.unrouteAll();
  await open(page, { config: { refused: "account", account: "sam@example.com", other_account: "/portal/auth/login?prompt=select_account" } });
  await expect(page.getByText("You are signed in as sam@example.com.")).toBeVisible();
  await expect(page.getByRole("link", { name: "Use another account" })).toBeVisible();
});

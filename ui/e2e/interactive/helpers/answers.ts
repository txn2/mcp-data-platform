import AxeBuilder from "@axe-core/playwright";
import { expect, type Page } from "@playwright/test";

/** What the page holds breaks no rule for people who use a screen reader or a keyboard. */
export async function noViolations(page: Page) {
  const { violations } = await new AxeBuilder({ page }).include("main").analyze();
  expect(violations.map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 160)}`)).toEqual([]);
}

/**
 * Holds every answer to a request whose address has `path` in it, from now on:
 * `release` lets them through, `fail` makes them fail.
 */
export async function holdAnswers(page: Page, path: string) {
  await page.evaluate((part) => {
    const w = window as unknown as { held?: { real: typeof fetch; asked: number; end: (how: "ok" | "failed") => void } };
    const real = w.held?.real ?? window.fetch;
    let end: (how: "ok" | "failed") => void = () => undefined;
    const over = new Promise<"ok" | "failed">((done) => { end = done; });
    const held = { real, asked: 0, end };
    w.held = held;
    window.fetch = async (input, init) => {
      if (!String(input instanceof Request ? input.url : input).includes(part)) return real(input, init);
      held.asked += 1;
      return (await over) === "ok" ? real(input, init) : new Response(JSON.stringify({ detail: "not now" }), { status: 500, headers: { "Content-Type": "application/json" } });
    };
  }, path);
  const end = (how: "ok" | "failed") => page.evaluate((h) => (window as unknown as { held: { end: (how: string) => void } }).held.end(h), how);
  return {
    release: () => end("ok"),
    fail: () => end("failed"),
    asked: () => page.waitForFunction(() => (window as unknown as { held: { asked: number } }).held.asked > 0),
  };
}

/** Changes fields of every answer whose address ends in `path`, from the first request on. Call it before the page is opened. */
export async function changeAnswer(page: Page, path: string, fields: Record<string, unknown>) {
  await page.addInitScript(([end, change]) => {
    const real = window.fetch;
    window.fetch = async (input, init) => {
      const answer = await real(input, init);
      const address = String(input instanceof Request ? input.url : input).split("?")[0]!;
      if (!address.endsWith(end)) return answer;
      return new Response(JSON.stringify({ ...((await answer.json()) as object), ...change }), { status: answer.status, headers: { "Content-Type": "application/json" } });
    };
  }, [path, fields] as const);
}

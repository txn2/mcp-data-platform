import type { FrameLocator, Page } from "@playwright/test";
import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

/**
 * An assistant around one tile (MCP Apps): an empty page with the tile in a
 * frame, and the answers a client gives. The pictures of the docs and the
 * tests of the tiles use the same one.
 */

const APPS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..", "..", "..", "apps");

/** Everything a tile sends, in order. */
export interface Sent {
  id?: number;
  method: string;
  params?: Record<string, unknown>;
}

export interface TileOptions {
  /** The directory under `apps/`. */
  dir: string;
  /** What the server writes into the tile's `app-config`. */
  config?: Record<string, unknown>;
  /** The result of the tool; without one the tile keeps loading. */
  result?: Record<string, unknown>;
  /** The arguments of the call, sent before the result. */
  input?: Record<string, unknown>;
  width: number;
  /** Fields of the client's `hostContext`, over the usual ones. */
  context?: Record<string, unknown>;
  capabilities?: Record<string, unknown>;
  /** Whether the client puts a message into the person's own. */
  takesMessages?: boolean;
  /** What a second call of the tool answers. */
  next?: Record<string, unknown>;
}

/** result is a tool's result as a client passes it on: text, data and `_meta`. */
export function result(data: unknown, tile?: Record<string, unknown>): Record<string, unknown> {
  return {
    content: [{ type: "text", text: JSON.stringify(data) }],
    structuredContent: data,
    ...(tile ? { _meta: { "mcp-data-platform/tile": tile } } : {}),
  };
}

/**
 * The tile as it is served: `internal/platform/mcpapps/resource.go` replaces
 * its `app-config` tag. A replacer function, because `$&` in an operator's
 * brand would be expanded in a string.
 */
export function served(dir: string, config: Record<string, unknown>): string {
  const html = fs.readFileSync(path.join(APPS_DIR, dir, "index.html"), "utf-8");
  const tag = /<script id="app-config"[\s\S]*?<\/script>/;
  if (!tag.test(html)) throw new Error(`apps/${dir} has no app-config tag`);
  return html.replace(tag, () => `<script id="app-config" type="application/json">${JSON.stringify(config)}</script>`);
}

/** openTile shows a tile in a conversation and answers it as a client does. */
export async function openTile(page: Page, options: TileOptions): Promise<FrameLocator> {
  await page.setContent(
    `<!DOCTYPE html><html><body style="margin:0;background:transparent"><iframe id="app" title="The tile" allow="clipboard-write" style="border:0;display:block;width:${options.width}px;height:300px"></iframe></body></html>`,
  );
  // The document is an argument: its own </script> would end a script here.
  await page.evaluate(
    ({ html, o }) => {
      type Message = { id?: number; method?: string; params?: { height?: number; mode?: string } };
      const frame = document.getElementById("app") as HTMLIFrameElement;
      const w = window as never as { sent: Message[]; post: (m: object) => void };
      w.sent = [];
      w.post = (m) => frame.contentWindow?.postMessage({ jsonrpc: "2.0", ...m }, "*");
      const answers: Record<string, (m: Message) => object | null> = {
        "ui/initialize": () => ({
          result: {
            protocolVersion: "2026-01-26",
            hostInfo: { name: "assistant", version: "1.0.0" },
            hostCapabilities: o.capabilities ?? { openLinks: {}, serverTools: {} },
            hostContext: { displayMode: "inline", availableDisplayModes: ["inline", "fullscreen"], ...o.context },
          },
        }),
        "ui/open-link": () => ({ result: {} }),
        "ui/message": () => (o.takesMessages === false ? { error: { code: -32601, message: "not here" } } : { result: {} }),
        "ui/request-display-mode": (m) => ({ result: { mode: m.params?.mode } }),
        "tools/call": () => ({ result: o.next ?? { isError: true, content: [] } }),
      };
      const does: Record<string, (m: Message) => void> = {
        "ui/notifications/initialized": () => {
          if (o.input) w.post({ method: "ui/notifications/tool-input", params: { arguments: o.input } });
          if (o.result) w.post({ method: "ui/notifications/tool-result", params: o.result });
        },
        "ui/notifications/size-changed": (m) => { frame.style.height = `${m.params?.height}px`; },
        "ui/request-display-mode": (m) => { if (m.params?.mode === "fullscreen") frame.style.height = "100vh"; },
      };
      window.addEventListener("message", (e: MessageEvent) => {
        const m = e.data as Message;
        if (e.source !== frame.contentWindow || !m?.method) return;
        w.sent.push(m);
        does[m.method]?.(m);
        const reply = answers[m.method]?.(m);
        if (reply) w.post({ id: m.id, ...reply });
      });
      frame.srcdoc = html;
    },
    { html: served(options.dir, options.config ?? {}), o: { ...options, dir: "" } },
  );
  return page.frameLocator("#app");
}

/** tell sends the tile a message of the client's own. */
export async function tell(page: Page, message: Record<string, unknown>): Promise<void> {
  await page.evaluate((m) => (window as never as { post: (x: object) => void }).post(m), message);
}

/** sent is what the tile has sent under one method. */
export async function sent(page: Page, method: string): Promise<Sent[]> {
  const all = await page.evaluate(() => (window as never as { sent: Sent[] }).sent);
  return all.filter((m) => m.method === method);
}

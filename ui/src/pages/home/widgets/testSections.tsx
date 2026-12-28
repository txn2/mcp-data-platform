import type { HttpHandler } from "msw";

import { handlers } from "@/mocks/handlers";
import { renderAt, serve } from "@/test/serve";
import { type Go, type Settings, type Widget, WIDGETS } from "./contract";

// One widget over the whole mock portal, with its settings as the frame gives
// them: the defaults of widgets.json, and what a test changes.

export const settingsOf = (kind: string, more: Settings = {}): Settings => ({ ...Object.fromEntries(WIDGETS.find((w) => w.kind === kind)!.settings.map((s) => [s.key, s.default])), ...more });

function Shown<T>({ widget, settings, onNavigate }: { widget: Widget<T>; settings: Settings; onNavigate: Go }) {
  const { data, isError } = widget.useRead(settings, true);
  if (isError) return <p>Not loaded</p>;
  if (data === undefined) return <p>Loading</p>;
  if (widget.count(data) === 0) return <p>{typeof widget.none === "string" ? widget.none : widget.none(settings)}</p>;
  return <widget.Show data={data} settings={settings} onNavigate={onNavigate} />;
}

/** Shows it, and returns what it asked the server for. */
export function show<T>(kind: string, widget: Widget<T>, more: Settings = {}, ...first: HttpHandler[]) {
  const sent = serve(...first, ...handlers);
  renderAt("/", ({ onNavigate }) => <Shown widget={widget} settings={settingsOf(kind, more)} onNavigate={onNavigate} />);
  return sent;
}

/** The addresses asked of one list, decoded. */
export const asked = (sent: { path: string }[], list: string) => sent.filter((s) => s.path.includes(list)).map((s) => decodeURIComponent(s.path.split("?")[1] ?? ""));

import type { ReactElement } from "react";
import { fireEvent, screen } from "@testing-library/react";
import type { HttpHandler } from "msw";

import { Toasts } from "@/components/ui/toast";
import { handlers } from "@/mocks/handlers";
import { useAuthStore } from "@/stores/auth";
import { renderAt, serve } from "@/test/serve";

// What the tests of the library's pages share: signing in, opening a page over
// the mock portal, and choosing from a menu.

export const ME = "sarah.chen@example.com";

type At = Parameters<Parameters<typeof renderAt>[1]>[0];

export function signIn(admin: boolean) {
  localStorage.setItem("mock-persona", admin ? "admin" : "analyst");
  const persona = admin ? "admin" : "analyst";
  useAuthStore.setState({ user: { user_id: ME, email: ME, roles: [persona], is_admin: admin, persona } as never });
}

export function openPage(address: string, page: (at: At) => ReactElement, ...first: HttpHandler[]) {
  const sent = serve(...first, ...(handlers as HttpHandler[]));
  renderAt(address, (at) => <>{page(at)}<Toasts /></>);
  return sent;
}

export async function choose(menu: string | RegExp, item: string | RegExp) {
  const [button] = await screen.findAllByRole("button", { name: menu });
  fireEvent.pointerDown(button!, { button: 0, ctrlKey: false });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}

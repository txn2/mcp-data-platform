import { Suspense } from "react";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import type { HttpHandler } from "msw";
import { expect } from "vitest";

import { hushToast } from "@/lib/toast";
import { ME } from "@/mocks/data/siteStore";
import { handlers } from "@/mocks/handlers";
import { resetDomains } from "@/mocks/handlers/site/domains";
import { jobPace } from "@/mocks/handlers/site/jobs";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { AllDomainsPage } from "./allDomains/AllDomainsPage";
import { SiteRoutes } from "./SiteRoutes";

export { act, at, button, menu, pick, press, said, type } from "../applications/testPage";

// The pages of sites as the portal shows them, over the whole mock portal.
// Work is done at the first look, so that no test waits for it.

export function begin(admin = true) {
  signIn(ME, admin);
  localStorage.setItem("mock-persona", admin ? "admin" : "analyst");
  resetDomains();
  jobPace.ms = 1e-6;
}

export function end() {
  cleanup();
  hushToast();
  jobPace.ms = 1_300;
}

/** Opens an address, such as "/sites/marketing/access". The handlers given are asked first. */
export function open(address: string, ...first: HttpHandler[]) {
  const sent = serve(...first, ...handlers);
  renderAt(address, ({ currentPath, onNavigate }) => {
    const route = currentPath.replace(/[?#].*$/, "");
    return <Suspense>{route === "/admin/domains" ? <AllDomainsPage currentPath={currentPath} onNavigate={onNavigate} /> : <SiteRoutes route={route} location={currentPath} onNavigate={onNavigate} />}</Suspense>;
  });
  return sent;
}

/** Requests that send a body and only read. */
const READS = /\/(users\/names|recents)$/;

/** What was changed on the server, in order. */
export const changes = (sent: ReturnType<typeof open>) => sent.filter((s) => s.method !== "GET" && !READS.test(s.path)).map((s) => ({ ...s, path: decodeURIComponent(s.path.replace(/^\/api\/v1\/(portal|admin)/, "")) }));

/** Types into a field of a window that is opening. */
export const fill = async (label: string | RegExp, value: string) => fireEvent.change(await screen.findByLabelText(label), { target: { value } });

/** Waits for a sentence that is made of several elements, on the page or in the window that is open. */
export const reads = (words: string | RegExp) => waitFor(() => expect(screen.queryByRole("dialog") ?? document.body).toHaveTextContent(words));

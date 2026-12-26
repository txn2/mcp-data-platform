import { Suspense } from "react";
import { screen, within } from "@testing-library/react";
import { beforeEach, expect, it } from "vitest";

import { AdminPages } from "@/components/layout/AdminPages";
import { PortalPages } from "@/components/layout/PortalPages";
import type { AttributeKind } from "@/api/portal/hooks/attributes";
import { handlers } from "@/mocks/handlers";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";

// Every kind of thing that holds attributes shows them on its page, at the
// address the portal opens it by, against the whole mock portal (#3157).

beforeEach(() => signIn("sarah.chen@example.com", true));

const show = (address: string) =>
  renderAt(address, ({ currentPath, onNavigate }) => {
    const route = currentPath.split(/[?#]/)[0]!;
    const place = { route, currentPath };
    return <Suspense>{route.startsWith("/admin/") ? <AdminPages {...place} onNavigate={onNavigate} /> : <PortalPages {...place} navigate={onNavigate} goBack={onNavigate} />}</Suspense>;
  });

it.each<[AttributeKind, string, string, string]>([
  ["project", "prj_web", "Client project", "/projects/prj_web/details"],
  ["site", "marketing", "Client deliverable", "/sites/marketing"],
  ["application", "shop", "Client deliverable", "/applications/app-shop/overview"],
  ["automation", "script-001", "Review", "/automations/script-001/overview"],
  ["asset", "ast-001", "Client deliverable", "/assets/ast-001?tab=details"],
  ["collection", "col-001", "Review", "/collections/col-001"],
  ["knowledge_page", "kp-seed-1", "Review", "/knowledge/pages/kp-seed-1"],
  ["webhook_source", "email-events", "Review", "/admin/webhooks/email-events"],
])("%s", async (kind, id, group, address) => {
  const sent = serve(...handlers);
  show(address);
  const card = await screen.findByRole("region", { name: new RegExp(`^${group}`) }, { timeout: 20_000 });
  expect(within(card).getAllByRole("button", { name: `Edit ${group}` })).toHaveLength(1);
  expect(sent.some((r) => r.path === `/api/v1/portal/item-attributes?kind=${kind}&id=${encodeURIComponent(id)}`)).toBe(true);
}, 30_000);

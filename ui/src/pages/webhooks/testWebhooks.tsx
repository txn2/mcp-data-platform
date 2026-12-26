import { cleanup } from "@testing-library/react";
import type { HttpHandler } from "msw";
import { afterEach, beforeEach, vi } from "vitest";

import { hushToast } from "@/lib/toast";
import { resetMockConnections } from "@/mocks/data/connectionStore";
import { resetMockWebhooks } from "@/mocks/data/webhookStore";
import { attributeHandlers } from "@/mocks/handlers/attributes";
import { connectionListHandlers } from "@/mocks/handlers/connectionList";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { webhookEditorHandlers } from "@/mocks/handlers/webhookEditor";
import { webhookHandlers } from "@/mocks/handlers/webhooks";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve, type SentRequest } from "@/test/serve";
import { WebhookRoutes } from "./WebhookRoutes";

// What the tests of the Webhooks pages have in common.

export const ADMIN = "/api/v1/admin";

export function startWithMocks(): void {
  beforeEach(() => {
    signIn("sarah.chen@example.com", true);
    resetMockWebhooks();
    resetMockConnections();
  });
  afterEach(() => {
    cleanup();
    hushToast();
    vi.unstubAllGlobals();
  });
}

/** Opens an address under Webhooks. The handlers given first win. */
export function open(path: string, ...first: HttpHandler[]): SentRequest[] {
  const sent = serve(...first, ...webhookEditorHandlers, ...webhookHandlers, ...connectionListHandlers, ...attributeHandlers, ...sharedHandlers);
  renderAt(`/admin/webhooks${path}`, (at) => <WebhookRoutes route={at.currentPath.split("?")[0]!} {...at} />);
  return sent;
}

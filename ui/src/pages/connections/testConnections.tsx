import { cleanup } from "@testing-library/react";
import type { HttpHandler } from "msw";
import { afterEach, beforeEach, vi } from "vitest";

import { hushToast } from "@/lib/toast";
import { resetMockConnectionHandlers } from "@/mocks/data/connectionHandlerStore";
import { resetMockConnections } from "@/mocks/data/connectionStore";
import { mockResetSecrets } from "@/mocks/data/secrets";
import { apiBrowseHandlers } from "@/mocks/handlers/apis";
import { attributeHandlers } from "@/mocks/handlers/attributes";
import { connectionEditorHandlers } from "@/mocks/handlers/connectionEditor";
import { connectionHandlerHandlers } from "@/mocks/handlers/connectionHandlers";
import { connectionListHandlers } from "@/mocks/handlers/connectionList";
import { connectionPageHandlers, resetMockConnectionPages } from "@/mocks/handlers/connectionPage";
import { connectionRuleHandlers, resetMockRules } from "@/mocks/handlers/connectionRules";
import { connectionSchemaHandlers, resetMockSchemas } from "@/mocks/handlers/connectionSchema";
import { secretHandlers } from "@/mocks/handlers/secrets";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { toolHandlers } from "@/mocks/handlers/tools";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve, type SentRequest } from "@/test/serve";
import { ConnectionRoutes } from "./ConnectionRoutes";

// What the tests of the Connections pages have in common.

export function startWithMocks(): void {
  beforeEach(() => {
    signIn("sarah.chen@example.com", true);
    resetMockConnections();
    resetMockConnectionPages();
    resetMockConnectionHandlers();
    resetMockRules();
    resetMockSchemas();
    mockResetSecrets();
  });
  afterEach(() => {
    cleanup();
    hushToast();
    vi.unstubAllGlobals();
  });
}

/** Opens an address under Connections. The handlers given first win. */
export function open(path: string, ...first: HttpHandler[]): SentRequest[] {
  const sent = serve(
    ...first, ...connectionEditorHandlers, ...connectionHandlerHandlers, ...connectionRuleHandlers, ...connectionSchemaHandlers,
    ...connectionListHandlers, ...connectionPageHandlers, ...attributeHandlers, ...apiBrowseHandlers, ...toolHandlers, ...secretHandlers, ...sharedHandlers,
  );
  renderAt(`/admin/connections${path}`, (at) => <ConnectionRoutes route={at.currentPath.split(/\?|#/)[0]!} {...at} />);
  return sent;
}

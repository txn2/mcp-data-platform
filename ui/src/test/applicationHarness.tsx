import type { HttpHandler } from "msw";
import { appDataHandlers } from "@/mocks/handlers/appData";
import { jobHandlers } from "@/mocks/handlers/appJobs";
import { appMoveHandlers } from "@/mocks/handlers/appMoves";
import { appPartHandlers } from "@/mocks/handlers/appParts";
import { appHandlers } from "@/mocks/handlers/apps";
import { useAuthStore } from "@/stores/auth";
import { serve, type SentRequest } from "./serve";

export { renderWithQuery, type SentRequest } from "./serve";

// The Applications pages' tests answer every request from the same MSW
// handlers the dev mock server and the screenshots use, so a page is tested
// against the routes and shapes the mocks hold to the API's swagger.

/** serveApplications answers from the application handlers, and first from any of refusing, and records each request. */
export const serveApplications = (...refusing: HttpHandler[]): SentRequest[] => serve(...refusing, ...jobHandlers, ...appMoveHandlers, ...appPartHandlers, ...appDataHandlers, ...appHandlers);

/** signIn sets who is reading. */
export function signIn(email: string, isAdmin: boolean) {
  useAuthStore.setState({
    user: { user_id: email, email, roles: [], is_admin: isAdmin },
    authMethod: "cookie",
    apiKey: "",
  });
}

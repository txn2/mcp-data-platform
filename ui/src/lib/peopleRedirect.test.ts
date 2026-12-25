import { expect, it } from "vitest";

import { peopleRedirect } from "./peopleRedirect";
import { redirectFor } from "./portalRoutes";

it.each([
  ["/admin/secrets?value=waiting", "/admin/secrets?f.state=waiting"],
  ["/admin/secrets?project=prj_1&sub=0&q=shop", "/admin/secrets?q=shop&f.project=prj_1"],
  ["/admin/personas?persona=crm%20sync%2F1", "/admin/personas/crm%20sync%2F1"],
  ["/admin/personas?affects=trino_query", "/admin/personas?f.tool=trino_query"],
])("sends %s on", (was, is) => expect(redirectFor(was)).toBe(is));

it.each(["/admin/secrets", "/admin/secrets?f.state=waiting", "/admin/personas/analyst", "/admin/users?q=a"])("leaves %s", (path) => expect(peopleRedirect(path)).toBeNull());

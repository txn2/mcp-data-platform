import { expect, it } from "vitest";

import { isKnownRoute, redirectFor } from "./portalRoutes";

it.each([
  ["/admin/api-catalogs?catalog=shop-3", "/admin/api-catalogs/shop-3"],
  ["/admin/api-catalogs?q=shop", null],
  ["/admin/api-reference/gateway", "/admin/api-reference?q=gateway"],
  ["/admin/api-reference/api-keys", "/admin/api-reference?q=api%20keys"],
  ["/admin/api-reference/gateway/paths/~1gateway~1%7Bconnection%7D~1invoke/post", "/admin/api-reference/post.gateway._connection.invoke"],
  ["/admin/api-reference/getting-started", "/admin/api-reference?start="],
  ["/admin/api-reference/get.portal.me", null],
  ["/prompts?project=p1&q=sales", "/prompts?q=sales&f.project=p1"],
  ["/prompts?q=sales", null],
])("sends %s to %s", (from, to) => expect(redirectFor(from)).toBe(to));

it.each(["/admin/api-catalogs/shop-3", "/admin/api-catalogs/shop-3/descriptions", "/admin/api-catalogs/shop-3/descriptions/core", "/admin/api-catalogs/shop-3/knowledge"])("knows %s", (route) =>
  expect(isKnownRoute(route)).toBe(true),
);

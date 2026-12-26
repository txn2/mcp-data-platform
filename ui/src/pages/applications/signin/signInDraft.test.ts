import { expect, it } from "vitest";

import { checkIssuer, checkPath, draftOf, needsApproval, NEW_SERVICE, sayCheck, serviceOf } from "./signInDraft";

const service = { ...NEW_SERVICE, issuer: "https://login.example.com", client_id: "shop", client_secret: "shop-login", scopes: ["openid", "groups"] };

it("sends back what it was given, whatever people see after they sign out", () => {
  for (const signed_out_redirect of ["", "/", "/goodbye"]) expect(serviceOf(draftOf({ ...service, signed_out_redirect }))).toEqual({ ...service, signed_out_redirect });
});

it("tidies what was typed", () => {
  expect(serviceOf({ ...draftOf(service), issuer: " https://login.example.com/ ", client_id: " shop " })).toMatchObject({ issuer: "https://login.example.com", client_id: "shop" });
});

it("needs a person's approval for what leads people elsewhere, and not for the times", () => {
  expect(needsApproval(undefined, service)).toBe(true);
  expect(needsApproval(service, { ...service, session_seconds: 60 })).toBe(false);
  expect(needsApproval(service, { ...service, client_secret: "other" })).toBe(true);
  expect(needsApproval(service, { ...service, scopes: ["openid"] })).toBe(true);
});

it("takes a safe address, and a path on this site only", () => {
  expect(checkIssuer("https://login.example.com/realm")).toBe("");
  for (const wrong of ["http://login.example.com", "login.example.com", "https://"]) expect(checkIssuer(wrong)).not.toBe("");
  expect(checkPath("/goodbye")).toBe("");
  for (const wrong of ["//elsewhere.example.com", "https://elsewhere.example.com", "goodbye"]) expect(checkPath(wrong)).not.toBe("");
});

it("says what a check came to", () => {
  expect(sayCheck({ outcome: "found", host: "login.example.com" })).toEqual({ ok: true, text: "Found: login.example.com" });
  expect(sayCheck({ outcome: "refused" }).ok).toBe(false);
  expect(sayCheck({ outcome: "unclear", detail: "it answered 500." }).text).toBe("The sign-in service gave no clear answer: it answered 500. Try to sign in after you save.");
});

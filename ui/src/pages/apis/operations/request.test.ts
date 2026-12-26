import { execFileSync } from "node:child_process";
import { describe, expect, it } from "vitest";

import type { OperationDetail } from "@/api/apis/operations";
import { assistantOf, automationOf, curlOf, graphOf, isSecretName, quoted, starlark } from "./request";

const op = (more: Partial<OperationDetail> = {}): OperationDetail => ({
  id: "set_access", spec: "shop", method: "POST", path: "/customers/{id}/access", summary: "Gives a customer a sign-in.", topics: [], reads: false, deprecated: false,
  kind: "rest", description: "", responses: [], shapes: {}, saved: [],
  parameters: [
    { name: "id", in: "path", required: true, schema: { type: "string" } },
    { name: "limit", in: "query", schema: { type: "integer" } },
    { name: "X-Session-Token", in: "header", required: true, schema: { type: "string" } },
  ],
  body: { as: "json", schema: { required: ["mail", "password"], properties: { mail: { type: "string" }, password: { type: "string", default: "from-the-vendor" } } } },
  ...more,
});
const curl = (given?: Parameters<typeof curlOf>[3]) => curlOf("https://portal.example.com", "shop", op(), given);

describe("the request for a terminal", () => {
  it("goes to the portal with the reader's own key, and says what to put in", () => {
    const text = curl();
    expect(text).toContain("'https://portal.example.com/api/v1/gateway/shop/invoke'");
    expect(text).toContain('-H "X-API-Key: $MCP_API_KEY"');
    expect(text).toContain('"path": "/customers/<id>/access"');
    expect(text).toContain('"mail": "<text>"');
    expect(text).not.toContain("limit");
  });

  it("never holds a credential, wherever it stands in the values", () => {
    const secret = "s3cr3t-value";
    const given = { path_params: { id: "C-20" }, headers: { "X-Session-Token": secret }, query_params: { api_key: secret }, body: { mail: "a@example.com", password: secret, more: [{ client_secret: secret }] } };
    for (const text of [curl(given), automationOf("shop", op(), given), graphOf(op({ kind: "graphql", document: "query" }), { variables: { input: { accessToken: secret } } })]) {
      expect(text).not.toContain(secret);
    }
    expect(curl(given)).toContain('"password": "<password>"');
    expect(curl(given)).toContain('"mail": "a@example.com"');
  });

  it("is one argument for the shell, whatever is in the values", () => {
    const nasty = `it's $(echo no) \`id\` "x" \\ é\n;rm`;
    const said = execFileSync("/bin/sh", ["-c", `printf %s ${quoted(nasty)}`], { encoding: "utf8" });
    expect(said).toBe(nasty);
  });

  it("puts a value into the path as one part of it", () => {
    expect(curl({ path_params: { id: "a/../b?c" } })).toContain("/customers/a%2F..%2Fb%3Fc/access");
  });
});

describe("the request for an automation", () => {
  it("writes values as its code does", () => {
    expect(starlark({ on: true, off: false, none: null, list: [], text: 'a "b"' })).toBe('{\n    "on": True,\n    "off": False,\n    "none": None,\n    "list": [],\n    "text": "a \\"b\\""\n}');
  });

  it("names the operation and its part", () => {
    expect(automationOf("shop", op())).toMatch(/^answer = platform\.call\("api_invoke_endpoint", \{\n {4}"connection": "shop",\n {4}"operation_id": "set_access",\n {4}"spec": "shop"/);
  });

  it("keeps a GraphQL query apart from its values", () => {
    const text = automationOf("crm", op({ kind: "graphql", document: "query A { a }", variables: '{"first": 20}' }));
    expect(text).toContain('QUERY = """\nquery A { a }\n"""');
    expect(text).toContain('"query": QUERY,');
    expect(text).toContain('"first": 20');
  });
});

it("asks an assistant in a sentence", () => {
  expect(assistantOf("shop", op())).toBe("Use the operation set_access on the connection shop. It gives a customer a sign-in.");
  expect(assistantOf("shop", op({ summary: "" }))).toBe("Use the operation set_access on the connection shop.");
});

it.each(["password", "apiKey", "X-API-Key", "Authorization", "refresh_token", "client_secret", "Cookie", "auth"])("%s signs something in", (name) => expect(isSecretName(name)).toBe(true));
it.each(["author", "limit", "keyword", "monkey", "order_id"])("%s does not", (name) => expect(isSecretName(name)).toBe(false));

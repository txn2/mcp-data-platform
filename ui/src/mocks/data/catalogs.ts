// The descriptions of the APIs that the made-up company calls, as OpenAPI: the
// pages of APIs and of catalogs show their operations.

/** What a page needs to know of a description. */
interface MockSpec {
  spec_name: string;
  content: string;
  base_path?: string;
}

// Build a compact but valid OpenAPI 3.0 document as a JSON string so the spec
// viewer renders real paths/summaries. The declared operation_count on each
// spec reflects the full upstream spec; the inline content is a representative
// slice (4-8 operations) to keep the fixture readable.
// MockOperation is one operation in a fixture spec. Everything past the summary
// and the id is optional: most fixture operations only need to exist, and the
// few the operation browser is captured on carry the parameters, body and
// responses a real one would (#1478).
interface MockOperation {
  summary: string;
  operationId: string;
  description?: string;
  tags?: string[];
  parameters?: unknown[];
  requestBody?: unknown;
  responses?: Record<string, unknown>;
}

function openapi(doc: {
  title: string;
  version: string;
  description: string;
  serverUrl: string;
  paths: Record<string, Record<string, MockOperation>>;
}): string {
  return JSON.stringify(
    {
      openapi: "3.0.3",
      info: {
        title: doc.title,
        version: doc.version,
        description: doc.description,
      },
      servers: [{ url: doc.serverUrl }],
      paths: Object.fromEntries(
        Object.entries(doc.paths).map(([path, methods]) => [
          path,
          Object.fromEntries(
            Object.entries(methods).map(([method, op]) => [
              method,
              {
                summary: op.summary,
                operationId: op.operationId,
                ...(op.description ? { description: op.description } : {}),
                ...(op.tags ? { tags: op.tags } : {}),
                ...(op.parameters ? { parameters: op.parameters } : {}),
                ...(op.requestBody ? { requestBody: op.requestBody } : {}),
                responses: op.responses ?? { "200": { description: "OK" } },
              },
            ]),
          ),
        ]),
      ),
    },
    null,
    2,
  );
}

/** By catalog and name. */
export const mockCatalogSpecs: Record<string, Record<string, MockSpec>> = {
  "salesforce-rest-2025-01": {
    sobjects: {
      spec_name: "sobjects",
      base_path: "/services/data/v59.0",
      content: openapi({
        title: "Salesforce SObjects",
        version: "v59.0",
        description: "Record-level CRUD across standard and custom SObjects.",
        serverUrl: "https://acme.my.salesforce.com/services/data/v59.0",
        paths: {
          "/sobjects": {
            get: {
              summary: "List available SObjects",
              operationId: "listSObjects",
            },
          },
          "/sobjects/{sobject}/describe": {
            get: {
              summary: "Describe an SObject's fields and metadata",
              operationId: "describeSObject",
            },
          },
          "/sobjects/{sobject}": {
            post: {
              summary: "Create a record",
              operationId: "createRecord",
            },
          },
          "/sobjects/{sobject}/{id}": {
            get: { summary: "Retrieve a record by ID", operationId: "getRecord" },
            patch: {
              summary: "Update a record by ID",
              operationId: "updateRecord",
            },
            delete: {
              summary: "Delete a record by ID",
              operationId: "deleteRecord",
            },
          },
        },
      }),
    },
    query: {
      spec_name: "query",
      base_path: "/services/data/v59.0",
      content: openapi({
        title: "Salesforce Query",
        version: "v59.0",
        description: "SOQL and SOSL query execution.",
        serverUrl: "https://acme.my.salesforce.com/services/data/v59.0",
        paths: {
          "/query": {
            get: { summary: "Execute a SOQL query", operationId: "query" },
          },
          "/queryAll": {
            get: {
              summary: "Execute a SOQL query including deleted records",
              operationId: "queryAll",
            },
          },
          "/query/{queryLocator}": {
            get: {
              summary: "Retrieve the next batch of query results",
              operationId: "queryMore",
            },
          },
          "/search": {
            get: { summary: "Execute a SOSL search", operationId: "search" },
          },
        },
      }),
    },
  },

  "stripe-api-2025-01": {
    core: {
      spec_name: "core",
      base_path: "/v1",
      content: openapi({
        title: "Stripe Core",
        version: "2024-11-20",
        description: "Core payments primitives.",
        serverUrl: "https://api.stripe.com/v1",
        paths: {
          "/customers": {
            get: {
              summary: "List customers",
              operationId: "listCustomers",
              description:
                "Returns a list of customers, most recently created first. Paginated with the cursor parameters common to every list endpoint.",
              tags: ["Customers"],
              parameters: [
                {
                  name: "limit",
                  in: "query",
                  description: "How many objects to return, between 1 and 100.",
                  schema: { type: "integer", default: 10 },
                },
                {
                  name: "email",
                  in: "query",
                  description: "Return only customers with this exact email address.",
                  schema: { type: "string", format: "email" },
                },
                {
                  name: "starting_after",
                  in: "query",
                  description: "A cursor: the id of the object the page starts after.",
                  schema: { type: "string" },
                },
              ],
              responses: {
                "200": {
                  description: "A paginated list of customers.",
                  content: {
                    "application/json": {
                      schema: {
                        type: "object",
                        required: ["object", "data", "has_more"],
                        properties: {
                          object: { type: "string", enum: ["list"] },
                          has_more: {
                            type: "boolean",
                            description: "Whether another page follows this one.",
                          },
                          data: {
                            type: "array",
                            items: {
                              type: "object",
                              required: ["id", "email"],
                              properties: {
                                id: { type: "string" },
                                email: { type: "string", format: "email" },
                                name: { type: "string" },
                                created: {
                                  type: "integer",
                                  description: "Creation time, as a Unix timestamp.",
                                },
                              },
                            },
                          },
                        },
                      },
                    },
                  },
                },
                "401": { description: "The credential was rejected." },
              },
            },
            post: {
              summary: "Create a customer",
              operationId: "createCustomer",
              description: "Creates a new customer object.",
              tags: ["Customers"],
              requestBody: {
                required: true,
                description: "The customer to create.",
                content: {
                  "application/json": {
                    schema: {
                      type: "object",
                      required: ["email"],
                      properties: {
                        email: {
                          type: "string",
                          format: "email",
                          description: "The customer's email address.",
                        },
                        name: { type: "string", description: "The customer's full name." },
                        description: { type: "string" },
                        metadata: {
                          type: "object",
                          description: "Up to 50 keys of your own.",
                        },
                      },
                    },
                  },
                },
              },
              responses: {
                "200": { description: "The created customer." },
                "400": { description: "The request was malformed." },
              },
            },
          },
          "/customers/{customer}": {
            get: {
              summary: "Retrieve a customer",
              operationId: "getCustomer",
              tags: ["Customers"],
              parameters: [
                {
                  name: "customer",
                  in: "path",
                  required: true,
                  description: "The identifier of the customer to retrieve.",
                  schema: { type: "string" },
                },
              ],
              responses: {
                "200": { description: "The customer." },
                "404": { description: "No customer with that identifier." },
              },
            },
          },
          "/charges": {
            get: { summary: "List charges", operationId: "listCharges", tags: ["Charges"] },
            post: {
              summary: "Create a charge",
              operationId: "createCharge",
              tags: ["Charges"],
              requestBody: {
                required: true,
                content: {
                  "application/json": {
                    schema: {
                      type: "object",
                      required: ["amount", "currency"],
                      properties: {
                        amount: {
                          type: "integer",
                          description: "Amount in the smallest currency unit.",
                        },
                        currency: { type: "string", enum: ["usd", "eur", "gbp"] },
                        customer: { type: "string" },
                        description: { type: "string" },
                      },
                    },
                  },
                },
              },
              responses: { "200": { description: "The created charge." } },
            },
          },
          "/payment_intents": {
            post: {
              summary: "Create a payment intent",
              operationId: "createPaymentIntent",
              tags: ["Payment Intents"],
            },
          },
        },
      }),
    },
    billing: {
      spec_name: "billing",
      base_path: "/v1",
      content: openapi({
        title: "Stripe Billing",
        version: "2024-11-20",
        description: "Subscription billing endpoints.",
        serverUrl: "https://api.stripe.com/v1",
        paths: {
          "/invoices": {
            get: { summary: "List invoices", operationId: "listInvoices" },
            post: { summary: "Create an invoice", operationId: "createInvoice" },
          },
          "/subscriptions": {
            get: {
              summary: "List subscriptions",
              operationId: "listSubscriptions",
            },
            post: {
              summary: "Create a subscription",
              operationId: "createSubscription",
            },
          },
          "/prices": {
            get: { summary: "List prices", operationId: "listPrices" },
          },
          "/billing/meter_events": {
            post: {
              summary: "Record a metered usage event",
              operationId: "createMeterEvent",
            },
          },
        },
      }),
    },
  },

  "github-rest-2025-01": {
    repos: {
      spec_name: "repos",
      base_path: "",
      content: openapi({
        title: "GitHub Repositories",
        version: "2022-11-28",
        description: "Repository, commit, pull-request, and issue endpoints.",
        serverUrl: "https://api.github.com",
        paths: {
          "/repos/{owner}/{repo}": {
            get: { summary: "Get a repository", operationId: "getRepo" },
          },
          "/repos/{owner}/{repo}/commits": {
            get: { summary: "List commits", operationId: "listCommits" },
          },
          "/repos/{owner}/{repo}/pulls": {
            get: {
              summary: "List pull requests",
              operationId: "listPullRequests",
            },
            post: {
              summary: "Create a pull request",
              operationId: "createPullRequest",
            },
          },
          "/repos/{owner}/{repo}/issues": {
            get: { summary: "List issues", operationId: "listIssues" },
            post: { summary: "Create an issue", operationId: "createIssue" },
          },
        },
      }),
    },
  },
};

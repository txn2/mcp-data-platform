// What the kinds of recorded event are called.

/** The kinds of recorded event that are not calls of a tool, too. */
export const EVENT_KINDS: Record<string, string> = {
  mcp_tool_call: "Tool calls",
  apigateway_invoke: "Requests to connected APIs",
  admin: "Changes by administrators",
  prompt_serve: "Prompts used",
  resource_read: "Resources read",
  resource_move: "Resources moved",
  resource_delete: "Resources deleted",
  script_run: "Automation runs",
  endpoint_request: "Requests to endpoints",
  form_decrypt: "Protected form answers viewed",
};

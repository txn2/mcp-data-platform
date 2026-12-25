import * as React from "react";

import { callThrough, type OperationDetail } from "@/api/apis/operations";
import { assistantOf, automationOf, curlOf, graphOf } from "./operations/request";
import type { Given, OperationUse, RequestForm } from "./operations/use";

const code = (text: string) => <code className="font-mono text-code wrap-anywhere">{text}</code>;

function formsOf(connection: string, op: OperationDetail, given?: Given): RequestForm[] {
  const first: RequestForm = op.kind === "graphql"
    ? { id: "graphql", label: "GraphQL", text: graphOf(op, given), note: "The query, and the values for it. “Automation” shows how to send both." }
    : { id: "curl", label: "curl", text: curlOf(window.location.origin, connection, op, given), note: <>It needs an API key of this portal in MCP_API_KEY. The portal signs in to {code(connection)}, so you need no password for it.</> };
  return [
    first,
    { id: "automation", label: "Automation", text: automationOf(connection, op, given), note: <>Put this into the code of an automation. The automation needs access to {code(connection)}.</> },
    { id: "assistant", label: "For an assistant", text: assistantOf(connection, op), note: "Paste this into your AI assistant and add what you want to know." },
  ];
}

/** What a person can do with the operations of a connection: copy a request, or send one from here. */
export const useConnectionUse = (connection: string): OperationUse =>
  React.useMemo(() => ({
    remembers: "apis:request",
    forms: (op, given) => formsOf(connection, op, given),
    tryIt: (op) => ({
      target: code(connection),
      rules: "The portal signs in, and your own access rules apply.",
      send: ({ files: _files, ...values }) => callThrough(connection, op, values),
    }),
  }), [connection]);

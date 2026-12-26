import type { ReactNode } from "react";

import { SectionCard } from "@/components/patterns/SectionCard";
import { CodeBlock, CopyLine } from "@/components/ui/code";
import { InnerLink } from "@/pages/connections/InnerLink";
import { operationPath } from "./address";
import { apiAddress } from "./portalUse";

const code = (text: string) => <code className="font-mono text-code wrap-anywhere">{text}</code>;
const KEY = `-H "X-API-Key: $MCP_API_KEY"`;

const ERROR = `{
  "type": "about:blank",
  "title": "Not Found",
  "status": 404,
  "detail": "resource not found"
}`;

function Card({ title, children }: { title: string; children: ReactNode }) {
  return <SectionCard title={title}><div className="grid gap-2.5">{children}</div></SectionCard>;
}

/** What a developer needs before the first operation: the address, signing in, and requests to copy. */
export function HowToStart({ go }: { go: (path: string) => void }) {
  const base = apiAddress();
  const to = (name: string, text: string, inText?: boolean) => <InnerLink inText={inText} to={operationPath(name)} go={go}>{text}</InnerLink>;
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3.5">
      <div>
        <h2 id="start" tabIndex={-1} className="text-base font-semibold outline-none">Get started</h2>
      </div>
      <CopyLine title="Base URL" text={base} />
      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] items-start gap-3.5 2xl:grid-cols-2">
        <Card title="First request">
          <p>Returns your ID, email address, roles, persona and tools. The persona decides which operations a key or token can use. Check this first if you receive status 403.</p>
          <CodeBlock title="Request" text={`curl -sS '${base}/portal/me' \\\n  ${KEY}`} />
          <div>{to("get.portal.me", "View operation")}</div>
        </Card>
        <Card title="Authentication">
          <p><b>API key:</b> for programs that run without a user. Send it in the header {code("X-API-Key")}. The roles of the key decide its permissions. The key is shown only once, when it is created.</p>
          <div><InnerLink to="/admin/keys" go={go}>API keys</InnerLink></div>
          <p><b>Sign-in token:</b> for calls on behalf of a person. Send it as {code("Authorization: Bearer")} followed by the token. The token is issued by the sign-in service of your organization or by the portal.</p>
        </Card>
        <Card title="Call a connected service">
          <p>The portal forwards the request and signs in to the service for you.</p>
          <CodeBlock title="Request" text={`curl -sS -X POST '${base}/gateway/shop/invoke' \\\n  -H 'Content-Type: application/json' \\\n  ${KEY} \\\n  -d '{"method": "GET", "path": "/orders", "query_params": {"limit": 50}}'`} />
          <p>The response of the service is in the body, with its status in {code("status")}. If the service returns 404, the portal still returns 200. The portal returns 502 or 504 if the service cannot be reached.</p>
          <ul className="grid list-disc gap-1.5 pl-5">
            <li>{to("get.apis", "List the connections that you can use", true)}, including the name to use in the URL.</li>
            <li>{to("post.gateway._connection.invoke-raw", "For large files and binary responses", true)}: the response and status of the service are returned directly.</li>
            <li>To load all pages of a list with one call, add {code("paginate")} to the body.</li>
          </ul>
          <div>{to("post.gateway._connection.invoke", "View operation")}</div>
          <div><InnerLink to="/apis" go={go}>View the operations of each service in APIs</InnerLink></div>
        </Card>
        <Card title="Pagination">
          <p>Lists support {code("limit")} and {code("offset")}, or {code("per_page")} and {code("page")} (the first page is 1). See the description of each operation.</p>
          <p>Time format: {code("2026-12-22T16:10:00Z")}. Many lists ignore time filters that are not valid.</p>
        </Card>
        <Card title="Errors">
          <p>Most operations return this format. {code("detail")} describes the error. {code("type")} can contain an error code for your program.</p>
          <CodeBlock title="Error" text={ERROR} />
          <p>Resources and calls to connected services return a single text instead:</p>
          <CodeBlock title="Error with a single text" text={`{"error": "connection \\"shop\\" is not registered"}`} />
          <p>Each response contains the name of the server in the header {code("X-Platform-Instance")}. Use it for support requests if several servers are running.</p>
        </Card>
        <Card title="AI assistants">
          <p>AI assistants connect to {code(window.location.origin)} with MCP. They receive the list of available tools there.</p>
        </Card>
      </div>
    </div>
  );
}

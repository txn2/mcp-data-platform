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
        <h2 id="start" tabIndex={-1} className="text-base font-semibold outline-none">How to start</h2>
      </div>
      <CopyLine title="Every address starts with" text={base} />
      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] items-start gap-3.5 2xl:grid-cols-2">
        <Card title="First request">
          <p>It answers who you are: your ID, email address, roles, persona and tools. The persona decides what a key or a token can reach. If the portal answers 403, look here first.</p>
          <CodeBlock title="Request" text={`curl -sS '${base}/portal/me' \\\n  ${KEY}`} />
          <div>{to("get.portal.me", "See this operation")}</div>
        </Card>
        <Card title="Sign in">
          <p><b>With an API key,</b> for a program that no person sits at. Send it in the header {code("X-API-Key")}. The key carries roles. Its value is shown once, when it is created.</p>
          <div><InnerLink to="/admin/keys" go={go}>API keys</InnerLink></div>
          <p><b>With a sign-in token,</b> when the call is made for a person. Send it as {code("Authorization: Bearer")} and the token. It comes from the sign-in service of your organization, or from the portal itself.</p>
        </Card>
        <Card title="Call a connected service">
          <p>The portal passes the request on and signs in to the service for you.</p>
          <CodeBlock title="Request" text={`curl -sS -X POST '${base}/gateway/shop/invoke' \\\n  -H 'Content-Type: application/json' \\\n  ${KEY} \\\n  -d '{"method": "GET", "path": "/orders", "query_params": {"limit": 50}}'`} />
          <p>The answer of the service is in the body, with its status in {code("status")}. If the service says 404, the portal still answers 200. The portal answers 502 or 504 when it could not reach the service.</p>
          <ul className="grid list-disc gap-1.5 pl-5">
            <li>{to("get.apis", "List the connections that you can use", true)}, with the name for the address.</li>
            <li>{to("post.gateway._connection.invoke-raw", "For large files and binary answers", true)}: the answer and its status come straight from the service.</li>
            <li>To read all pages of a list with one call, add {code("paginate")} to the body.</li>
          </ul>
          <div>{to("post.gateway._connection.invoke", "See this operation")}</div>
          <div><InnerLink to="/apis" go={go}>See what each service can do, in APIs</InnerLink></div>
        </Card>
        <Card title="Long lists">
          <p>Lists take {code("limit")} and {code("offset")}, or {code("per_page")} and {code("page")}, where the first page is 1. Each operation says which.</p>
          <p>A time looks like {code("2026-12-22T16:10:00Z")}. Many lists ignore a time that they cannot read, and get longer.</p>
        </Card>
        <Card title="When it fails">
          <p>Most operations answer like this. {code("detail")} says what went wrong. {code("type")} can hold a name that your program can compare.</p>
          <CodeBlock title="An error" text={ERROR} />
          <p>Resources and calls to connected services answer with one text instead:</p>
          <CodeBlock title="An error with one text" text={`{"error": "connection \\"shop\\" is not registered"}`} />
          <p>Each answer names the server that gave it, in the header {code("X-Platform-Instance")}. That helps when several run.</p>
        </Card>
        <Card title="AI assistants">
          <p>AI assistants connect in another way: to {code(window.location.origin)}, with MCP. They ask there for the tools they can use.</p>
        </Card>
      </div>
    </div>
  );
}

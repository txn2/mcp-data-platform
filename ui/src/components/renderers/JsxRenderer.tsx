import { useEffect, useMemo, useRef } from "react";
import { transform } from "sucrase";
import { useFrameOpener, withAssetLinks } from "@/lib/assetLinks";
import { ASSET_FRAME_SANDBOX } from "./assetFrame";
import { withFormQuery } from "./formFrames";

// The one platform path an artifact may reach: the route a declared reference
// is rewritten to (assetrefs.PathPrefix on the Go side). An asset that names a
// managed resource or another asset has that URI rewritten into an absolute
// URL under this prefix by every viewing surface, so a frame that cannot load
// the prefix renders a declared logo as a broken image and a declared data
// file not at all.
export const REF_PATH_PREFIX = "/portal/refs/";

/**
 * The reference route as a CSP source expression, or "" where there is no
 * origin to build one from.
 *
 * It is the viewer's OWN origin plus the path, never a bare origin and never an
 * origin read out of the content. A trailing "/" makes it a path-prefix source,
 * so the frame reaches the reference route and no other path on the platform:
 * not the portal API, not the admin API. Reading the origin from the content
 * would let an artifact name any host it liked and be granted it.
 */
export function refSource(origin: string): string {
  if (!origin || origin === "null") return "";
  return origin.replace(/\/+$/, "") + REF_PATH_PREFIX;
}

// The path a form an asset embeds is framed from (#2177, #2331): the page an
// mcp:form:<endpoint> reference is rewritten to (epform.PagePrefix).
export const FORM_PATH_PREFIX = "/forms/";

/**
 * The form pages as a CSP source expression: the viewer's own origin and the
 * form path, so the frame may frame a form and nothing else on the platform.
 */
export function formSource(origin: string): string {
  if (!origin || origin === "null") return "";
  return origin.replace(/\/+$/, "") + FORM_PATH_PREFIX;
}

// The path an endpoint an asset calls answers at (#2457): where an
// mcp:endpoint:<name> reference is rewritten to (epbinding.PathPrefix).
export const ENDPOINT_PATH_PREFIX = "/endpoints/";

/**
 * The endpoints as a CSP source expression: the viewer's own origin and the
 * endpoint path, so the frame's script may call an endpoint and nothing else
 * on the platform. An endpoint answers the frame's opaque origin only with the
 * embed marker the reference is served with.
 */
export function endpointSource(origin: string): string {
  if (!origin || origin === "null") return "";
  return origin.replace(/\/+$/, "") + ENDPOINT_PATH_PREFIX;
}

/**
 * The artifact frame's own policy, for the live frame and for the off-screen
 * frame a thumbnail is captured from alike. There is one builder because a
 * capture run under a different policy is a picture of a different page: the
 * reference route was missing from the capture's hand-written copy, so every
 * referencing artifact was rasterized showing its own failure branch (#1497).
 *
 * It carries no 'unsafe-eval': Sucrase
 * transforms the JSX here in the parent and the frame runs the result as a
 * module, so nothing in this pipeline evaluates source at runtime. The public
 * viewer's page policy denies eval too, which is what keeps a shared artifact
 * rendering the same way it renders in this preview.
 *
 * `img-src`, `font-src` and `connect-src` carry the reference route because
 * that is how a JSX dashboard shows a referenced logo, declares a referenced
 * font in an `@font-face` rule (#2062), and loads a referenced CSV or JSON at
 * render time. A deployment whose portal.public_base_url names a DIFFERENT
 * host than the one the viewer is browsing is the one shape this does not
 * cover: the rewritten URL is then cross-origin to the page and outside this
 * source. That configuration already splits a share page from its own links,
 * so the reference route follows the page rather than guessing a second host.
 */
export function buildCSP(origin: string): string {
  const ref = refSource(origin);
  const img = ["data:", "blob:", ref].filter(Boolean).join(" ");
  const font = ["data:", "https://fonts.gstatic.com", ref].filter(Boolean).join(" ");
  const connect = [
    "https://esm.sh",
    "https://fonts.googleapis.com",
    "https://fonts.gstatic.com",
    ref,
    endpointSource(origin),
  ]
    .filter(Boolean)
    .join(" ");
  return [
    "default-src 'none'",
    "script-src 'unsafe-inline' https://esm.sh https://fonts.googleapis.com https://fonts.gstatic.com",
    "style-src 'unsafe-inline' https://fonts.googleapis.com",
    `img-src ${img}`,
    `font-src ${font}`,
    `connect-src ${connect}`,
    ...(formSource(origin) ? [`frame-src ${formSource(origin)}`] : []),
  ].join("; ");
}

/** The origin the viewer itself was served from, "" outside a browser. */
export function viewerOrigin(): string {
  return typeof window === "undefined" ? "" : window.location.origin;
}

/**
 * Bare-specifier → absolute URL map. Used in the import map inside the
 * sandboxed iframe so that `import { useState } from "react"` etc. resolve.
 */
const BARE_IMPORT_MAP: Record<string, string> = {
  // React core: unbundled so all imports share one instance.
  // Using ?bundle here causes dual-instance bugs (useState → null).
  react: "https://esm.sh/react@19",
  "react/": "https://esm.sh/react@19/",
  "react-dom": "https://esm.sh/react-dom@19",
  "react-dom/": "https://esm.sh/react-dom@19/",
  "react-dom/client": "https://esm.sh/react-dom@19/client",
  // Leaf packages: bundle own deps but externalize react/react-dom.
  recharts: "https://esm.sh/recharts@2?bundle&external=react,react-dom",
  "lucide-react":
    "https://esm.sh/lucide-react@0.469?bundle&external=react",
};

const IMPORT_MAP = JSON.stringify({ imports: BARE_IMPORT_MAP });

/**
 * Escape closing script tags so injected code cannot break out of a
 * `<script>` block in the generated HTML.
 */
export function escapeScriptClose(code: string): string {
  return code.replace(/<\/script/gi, "<\\/script");
}

/**
 * Transform JSX to valid JavaScript using Sucrase.
 * Uses automatic JSX runtime so `<div>` becomes `_jsx("div", ...)` with an
 * auto-inserted `import { jsx as _jsx } from "react/jsx-runtime"`.
 */
export function transformJsx(code: string): string {
  const result = transform(code, {
    transforms: ["jsx"],
    jsxRuntime: "automatic",
    production: true,
  });
  return result.code;
}

/**
 * Detect the default-exported component name from JSX source.
 * Checks common patterns in order of specificity.
 */
export function findComponentName(code: string): string | null {
  // export default function Name / export default class Name
  const namedDefault = code.match(
    /export\s+default\s+(?:function|class)\s+([A-Z][A-Za-z0-9]*)/,
  );
  if (namedDefault?.[1]) return namedDefault[1];

  // export default Name;  (where Name is PascalCase)
  const reExport = code.match(/export\s+default\s+([A-Z][A-Za-z0-9]*)\s*;/);
  if (reExport?.[1]) return reExport[1];

  // Fallback: last PascalCase declaration (function/const/let/class)
  const matches = [
    ...code.matchAll(/(?:function|const|let|class)\s+([A-Z][A-Za-z0-9]*)/g),
  ];
  const last = matches[matches.length - 1];
  if (last?.[1]) return last[1];

  return null;
}

/**
 * Check if content already includes its own mount call.
 * Uses regex to match actual function calls rather than plain string includes,
 * reducing false positives from comments or string literals.
 */
function hasMountCode(content: string): boolean {
  return (
    /\bcreateRoot\s*\(/.test(content) ||
    /\bReactDOM\s*\.\s*render\s*\(/.test(content)
  );
}

const ERROR_STYLE =
  "color:#ef4444;background:#1e1e1e;padding:16px;font-size:13px;white-space:pre-wrap;overflow:auto;height:100%;font-family:monospace";

/**
 * Inline helper injected into the iframe to safely display error messages
 * using textContent (prevents innerHTML injection).
 */
const SHOW_ERROR_FN = `
function showError(text, tag, style) {
  var el = document.createElement(tag || 'pre');
  el.setAttribute('style', style || '${ERROR_STYLE}');
  el.textContent = text;
  var root = document.getElementById('root');
  root.textContent = '';
  root.appendChild(el);
}`;

/**
 * Build the full iframe HTML document for a JSX artifact.
 *
 * The document carries the viewport declaration, which the artifact itself
 * cannot add: a JSX asset is a component, and this is the only document written
 * around it. Without it a phone browser lays the frame out at a notional
 * desktop width and scales the result down, so a component that reflows
 * correctly is still read at a fraction of its type size (#1701). It is the
 * same declaration ui/index.html and both public-viewer templates carry.
 *
 * Mount helpers are imported under collision-proof namespaced aliases
 * (`__artifactReact`, `__artifactCreateRoot`) rather than the bare `React` /
 * `createRoot` identifiers. Sucrase's automatic JSX runtime preserves the
 * artifact's own imports, so injecting a bare `import React from 'react'`
 * would clash with an artifact that already imports React and produce
 * `SyntaxError: Identifier 'React' has already been declared`.
 */
export function buildJsxIframeHtml(content: string): string {
  let transformed: string;
  try {
    transformed = escapeScriptClose(transformJsx(content));
  } catch (e) {
    // If Sucrase fails, show the error in the iframe via textContent (safe).
    const errMsg = e instanceof Error ? e.message : "JSX transform failed";
    return `<!DOCTYPE html><html><head><meta charset="UTF-8"></head><body><pre id="e" style="${ERROR_STYLE}"></pre>
<script>document.getElementById('e').textContent=${JSON.stringify(errMsg)};</script></body></html>`;
  }

  if (hasMountCode(content)) {
    // Self-mounting path: content has its own createRoot/render call.
    // Inject transformed code with import map so bare specifiers resolve.
    return `<!DOCTYPE html>
<html>
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta http-equiv="Content-Security-Policy" content="${buildCSP(viewerOrigin())}">
  <script type="importmap">${IMPORT_MAP}</script>
  <style>
    * { margin: 0; padding: 0; box-sizing: border-box; }
    body { font-family: system-ui, sans-serif; padding: 16px; }
  </style>
</head>
<body>
  <div id="root"></div>
  <script type="module">
${SHOW_ERROR_FN}
window.onerror = function(msg, src, line, col, err) {
  showError(err && err.stack ? err.stack : msg);
};
window.addEventListener('unhandledrejection', function(e) {
  showError('Module load error: ' + (e.reason && e.reason.stack ? e.reason.stack : e.reason));
});
${transformed}
  </script>
</body>
</html>`;
  }

  // Auto-mount path: detect component name and render it.
  const componentName = findComponentName(content);
  const mountCall = componentName
    ? `__artifactCreateRoot(document.getElementById('root')).render(__artifactReact.createElement(${componentName}));`
    : `showError('There is no page in this file. It has code in it, but no component to show. Add export default function MyComponent() {...}', 'p', 'color:#f59e0b;padding:16px;font-family:system-ui');`;

  return `<!DOCTYPE html>
<html>
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta http-equiv="Content-Security-Policy" content="${buildCSP(viewerOrigin())}">
  <script type="importmap">${IMPORT_MAP}</script>
  <style>
    * { margin: 0; padding: 0; box-sizing: border-box; }
    body { font-family: system-ui, sans-serif; padding: 16px; }
  </style>
</head>
<body>
  <div id="root"></div>
  <script type="module">
import * as __artifactReact from 'react';
import { createRoot as __artifactCreateRoot } from 'react-dom/client';

${SHOW_ERROR_FN}
window.onerror = function(msg, src, line, col, err) {
  showError(err && err.stack ? err.stack : msg);
};
window.addEventListener('unhandledrejection', function(e) {
  showError('Module load error: ' + (e.reason && e.reason.stack ? e.reason.stack : e.reason));
});

${transformed}

try {
  ${mountCall}
} catch(e) {
  showError(e.stack || e.message);
}
  </script>
</body>
</html>`;
}

/**
 * A JSX asset, framed. A link the reader clicks to an http:, https: or mailto:
 * address is opened by this page in a new tab, as for an HTML asset (#2501,
 * lib/assetLinks.ts).
 */
export function JsxRenderer({ content }: { content: string }) {
  const iframeRef = useRef<HTMLIFrameElement>(null);
  useFrameOpener(iframeRef);
  const blobUrl = useMemo(() => {
    const html = withAssetLinks(buildJsxIframeHtml(withFormQuery(content, false)));
    return URL.createObjectURL(
      new Blob([html], { type: "text/html;charset=utf-8" }),
    );
  }, [content]);

  useEffect(() => {
    return () => {
      URL.revokeObjectURL(blobUrl);
    };
  }, [blobUrl]);

  return (
    <iframe
      ref={iframeRef}
      sandbox={ASSET_FRAME_SANDBOX}
      src={blobUrl}
      className="w-full border border-border rounded-lg"
      style={{ height: "80vh" }}
      title="JSX Preview"
    />
  );
}

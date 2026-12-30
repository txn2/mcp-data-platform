import { useState } from "react";
import { ImageDown } from "lucide-react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import type { Components } from "react-markdown";
import { useDirectoryNames } from "@/api/portal/hooks";
import { Button } from "@/components/ui/button";
import { inBase } from "@/lib/inApp";
import { scanMentions, splitBody } from "@/lib/mentions";
import { sayAddress, sayPerson } from "@/lib/person";
import { cn } from "@/lib/utils";

// MdNode is the part of an mdast node the two plugins below read and write.
type MdNode = {
  type?: string;
  value?: string;
  url?: string;
  children?: MdNode[];
  data?: { hName?: string; hProperties?: Record<string, string> };
};

/**
 * remarkMentions turns each @local(domain) token in prose into a node that
 * renders as a mention: a span carrying the address, which the span override
 * shows as a chip when the server recorded the mention as delivered and as the
 * token written otherwise. Code and links are left as written.
 */
function remarkMentions() {
  return (tree: MdNode) => walk(tree, (value) => {
    const out: MdNode[] = [];
    for (const s of splitBody(value)) {
      out.push(
        s.kind === "mention"
          ? { type: "mention", data: { hName: "span", hProperties: { "data-mention": s.email, "data-raw": s.text } } }
          : { type: "text", value: s.text },
      );
    }
    return out;
  }, (value) => scanMentions(value).length > 0);
}

/**
 * remarkSoftBreaks keeps the author's line breaks: a single newline inside a
 * paragraph is a break, as a plain-text comment always showed it (#2214).
 */
function remarkSoftBreaks() {
  return (tree: MdNode) => walk(tree, (value) => {
    const out: MdNode[] = [];
    value.split("\n").forEach((line, i) => {
      if (i > 0) out.push({ type: "break" });
      if (line) out.push({ type: "text", value: line });
    });
    return out;
  }, (value) => value.includes("\n"));
}

/** The project whose work items a text can name, and what their numbers start with. */
export interface WorkRefs {
  key: string;
  project: string;
}

/** remarkWork makes OPS-27 in prose a link to that work item of the project. */
function remarkWork(refs?: WorkRefs) {
  // A key is made of letters and digits only, so it is no pattern of its own.
  const number = refs && /^[A-Za-z0-9]+$/.test(refs.key) ? new RegExp(`(?<![\\w-])${refs.key}-\\d{1,7}(?![\\w-])`, "g") : undefined;
  return (tree: MdNode) => {
    if (!refs || !number) return;
    walk(tree, (value) => {
      const out: MdNode[] = [];
      let from = 0;
      for (const m of value.matchAll(number)) {
        if (m.index > from) out.push({ type: "text", value: value.slice(from, m.index) });
        out.push({ type: "link", url: inBase(`/projects/${encodeURIComponent(refs.project)}/work/${m[0]}`), children: [{ type: "text", value: m[0] }] });
        from = m.index + m[0].length;
      }
      if (from < value.length) out.push({ type: "text", value: value.slice(from) });
      return out;
    }, (value) => value.search(number) >= 0);
  };
}

/** walk replaces every prose text node outside code and links that matches. */
function walk(node: MdNode, replace: (value: string) => MdNode[], matches: (value: string) => boolean): void {
  if (!Array.isArray(node.children)) return;
  const next: MdNode[] = [];
  for (const child of node.children) {
    if (child.type === "text" && typeof child.value === "string" && matches(child.value)) {
      next.push(...replace(child.value));
      continue;
    }
    if (child.type !== "link" && child.type !== "code" && child.type !== "inlineCode") {
      walk(child, replace, matches);
    }
    next.push(child);
  }
  node.children = next;
}

/** A link of the portal opens in its place, any other in a new tab that is told nothing of the portal. */
const opensHere = (href?: string) => Boolean(href?.startsWith("/") && !href.startsWith("//")) || Boolean(href?.startsWith(`${window.location.origin}/`));

/**
 * A picture somewhere else is not loaded until the reader asks: loading it
 * tells whoever keeps it that the comment was read, and by whom.
 */
function RemotePicture({ src, alt }: { src?: string; alt?: string }) {
  const [asked, setAsked] = useState(false);
  if (!src) return <>{alt}</>;
  if (asked) return <img src={src} alt={alt ?? ""} referrerPolicy="no-referrer" className="my-1 max-h-96 max-w-full rounded-md" />;
  return (
    <Button type="button" variant="outline" size="xs" className="max-w-full" onClick={(e) => { e.preventDefault(); setAsked(true); }}>
      <ImageDown aria-hidden /><span className="truncate">Load the picture from {placeOf(src)}{alt && `: ${alt}`}</span>
    </Button>
  );
}

function placeOf(src: string): string {
  try {
    return new URL(src, window.location.origin).host;
  } catch {
    return "another site";
  }
}

const PROSE = "prose prose-sm max-w-none leading-normal wrap-anywhere text-sm text-foreground prose-headings:my-1.5 prose-headings:text-sm prose-headings:text-foreground prose-a:text-link prose-strong:text-foreground prose-code:text-foreground prose-p:my-1 prose-pre:my-1 prose-pre:bg-muted prose-pre:text-foreground prose-blockquote:my-1 prose-blockquote:font-normal prose-blockquote:text-muted-foreground [&_pre_code]:text-xs prose-ol:my-1 prose-ul:my-1 marker:text-muted-foreground";

interface BodyProps {
  body: string;
  mentions?: string[];
  /** The text is shown as it was typed: a comment from before they were Markdown. */
  plain?: boolean;
  /** Left out where no work item can be named. */
  refs?: WorkRefs;
  className?: string;
}

/**
 * CommentBody renders a feedback thread body as Markdown (#2214): emphasis,
 * code, lists, headings, tables and links, with the author's line breaks kept
 * and delivered @-mentions as chips. Raw HTML is dropped, a link with a script
 * URL is not followed, as the asset Markdown renderer treats them, and a
 * picture from elsewhere is loaded only when asked for (#3596).
 *
 * A mention renders as a chip only when the server recorded it as delivered
 * (`metadata.mentions`); any other token reads as the text written.
 */
export function CommentBody({ body, mentions, plain = false, refs, className }: BodyProps) {
  const delivered = new Set((mentions ?? []).map((m) => m.toLowerCase()));
  const names = useDirectoryNames(scanMentions(body).flatMap((m) => (delivered.has(m.email) ? [m.email] : [])));
  const chip = (email: string, raw: string) => {
    if (!delivered.has(email)) return <span>{raw}</span>;
    return (
      <span title={sayAddress(email)} className="rounded-sm bg-selected px-1 font-medium text-link">
        @{sayPerson(names[email], email)}
      </span>
    );
  };
  if (plain) {
    return (
      <p className={cn("leading-normal whitespace-pre-wrap wrap-anywhere", className)} data-testid="comment-body">
        {splitBody(body).map((s, i) => (s.kind === "mention" ? <span key={i}>{chip(s.email, s.text)}</span> : s.text))}
      </p>
    );
  }

  const components: Components = {
    span: ({ node: _node, ...props }) => {
      const email = (props as Record<string, unknown>)["data-mention"];
      if (typeof email !== "string") return <span {...props} />;
      return chip(email, String((props as Record<string, unknown>)["data-raw"] ?? ""));
    },
    a: ({ node: _node, ...props }) => (opensHere(props.href) ? <a {...props} /> : <a {...props} target="_blank" rel="noopener noreferrer" />),
    img: ({ src, alt }) => <RemotePicture src={typeof src === "string" ? src : undefined} alt={alt} />,
  };

  return (
    <div className={cn(PROSE, className)} data-testid="comment-body">
      <ReactMarkdown remarkPlugins={[remarkGfm, remarkMentions, [remarkWork, refs], remarkSoftBreaks]} components={components} skipHtml>
        {body}
      </ReactMarkdown>
    </div>
  );
}

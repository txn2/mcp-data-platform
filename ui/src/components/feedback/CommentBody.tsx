import { createContext, useContext, useMemo, useState, type ReactNode } from "react";
import { ImageDown } from "lucide-react";
import ReactMarkdown, { defaultUrlTransform } from "react-markdown";
import remarkGfm from "remark-gfm";
import type { Components, ExtraProps } from "react-markdown";
import { useDirectoryNames } from "@/api/portal/hooks";
import { AuthImg } from "@/components/AuthImg";
import { contentOf, pageOf } from "@/components/discussion/Files";
import { placedId } from "@/components/discussion/placed";
import { PlaceIcon } from "@/components/knowledge/EntityChip";
import { Diagram, isDiagram, mayLoad } from "@/components/renderers/Diagram";
import { Button } from "@/components/ui/button";
import { TaskBox, useTasks } from "@/components/ui/task-box";
import { isRefUrn, pathOfRef } from "@/lib/entityRefs";
import { inBase } from "@/lib/inApp";
import { scanMentions, splitBody } from "@/lib/mentions";
import { sayAddress, sayPerson } from "@/lib/person";
import { rehypeTaskPlaces } from "@/lib/tasks";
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

/** A link may name anything of this platform, a picture only a file. */
const addressOf = (url: string, part: string) => ((part === "href" ? isRefUrn(url) : placedId(url)) ? url : defaultUrlTransform(url));

/** What a link names on this platform opens in its place, under the words of whoever wrote it. What has no page is only its words. */
function Linked({ href, children, node: _node, ...rest }: React.ComponentProps<"a"> & ExtraProps) {
  const to = isRefUrn(href) ? pathOfRef(href!) : undefined;
  if (to === null) return <>{children}</>;
  if (to) return <a href={inBase(to)}><PlaceIcon href={to} />{children}</a>;
  const elsewhere = !opensHere(href) && { target: "_blank", rel: "noopener noreferrer" };
  return <a href={href} {...rest} {...elsewhere}>{children}</a>;
}

/** A diagram is drawn as in any other text. One that may load a picture from elsewhere is drawn when the reader asks. */
function Code({ className, children, node: _node, ...rest }: React.ComponentProps<"code"> & ExtraProps) {
  const [asked, setAsked] = useState(false);
  if (!className?.includes("language-mermaid")) return <code className={className} {...rest}>{children}</code>;
  const source = String(children).replace(/\n$/, "");
  if (asked || !mayLoad(source)) return <Diagram source={source} />;
  return <Button type="button" variant="outline" size="xs" onClick={() => setAsked(true)}><ImageDown aria-hidden />Load the diagram, with pictures from elsewhere</Button>;
}

const Pre = ({ node, ...rest }: React.ComponentProps<"pre"> & ExtraProps) => (isDiagram(node) ? <>{rest.children}</> : <pre {...rest} />);

/** A picture of the project, at its place in the text. The server gives it only to who may open it. */
function PlacedPicture({ id, alt }: { id: string; alt?: string }) {
  const file = { resource_id: id };
  return (
    <a href={pageOf(file)} target="_blank" rel="noopener" aria-label={`Open ${alt || "the picture"}`} className="my-1.5 block w-fit max-w-full">
      <AuthImg src={contentOf(file)} alt={alt ?? ""} loading="lazy" className="m-0 max-h-96 min-h-12 max-w-full rounded-md border object-contain md:max-w-140" />
    </a>
  );
}

function Picture({ src, alt }: { src?: string; alt?: string }) {
  const id = placedId(src);
  if (id) return <PlacedPicture id={id} alt={alt} />;
  if (!src && alt?.startsWith("Uploading ")) return <span className="my-1.5 block w-fit rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground">{alt}</span>;
  return <RemotePicture src={src} alt={alt} />;
}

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

/** How a comment shows the people it names. */
const Named = createContext<(email: string, raw: string) => ReactNode>((_, raw) => raw);

function Span({ node: _node, ...props }: React.ComponentProps<"span"> & ExtraProps) {
  const name = useContext(Named);
  const { "data-mention": email, "data-raw": raw } = props as Record<string, unknown>;
  return typeof email === "string" ? <>{name(email, String(raw ?? ""))}</> : <span {...props} />;
}

// They stay the same parts when a comment is drawn again, or its pictures and diagrams would be loaded again.
const PARTS: Components = {
  span: Span,
  a: Linked,
  code: Code,
  pre: Pre,
  img: ({ src, alt }) => <Picture src={typeof src === "string" ? src : undefined} alt={alt} />,
};

const PROSE = "prose prose-sm max-w-none leading-normal wrap-anywhere text-sm text-foreground prose-headings:my-1.5 prose-headings:text-sm prose-headings:text-foreground prose-a:text-link prose-strong:text-foreground prose-code:text-foreground prose-p:my-1 prose-pre:my-1 prose-pre:bg-muted prose-pre:text-foreground prose-blockquote:my-1 prose-blockquote:font-normal prose-blockquote:text-muted-foreground [&_pre_code]:text-xs prose-ol:my-1 prose-ul:my-1 marker:text-muted-foreground [&_.contains-task-list]:list-none [&_.contains-task-list]:pl-0.5 [&_table]:my-1.5 [&_td]:border [&_td]:px-2 [&_td]:py-1 [&_th]:border [&_th]:px-2 [&_th]:py-1 [&_table]:w-auto";

interface BodyProps {
  body: string;
  mentions?: string[];
  /** The text is shown as it was typed: a comment from before they were Markdown. */
  plain?: boolean;
  /** Left out where no work item can be named. */
  refs?: WorkRefs;
  /** Presses the task whose list item starts at a place in the text. Without it the boxes are only read. */
  onTask?: (at: number, on: boolean) => void;
  className?: string;
}

/**
 * CommentBody renders a feedback thread body as Markdown (#2214): emphasis,
 * code, lists, headings, tables and links, with the author's line breaks kept
 * and delivered @-mentions as chips, and diagrams drawn. Raw HTML is dropped, a
 * link with a script URL is not followed, as the asset Markdown renderer treats
 * them, and a picture from elsewhere is loaded only when asked for (#3596).
 *
 * A mention renders as a chip only when the server recorded it as delivered
 * (`metadata.mentions`); any other token reads as the text written.
 */
export function CommentBody({ body, mentions, plain = false, refs, onTask, className }: BodyProps) {
  const task = useTasks(TaskBox, onTask);
  const parts = useMemo((): Components => ({ ...PARTS, input: task }), [task]);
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

  return (
    <div className={cn(PROSE, className)} data-testid="comment-body">
      <Named value={chip}>
        <ReactMarkdown remarkPlugins={[remarkGfm, remarkMentions, [remarkWork, refs], remarkSoftBreaks]} rehypePlugins={[rehypeTaskPlaces]} components={parts} urlTransform={addressOf} skipHtml>
          {body}
        </ReactMarkdown>
      </Named>
    </div>
  );
}

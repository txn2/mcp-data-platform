import { Children, useCallback, useContext, useState, type ReactNode } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import type { Components } from "react-markdown";
import { Button } from "@/components/ui/button";
import { TaskSign, useTasks } from "@/components/ui/task-box";
import { useViewerPlace, ViewerEmpty, ViewerFrame } from "@/components/ui/viewer";
import { addressOf } from "./address";
import { CodeBox } from "./CodeBox";
import { AskedDiagram, Diagram, isDiagram } from "./Diagram";
import { Picture, PlacedPicture } from "./Picture";
import { TableBox } from "./TableBox";
import { EntityChip, PlaceIcon } from "@/components/knowledge/EntityChip";
import { AssetLinkContext, assetLinkId, externalLinkProps, portalAssetHref } from "@/lib/assetLinks";
import { isRefUrn, namedRef, REF_TOKEN_SOURCE, trimRefToken, unopenedText, wordsOfRef, type ResolvedRef } from "@/lib/entityRefs";
import { placedId } from "@/lib/filePlace";
import { rehypeTaskPlaces } from "@/lib/tasks";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type MdNode = { type?: string; value?: string; url?: string; children?: any[] };

function splitRefTokens(value: string): MdNode[] {
  const re = new RegExp(REF_TOKEN_SOURCE, "g");
  const out: MdNode[] = [];
  let last = 0;
  let m: RegExpExecArray | null;
  while ((m = re.exec(value)) !== null) {
    if (m.index > last) out.push({ type: "text", value: value.slice(last, m.index) });
    // Trailing sentence punctuation absorbed by the token's char class is split
    // back out so the chip url matches the (trimmed) resolved ref and the
    // punctuation renders as ordinary prose after the chip (#704).
    const token = trimRefToken(m[0]);
    out.push({ type: "link", url: token, children: [{ type: "text", value: token }] });
    const trailing = m[0].slice(token.length);
    if (trailing) out.push({ type: "text", value: trailing });
    last = m.index + m[0].length;
  }
  if (last === 0) return [{ type: "text", value }];
  if (last < value.length) out.push({ type: "text", value: value.slice(last) });
  return out;
}

function walkRefs(node: MdNode): void {
  if (!Array.isArray(node.children)) return;
  const next: MdNode[] = [];
  for (const child of node.children) {
    if (child.type === "text" && typeof child.value === "string") {
      next.push(...splitRefTokens(child.value));
    } else {
      // Do not descend into links (already a chip) or code (literal).
      if (child.type !== "link" && child.type !== "code" && child.type !== "inlineCode") {
        walkRefs(child);
      }
      next.push(child);
    }
  }
  node.children = next;
}

// remarkEntityRefs converts bare mcp:/urn: tokens in text into link nodes so they
// render as entity chips via the `a` override, even when the author wrote a bare
// token rather than a markdown link (#678).
function remarkEntityRefs() {
  return (tree: MdNode) => walkRefs(tree);
}

const VALUE = /\{\{([^{}\n]+)\}\}/g;
const VALUE_TAG = "rounded-sm border bg-muted px-1 font-medium text-foreground";

/** The text with each value it asks for in a node of its own. */
function splitValues(text: string, values: string[]): MdNode[] {
  const out: object[] = [];
  let last = 0;
  for (const m of text.matchAll(VALUE)) {
    if (!values.includes(m[1]!)) continue;
    out.push({ type: "text", value: text.slice(last, m.index) }, { type: "emphasis", data: { hName: "span", hProperties: { className: VALUE_TAG } }, children: [{ type: "text", value: m[1] }] });
    last = m.index + m[0].length;
  }
  return [...out, { type: "text", value: text.slice(last) }] as MdNode[];
}

/** Draws each `{{name}}` of a prompt as a small sign. Code stays as it is written. */
function remarkValues(values: string[]) {
  const walk = (node: MdNode) => {
    node.children = node.children?.flatMap((child: MdNode) => {
      if (child.type === "text" && child.value !== undefined) return splitValues(child.value, values);
      walk(child);
      return [child];
    });
  };
  return walk;
}

const pluginsFor = (values: string[] = []): React.ComponentProps<typeof ReactMarkdown>["remarkPlugins"] => [remarkGfm, remarkEntityRefs, [remarkValues, values]];

/** imageAddress is where an image would load from, shown in its place. */
export function imageAddress(src: unknown): string {
  if (typeof src !== "string" || src === "") return "no address";
  try {
    const u = new URL(src, window.location.href);
    return `${u.host}${u.pathname}`;
  } catch {
    return src;
  }
}

/** UnloadedImage stands where a vendor page's image would be: nothing is fetched. */
function UnloadedImage({ src }: { src: unknown }) {
  return (
    <span className="not-prose my-2 block rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground">
      External image not shown: <code>{imageAddress(src)}</code>
    </span>
  );
}

/** UndrawnDiagram stands where a vendor page's diagram would be drawn. */
function UndrawnDiagram({ source }: { source: string }) {
  const [open, setOpen] = useState(false);
  return (
    <span className="not-prose my-2 block rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground">
      This diagram is not displayed here.{" "}
      <Button type="button" variant="link" size="xs" className="h-auto px-0" onClick={() => setOpen((v) => !v)}>
        {open ? "Hide source" : "Show source"}
      </Button>
      {open && <pre className="mt-2 whitespace-pre-wrap font-mono">{source}</pre>}
    </span>
  );
}

/** writtenText is the plain text of a link's children, "" when they hold markup. */
function writtenText(children: ReactNode): string | null {
  const parts = Children.toArray(children);
  return parts.every((c) => typeof c === "string" || typeof c === "number") ? parts.join("") : null;
}

/** Unopened stands for a reference whose item the reader cannot open, or which is gone. */
function Unopened({ urn, children }: { urn: string; children?: ReactNode }) {
  const written = writtenText(children);
  if (written === null) return <>{children}</>;
  const text = unopenedText(urn, written);
  return text === written ? <>{children}</> : <span className="text-muted-foreground">{text}</span>;
}

type ImgProps = React.ComponentProps<"img"> & { node?: unknown };

/** A picture that loads from elsewhere when the reader asks. */
const Asked = ({ src, alt }: ImgProps) => <Picture src={typeof src === "string" ? src : undefined} alt={alt} />;

/** A picture that names a file of Resources is that file. Any other is as it is written. */
function Named({ node: _node, ...rest }: ImgProps) {
  const id = placedId(typeof rest.src === "string" ? rest.src : undefined);
  if (id) return <PlacedPicture id={id} alt={rest.alt} />;
  return rest.src ? <img {...rest} /> : <>{rest.alt}</>;
}

/** How a picture is drawn: not at all on a vendor's page, when asked, or as written. */
const pictureFor = (vendor?: boolean, asks?: boolean): Components["img"] => (vendor ? ({ src }: ImgProps) => <UnloadedImage src={src} /> : asks ? Asked : Named);

export function MarkdownRenderer({
  content,
  bare,
  fileName,
  refs,
  onNavigate,
  vendor,
  values,
  onTask,
  asks,
}: {
  content: string | null | undefined;
  bare?: boolean;
  fileName?: string;
  refs?: Map<string, ResolvedRef>;
  onNavigate?: (path: string) => void;
  /**
   * vendor renders a page an API vendor wrote (#2880): no image is loaded,
   * since its address is the vendor's to choose, and no diagram is drawn.
   */
  vendor?: boolean;
  /** The values that a prompt asks for. Each `{{name}}` of them is drawn as a small sign. */
  values?: string[];
  /** Presses the task whose list item starts at a place in the text, for whoever may change it. Without it the boxes are only read. */
  onTask?: (at: number, on: boolean) => void;
  /** Nothing is loaded from elsewhere, a picture or a diagram with one, until the reader asks (#3755). */
  asks?: boolean;
}) {
  const follower = useContext(AssetLinkContext);
  const { fill } = useViewerPlace();
  const name = fileName || "Markdown";
  const task = useTasks(TaskSign, onTask);
  const components: Components = {
    // Render mcp:/urn: links as entity chips; ordinary links are unchanged.
    a: useCallback(
      ({ href, children, node: _node, ...rest }:
        React.ComponentProps<"a"> & { node?: unknown }) => {
        // A link between assets in an asset's own content (#2432): a plain
        // link with the author's text that opens the target's portal page.
        // Nothing about the target is read or shown before the click; its
        // page decides what the reader sees. A knowledge page, which resolves
        // its references, keeps its chips.
        const linked = refs ? null : assetLinkId(href);
        if (linked) {
          return (
            <a
              href={portalAssetHref(linked)}
              onClick={(e) => {
                if (!follower || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
                e.preventDefault();
                follower.open(linked);
              }}
            >
              {children}
            </a>
          );
        }
        if (isRefUrn(href)) {
          const resolved = refs?.get(href as string);
          // An item the reader cannot open, or one that is gone, is shown as the
          // author's link text, or in words where the text is the reference
          // itself: never by its id (#3048).
          if (resolved && !namedRef(href as string, resolved)) {
            return <Unopened urn={href as string}>{children}</Unopened>;
          }
          // Where nothing resolves it, the author's own words say what it is.
          return <EntityChip urn={href as string} resolved={resolved} words={resolved ? undefined : wordsOfRef(href as string, writtenText(children))} onNavigate={onNavigate} />;
        }
        // A link to another site opens in a new tab, so the reader keeps the
        // portal (#2501).
        return (
          <a href={href} {...rest} {...externalLinkProps(href)}>
            <PlaceIcon href={href} />{children}
          </a>
        );
      },
      [refs, onNavigate, follower],
    ),
    code: useCallback(
      // react-markdown passes `node` (hast AST) — destructure it out so it
      // doesn't leak into the DOM as an invalid attribute.
      ({ className, children, node: _node, ...rest }:
        React.ComponentProps<"code"> & { node?: unknown }) => {
        const match = /language-(\w+)/.exec(className || "");
        const lang = match?.[1];
        const text = String(children).replace(/\n$/, "");

        if (lang === "mermaid" && vendor) {
          return <UndrawnDiagram source={text} />;
        }
        if (lang === "mermaid") return asks ? <AskedDiagram source={text} /> : <Diagram source={text} />;

        return (
          <code className={className} {...rest}>
            {children}
          </code>
        );
      },
      [vendor, asks],
    ),
    table: TableBox,
    input: task,
    // Strip the `node` prop from <pre> as well to prevent DOM warnings.
    pre: useCallback(
      ({ node, ...rest }: React.ComponentProps<"pre"> & { node?: unknown }) => (
        // A diagram is a drawing, so it has no box of code around it.
        isDiagram(node) ? <>{rest.children}</> : <CodeBox {...rest} />
      ),
      [],
    ),
    img: pictureFor(vendor, asks),
  };

  if (!content?.trim()) return bare ? null : <ViewerFrame name={name}><ViewerEmpty /></ViewerFrame>;

  const page = (
    // prose-code:before/after:content-none suppresses Typography's inline-code
    // quotes: rendered markdown never displays the backticks of its own source.
    // Typography makes code smaller than the text around it, twice in a block.
    <div
      data-feedback-anchorable
      className={`prose prose-sm max-w-none dark:prose-invert prose-code:before:content-none prose-code:after:content-none prose-pre:text-xs [&_pre_code]:text-xs prose-a:font-medium prose-a:text-link prose-a:no-underline prose-a:hover:underline [&>*:first-child]:mt-0 [&>*:last-child]:mb-0 ${bare ? "" : fill ? "p-6" : "rounded-lg border bg-card p-6"}`}
    >
      <ReactMarkdown
        remarkPlugins={pluginsFor(values)}
        rehypePlugins={[rehypeTaskPlaces]}
        components={components}
        // An entity reference (mcp:) is kept, so the `a` override can chip it;
        // everything else keeps react-markdown's default URL sanitization.
        urlTransform={addressOf}
      >
        {content}
      </ReactMarkdown>
    </div>
  );
  // In a window the text moves inside it, and the keys reach it there.
  return fill && !bare ? <ViewerFrame name={name}>{page}</ViewerFrame> : page;
}

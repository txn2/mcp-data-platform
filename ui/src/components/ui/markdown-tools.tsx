import { Fragment, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from "react";
import { AtSign, Bold, Code, Heading, Image, Italic, Link, List, ListOrdered, ListTodo, Minus, Quote, Shapes, Table, type LucideIcon } from "lucide-react";

import type { MarkdownTool } from "@/lib/documentMarkdown";
import { cn } from "@/lib/utils";
import { IconButton } from "./button";

// The one list of what formats Markdown, for a document and for a comment
// (#3731). A button that is added here is in both.

export type ToolId = MarkdownTool | "link" | "picture" | "person";

interface Tool {
  id: ToolId;
  icon: LucideIcon;
  label: string;
  /** Shown beside the icon where there is room. */
  named?: boolean;
  keys?: string;
}

const TOOLS: Tool[][] = [
  [{ id: "bold", icon: Bold, label: "Bold", keys: "Meta+B" }, { id: "italic", icon: Italic, label: "Italic", keys: "Meta+I" }, { id: "heading", icon: Heading, label: "Heading" }],
  [{ id: "bullets", icon: List, label: "Bullet list" }, { id: "numbers", icon: ListOrdered, label: "Numbered list" }, { id: "tasks", icon: ListTodo, label: "Task list" }, { id: "quote", icon: Quote, label: "Quote" }],
  [
    { id: "link", icon: Link, label: "Link", named: true, keys: "Meta+K" }, { id: "table", icon: Table, label: "Table", named: true }, { id: "picture", icon: Image, label: "Image", named: true },
    { id: "diagram", icon: Shapes, label: "Diagram", named: true }, { id: "code", icon: Code, label: "Code" }, { id: "line", icon: Minus, label: "Divider" },
  ],
  [{ id: "person", icon: AtSign, label: "Name someone" }],
];

interface MarkdownToolsProps {
  onTool: (tool: MarkdownTool) => void;
  onLink: () => void;
  /** Without it there is no button for a picture. */
  onPicture?: () => void;
  /** The same, where a menu asks where the picture comes from: it wraps the button. */
  picture?: (button: ReactNode) => ReactNode;
  /** Without it nobody can be named here. */
  onPerson?: () => void;
  /** Small buttons without words, for a box in a page. */
  small?: boolean;
  /** The few that a small box has. Without it there are all of them. */
  only?: readonly ToolId[];
  /** One more button at the end. It gets what makes it a stop for the arrow keys. */
  last?: (stop: ReturnType<ReturnType<typeof useStops>["stop"]>) => ReactNode;
}

/** One stop for Tab, so that the text is near. The arrows go from button to button. */
function useStops() {
  const [at, setAt] = useState("bold");
  return { stop: (id: string) => ({ "data-tool": id, tabIndex: at === id ? 0 : -1, onFocus: () => setAt(id) }) };
}

export function MarkdownTools({ onTool, onLink, onPicture, picture, onPerson, small = false, only, last }: MarkdownToolsProps) {
  const row = useRef<HTMLDivElement>(null);
  const { stop } = useStops();
  const own: Partial<Record<ToolId, (() => void) | undefined>> = { link: onLink, picture: onPicture, person: onPerson };
  const press = (id: ToolId) => (id in own ? own[id]?.() : onTool(id as MarkdownTool));
  const shown = TOOLS.map((group) => group.filter((t) => !only || only.includes(t.id)).filter((t) => !(t.id in own) || own[t.id] || (t.id === "picture" && picture))).filter((group) => group.length > 0);
  return (
    <div ref={row} role="toolbar" aria-label="Formatting" className="flex flex-none items-center gap-px md:flex-wrap" onKeyDown={(e) => moveAlong(e, row)}>
      {shown.map((group, i) => (
        <Fragment key={i}>
          <span aria-hidden className="mx-1 h-5 w-px flex-none bg-border" />
          {group.map((tool) => {
            const named = tool.named && !small;
            const button = (
              <IconButton key={tool.id} label={tool.label} size={small ? "icon-sm" : undefined} aria-keyshortcuts={tool.keys} className={cn("flex-none", named && "@4xl:w-auto @4xl:gap-1.5 @4xl:px-2")} onClick={() => press(tool.id)} {...stop(tool.id)}>
                <tool.icon aria-hidden />{named && <span aria-hidden className="hidden @4xl:inline">{tool.label}</span>}
              </IconButton>
            );
            return tool.id === "picture" && picture ? <Fragment key={tool.id}>{picture(button)}</Fragment> : button;
          })}
        </Fragment>
      ))}
      {last?.(stop("last"))}
    </div>
  );
}

function moveAlong(e: KeyboardEvent, row: RefObject<HTMLDivElement | null>) {
  const buttons = [...(row.current?.querySelectorAll<HTMLElement>("[data-tool]") ?? [])];
  const now = buttons.findIndex((b) => b === document.activeElement);
  const next = { ArrowRight: now + 1, ArrowLeft: now - 1, Home: 0, End: buttons.length - 1 }[e.key];
  if (next === undefined || now < 0) return;
  e.preventDefault();
  buttons[(next + buttons.length) % buttons.length]?.focus();
}

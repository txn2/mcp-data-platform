import { ArrowLeft, ChevronRight } from "lucide-react";
import * as React from "react";

import { inside } from "@/lib/boardOrder";
import { pathOf, type TreeNode, type TreeRow } from "@/lib/treeOrder";
import { cn } from "@/lib/utils";
import { Refused, Saving } from "./board-parts";
import { Button } from "./button";
import { Marked } from "./picker-item";
import type { TreeShared } from "./tree";

const NAME = "min-h-11 min-w-0 flex-1 cursor-pointer rounded-sm text-left wrap-anywhere outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring aria-[current]:font-semibold";

function Row({ node, tree, children }: { node: TreeNode; tree: TreeShared; children?: React.ReactNode }) {
  const { moves, current, onOpen, menu } = tree;
  const { id } = node;
  return (
    <li data-item={id} className="border-t first:border-t-0">
      <div className="flex items-center gap-1">
        <button type="button" data-focus={`open-${id}`} aria-current={id === current ? "page" : undefined} className={NAME} onClick={() => onOpen(id)}>{node.title}</button>
        {children}
        {moves.isSaving(id) ? <Saving /> : menu(node)}
      </div>
      <Refused item={id} refusal={moves.refused[id]} onOk={() => tree.settle(id)} />
    </li>
  );
}

/** On a phone: one level, with the way back. At the eighth level a whole tree has no room left for names. */
export function TreeLevel({ tree, level, onLevel }: { tree: TreeShared; level: string; onLevel: (level: string, focus: string) => void }) {
  const nodes = tree.moves.items;
  const { noun } = tree;
  const at = nodes.find((x) => x.id === level);
  const beside = inside(nodes, at ? level : "");
  const above = nodes.find((x) => x.id === at?.in);
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
      {at && (
        <>
          <Button variant="ghost" className="max-w-full justify-self-start" onClick={() => onLevel(at.in, `into-${level}`)}>
            <ArrowLeft aria-hidden /><span className="truncate">{above?.title ?? `All ${noun.many}`}</span>
          </Button>
          <h4 tabIndex={-1} data-focus="level" className="font-semibold wrap-anywhere outline-none">{at.title}</h4>
        </>
      )}
      <ul>
        {beside.map((node) => {
          const n = inside(nodes, node.id).length;
          return (
            <Row key={node.id} node={node} tree={tree}>
              {n > 0 && (
                <Button variant="ghost" data-focus={`into-${node.id}`} aria-label={`${n} ${n === 1 ? noun.one : noun.many} under ${node.title}`} onClick={() => onLevel(node.id, "level")}>
                  {n}<ChevronRight aria-hidden />
                </Button>
              )}
            </Row>
          );
        })}
        {beside.length === 0 && <li className="py-2 text-muted-foreground">Nothing under it.</li>}
      </ul>
    </div>
  );
}

const FOUND = 50;

/** What a search finds on a phone: each with what it stands under. */
export function TreeFound({ tree, rows, text }: { tree: TreeShared; rows: TreeRow<TreeNode>[]; text: string }) {
  return (
    <ul>
      {rows.slice(0, FOUND).map(({ node }) => (
        <li key={node.id} className={cn("border-t py-1 first:border-t-0")}>
          <button type="button" data-focus={`open-${node.id}`} className={cn(NAME, "w-full")} onClick={() => tree.onOpen(node.id)}><Marked text={node.title} typed={text} /></button>
          <div className="text-xs text-muted-foreground wrap-anywhere">{pathOf(tree.moves.items, node.id).map((x) => x.title).join(" › ") || "At the top"}</div>
        </li>
      ))}
    </ul>
  );
}

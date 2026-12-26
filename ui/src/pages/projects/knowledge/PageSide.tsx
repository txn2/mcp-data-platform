import { Pencil, Trash2 } from "lucide-react";

import type { PageList, PageRow } from "@/api/portal/hooks/projectPages";
import { Card } from "@/components/ui/card";
import { Tree } from "@/components/ui/tree";
import { actions } from "../words";
import { FindBox } from "../parts";
import type { TreeNode } from "@/lib/treeOrder";
import { LinkedPages } from "./LinkedPages";
import { PageFinds } from "./PageFinds";
import { BRIEF_FIRST } from "./pageWords";
import { useMovePage } from "./usePageMoves";

/** So few are seen at a glance. */
/** So many pages are seen as a whole. */
const SHORT = 30;
const FEW = 5;

/** Every page of the project: the ones it keeps itself, and the ones that others keep. */
export function PageSide({ project, list, nodes, current, write, q, onFind, onOpen, onAdd, onEdit, onDelete, onLink, onTakeOut }: {
  project: string;
  list: PageList;
  nodes: TreeNode[];
  current: string;
  write: boolean;
  q: string;
  onFind: (q: string) => void;
  onOpen: (id: string) => void;
  /** Makes one under another, "" for the top. */
  onAdd: (under: string) => void;
  onEdit: (id: string) => void;
  onDelete: (page: PageRow) => void;
  onLink: () => void;
  onTakeOut: (page: PageRow) => void;
}) {
  const move = useMovePage(project);
  const brief = list.brief_page_id ?? "";
  const more = (id: string) => ({
    actions: actions({ id: "edit", label: "Edit", icon: Pencil, onSelect: () => onEdit(id) }),
    destructive: actions(id !== brief && { id: "delete", label: "Delete…", icon: Trash2, onSelect: () => onDelete(list.own.find((p) => p.id === id)!) }),
  });
  return (
    <Card role="region" aria-label="All pages" className="grid grid-cols-[minmax(0,1fr)] content-start gap-2 px-2.5 py-2.5">
      {(q || list.own.length + list.linked.length > FEW) && <FindBox label="Find in all pages" value={q} onChange={onFind} className="w-full" />}
      {q ? <PageFinds project={project} q={q} nodes={nodes} current={current} onOpen={onOpen} onAll={() => onFind("")} /> : (
        <>
          <Tree
            bare
            unfolded={nodes.length <= SHORT}
            label="Pages"
            nodes={nodes}
            current={current}
            first={{ id: brief, reason: BRIEF_FIRST }}
            onOpen={onOpen}
            onMove={write ? move : undefined}
            onAdd={write ? onAdd : undefined}
            more={more}
          />
          <LinkedPages project={project} list={list} current={current} write={write} onOpen={onOpen} onAdd={onLink} onTakeOut={onTakeOut} />
        </>
      )}
    </Card>
  );
}

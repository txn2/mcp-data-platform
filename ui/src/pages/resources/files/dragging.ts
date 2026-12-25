import { useRef, type DragEvent } from "react";

import { DRAGGED } from "./FolderSide";
import type { FolderItem, Kept } from "./items";
import type { FilePlace } from "./place";

const OVER = "data-over";
const rowAt = (e: { target: EventTarget }) => (e.target instanceof Element ? e.target.closest<HTMLElement>("[data-row]") : null);
const clear = (box: HTMLElement) => box.querySelectorAll(`[${OVER}]`).forEach((r) => r.removeAttribute(OVER));

interface Options {
  /** The files and folders on the page. */
  kept: Kept[];
  /** What is chosen: dragging one of them takes all along. */
  chosen: Kept[];
  onMove: (items: Kept[], onto: FilePlace) => void;
}

const mayMove = (i: Kept) => (i.kind === "file" ? i.row.may_move : i.row.may_change);

/** Rows can be dragged onto a folder of the list or of the tree. The move is asked about before it is made. */
export function useDragging({ kept, chosen, onMove }: Options) {
  const held = useRef<Kept[]>([]);
  const folderAt = (e: { target: EventTarget }): FolderItem | null => {
    const id = rowAt(e)?.dataset.row;
    const item = kept.find((i) => i.id === id);
    return item?.kind === "folder" && item.row.may_change && !held.current.includes(item) ? item : null;
  };
  const isOurs = (e: DragEvent) => Array.from(e.dataTransfer.types).includes(DRAGGED);
  const drag = {
    onDragStart: (e: DragEvent<HTMLElement>) => {
      const id = rowAt(e)?.dataset.row;
      const item = kept.find((i) => i.id === id);
      held.current = item && chosen.some((i) => i.id === item.id) ? chosen : item ? [item] : [];
      if (held.current.length && held.current.every(mayMove)) e.dataTransfer.setData(DRAGGED, "1");
      else held.current = [];
    },
    onDragOverCapture: (e: DragEvent<HTMLElement>) => {
      clear(e.currentTarget);
      const folder = folderAt(e);
      if (!folder) return;
      rowAt(e)!.setAttribute(OVER, "");
      if (isOurs(e)) e.preventDefault();
    },
    onDragEnd: (e: DragEvent<HTMLElement>) => {
      clear(e.currentTarget);
      held.current = [];
    },
    onDropCapture: (e: DragEvent<HTMLElement>) => {
      clear(e.currentTarget);
      const folder = folderAt(e);
      if (!folder || !isOurs(e)) return;
      e.preventDefault();
      onMove(held.current, { library: folder.row.library, path: folder.row.path });
    },
  };
  return { drag, folderAt, onto: (place: FilePlace) => { if (held.current.length) onMove(held.current, place); } };
}

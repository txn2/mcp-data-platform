import type { CSSProperties, ReactNode } from "react";
import { closestCenter, DndContext, KeyboardSensor, PointerSensor, useSensor, useSensors, type DragEndEvent } from "@dnd-kit/core";
import { SortableContext, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { GripVertical } from "lucide-react";

import { Button } from "@/components/ui/button";

/** Rows that can be put in another order, by dragging or with the arrow keys. */
export function SortableList({ keys, onMove, children }: { keys: string[]; onMove: (key: string, to: number) => void; children: ReactNode }) {
  // A few pixels, so that a press on the grip is not a move.
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }), useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }));
  const drop = ({ active, over }: DragEndEvent) => {
    if (over && over.id !== active.id) onMove(String(active.id), keys.indexOf(String(over.id)));
  };
  return (
    <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={drop}>
      <SortableContext items={keys} strategy={verticalListSortingStrategy}>{children}</SortableContext>
    </DndContext>
  );
}

/** What a row needs to be moved: its place, and the grip that moves it. A phone has Move up and Move down in the menu instead. */
export function useSortableRow(key: string, label: string): { ref: (el: HTMLElement | null) => void; style: CSSProperties; grip: ReactNode } {
  const { attributes, listeners, setNodeRef, transform, transition } = useSortable({ id: key });
  return {
    ref: setNodeRef,
    style: { transform: CSS.Translate.toString(transform), transition },
    grip: (
      <Button {...attributes} {...listeners} type="button" variant="ghost" size="icon" aria-label={`Move ${label}`} title="Drag to move, or press Enter and use the arrow keys" className="shrink-0 cursor-grab touch-none text-muted-foreground max-md:hidden">
        <GripVertical aria-hidden />
      </Button>
    ),
  };
}

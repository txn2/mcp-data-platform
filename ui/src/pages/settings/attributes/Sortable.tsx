import type { CSSProperties, ReactNode } from "react";
import { closestCenter, DndContext, KeyboardSensor, PointerSensor, useSensor, useSensors, type DragEndEvent } from "@dnd-kit/core";
import { SortableContext, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { GripVertical } from "lucide-react";
import { Button } from "@/components/ui/button";
import { moved } from "./catalogWords";

/** SortableList lets its rows be put in another order, by dragging or with the arrow keys. */
export function SortableList({ keys, onOrder, children }: { keys: string[]; onOrder: (keys: string[]) => void; children: ReactNode }) {
  const sensors = useSensors(useSensor(PointerSensor), useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }));
  const drop = ({ active, over }: DragEndEvent) => {
    if (over && over.id !== active.id) onOrder(moved(keys, String(active.id), String(over.id)));
  };
  return (
    <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={drop}>
      <SortableContext items={keys} strategy={verticalListSortingStrategy}>
        {children}
      </SortableContext>
    </DndContext>
  );
}

/** useSortableRow is what a row needs to be moved: its place, and the grip that moves it. */
export function useSortableRow(key: string, label: string): { ref: (el: HTMLElement | null) => void; style: CSSProperties; grip: ReactNode } {
  const { attributes, listeners, setNodeRef, transform, transition } = useSortable({ id: key });
  return {
    ref: setNodeRef,
    style: { transform: CSS.Translate.toString(transform), transition },
    grip: (
      <Button {...attributes} {...listeners} type="button" variant="ghost" size="icon-xs" aria-label={`Move ${label}`} className="shrink-0 cursor-grab text-muted-foreground">
        <GripVertical />
      </Button>
    ),
  };
}

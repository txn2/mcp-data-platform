import { BookOpen, Boxes, CalendarDays, ChartColumn, FileText, FolderKanban, Globe, History, Inbox, LayoutGrid, MessageSquareText, Pencil, Share2, SquareCheck, Star, Zap, type LucideIcon } from "lucide-react";

/** The pictures of the widgets, by the names in the list of widgets. */
export const WIDGET_ICONS: Record<string, LucideIcon> = {
  "book-open": BookOpen, boxes: Boxes, "calendar-days": CalendarDays, "chart-column": ChartColumn, "file-text": FileText, "folder-kanban": FolderKanban, globe: Globe, history: History, inbox: Inbox,
  "layout-grid": LayoutGrid, "message-square-text": MessageSquareText, pencil: Pencil, "share-2": Share2, "square-check": SquareCheck, star: Star, zap: Zap,
};

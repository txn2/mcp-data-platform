import { CalendarClock } from "lucide-react";

import { MINE } from "@/api/portal/hooks/projectTimeline";
import { Say } from "@/components/ui/say";
import { Timeline } from "../projects/timeline/TimelinePage";
import type { Navigate } from "./address";

const OWN = { id: MINE, hasSubs: false, admin: true };

/** What the reader was told, with their own work and the dates of their projects ahead, on the drawing of a project's timeline (#3598). */
export const TimelineTab = ({ location, onNavigate }: { location: string; onNavigate: Navigate }) => (
  <Timeline of={OWN} location={location} onNavigate={onNavigate} none={<Say icon={CalendarClock} title="Nothing here yet">Notifications, work items and epics assigned to you, and the dates of your projects appear here.</Say>} />
);

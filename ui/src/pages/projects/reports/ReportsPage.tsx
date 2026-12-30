import type { PartProps } from "../words";
import { Report } from "./Report";

/** What is recorded in a project and the ones below it (#3714). */
export const ReportsPage = ({ project, location, onNavigate }: PartProps) => <Report location={location} project={project.id} onNavigate={onNavigate} />;

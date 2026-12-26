import { ComparePersonas } from "./ComparePersonas";
import { PersonaPage } from "./PersonaPage";
import { PersonasPage } from "./PersonasPage";
import { LIST } from "./words";

const ONE = /^\/admin\/personas\/([^/]+)(?:\/([^/]+))?$/;

/** The addresses under Personas: the list, two side by side, and one persona with the part that is open. */
export function PersonaRoutes({ route, currentPath, onNavigate }: { route: string; currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  if (route === LIST) return <PersonasPage currentPath={currentPath} onNavigate={onNavigate} />;
  const [, name, tab = ""] = ONE.exec(route) ?? [];
  if (name === "compare") {
    const asked = new URLSearchParams(currentPath.split("?")[1]);
    const [a, b] = [asked.get("a") ?? "", asked.get("b") ?? ""];
    return <ComparePersonas key={`${a} ${b}`} a={a} b={b} onNavigate={onNavigate} />;
  }
  return name ? <PersonaPage key={name} name={decodeURIComponent(name)} tab={tab} currentPath={currentPath} onNavigate={onNavigate} /> : null;
}

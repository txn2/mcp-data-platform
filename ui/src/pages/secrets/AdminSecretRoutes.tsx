import { SecretPage } from "./SecretPage";
import { SecretsPage } from "./SecretsPage";
import { LIST } from "./words";

const ONE = /^\/admin\/secrets\/([^/]+)$/;

interface Props {
  route: string;
  currentPath: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}

/** The addresses under Secrets: the list, the list with the form for a new one, and one secret. */
export function AdminSecretRoutes({ route, currentPath, onNavigate }: Props) {
  if (route === LIST) return <SecretsPage currentPath={currentPath} onNavigate={onNavigate} />;
  if (route === `${LIST}/new`) {
    const asked = new URLSearchParams(currentPath.split("?")[1]);
    return <SecretsPage currentPath={LIST} onNavigate={onNavigate} adding={{ name: asked.get("name") ?? "", kind: asked.get("kind") === "totp" ? "totp" : "value" }} />;
  }
  const [, name] = ONE.exec(route) ?? [];
  if (!name) return null;
  return <SecretPage key={name} name={decodeURIComponent(name)} onNavigate={onNavigate} />;
}

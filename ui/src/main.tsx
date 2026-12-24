import { StrictMode, Suspense, lazy } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";
import "./stores/theme"; // Apply system theme before first paint
import { App } from "./App";
import { installBuildWatch } from "./lib/buildWatch";

async function enableMocking() {
  if (import.meta.env.DEV && import.meta.env.VITE_MSW === "true") {
    const { worker } = await import("./mocks/browser");
    return worker.start({
      onUnhandledFrame: "bypass",
      serviceWorker: { url: "/mockServiceWorker.js" },
    });
  }
}

// Every answer names the build that served it; the page moves to a new one
// (#2727).
installBuildWatch();

// The component gallery (#3267) is a development page: the build drops this
// branch and everything it imports.
const Gallery =
  import.meta.env.DEV && window.location.pathname.startsWith("/portal/gallery")
    ? lazy(() => import("./gallery/Gallery").then((m) => ({ default: m.Gallery })))
    : null;

function render() {
  createRoot(document.getElementById("root")!).render(
    <StrictMode>
      {Gallery ? (
        <Suspense>
          <Gallery />
        </Suspense>
      ) : (
        <App />
      )}
    </StrictMode>,
  );
}

enableMocking().then(render, render);

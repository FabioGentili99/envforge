import { useEffect, useState } from "react";
import EnvList from "./components/EnvList";
import EnvPage from "./components/EnvPage";

// Hash routing (#/env/<name>): the server needs no knowledge of client routes.
function useRoute(): string {
  const [hash, setHash] = useState(window.location.hash);
  useEffect(() => {
    const on = () => setHash(window.location.hash);
    window.addEventListener("hashchange", on);
    return () => window.removeEventListener("hashchange", on);
  }, []);
  return hash.replace(/^#/, "") || "/";
}

export default function App() {
  const route = useRoute();
  const env = route.startsWith("/env/") ? decodeURIComponent(route.slice(5)) : null;
  return (
    <div className="app">
      <header className="topbar">
        <a href="#/" className="brand">
          <span className="logo" aria-hidden>≡</span> envforge
        </a>
        {env && (
          <nav className="crumbs">
            <a href="#/">environments</a> <span>/</span> <strong>{env}</strong>
          </nav>
        )}
        <span className="spacer" />
        <span className="hint">read-only view · changes go through the CLI</span>
      </header>
      <main>{env ? <EnvPage env={env} /> : <EnvList />}</main>
    </div>
  );
}

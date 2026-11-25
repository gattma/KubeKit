import {
  createContext,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import {
  sessionExpiredEvent,
  accessChangedEvent,
  advanceAuthEpoch,
  setAccessVersion,
} from "./authFetch";
import { ThemeToggle } from "./Theme";

type Session = {
  username: string;
  expiresAt: string;
  provider: "local" | "openshift";
  canDecrypt: boolean;
  accessVersion: string;
};
const AuthContext = createContext<{
  username: string;
  canDecrypt: boolean;
  logout: () => void;
} | null>(null);
export function useAuth() {
  const auth = useContext(AuthContext);
  if (!auth) throw new Error("Authentication context missing");
  return auth;
}
async function sessionResponse(response: Response): Promise<Session> {
  const data = (await response.json()) as Session;
  if (
    !data.username ||
    !["local", "openshift"].includes(data.provider) ||
    typeof data.canDecrypt !== "boolean" ||
    !data.accessVersion ||
    !Number.isFinite(Date.parse(data.expiresAt)) ||
    Date.parse(data.expiresAt) <= Date.now()
  )
    throw new Error("Ungültige Sitzungsantwort.");
  return data;
}
export function AuthGate({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<Session | null>(null);
  const [loading, setLoading] = useState(true);
  const [checkingError, setCheckingError] = useState("");
  const [error, setError] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const [retry, setRetry] = useState(0);
  const operation = useRef(0);
  const sessionRef = useRef<Session | null>(null);
  const [openShiftEnabled, setOpenShiftEnabled] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    void fetch("/api/auth/providers", {
      signal: controller.signal,
      cache: "no-store",
    })
      .then(async (r) => {
        if (r.ok) setOpenShiftEnabled((await r.json()).openshift === true);
      })
      .catch(() => {
        // Local login remains available if discovery fails.
      });
    if (new URLSearchParams(window.location.search).has("authError")) {
      setError("OpenShift-Anmeldung fehlgeschlagen oder Zugriff nicht freigegeben.");
      window.history.replaceState(
        null, "", window.location.pathname + window.location.hash,
      );
    }
    return () => controller.abort();
  }, []);
  useEffect(() => {
    const controller = new AbortController();
    const token = ++operation.current;
    setLoading(true);
    setCheckingError("");
    void (async () => {
      try {
        const response = await fetch("/api/auth/session", {
          signal: controller.signal,
          cache: "no-store",
          credentials: "same-origin",
        });
        if (response.status === 401) {
          if (operation.current === token) {
            setSession(null);
            sessionRef.current = null;
          }
          return;
        }
        if (!response.ok)
          throw new Error("Sitzung konnte nicht geprüft werden.");
        const data = await sessionResponse(response);
        if (operation.current === token) {
          setAccessVersion(data.accessVersion);
          sessionRef.current = data;
          setSession(data);
        }
      } catch (e) {
        if (!controller.signal.aborted && operation.current === token)
          setCheckingError(
            e instanceof Error ? e.message : "Server nicht erreichbar.",
          );
      } finally {
        if (!controller.signal.aborted && operation.current === token)
          setLoading(false);
      }
    })();
    return () => {
      controller.abort();
      operation.current++;
    };
  }, [retry]);
  useEffect(() => {
    const expire = () => {
      sessionRef.current = null;
      operation.current++;
      advanceAuthEpoch();
      setSession(null);
      setPassword("");
      setError("Die Sitzung ist abgelaufen. Bitte erneut anmelden.");
    };
    window.addEventListener(sessionExpiredEvent, expire);
    return () => window.removeEventListener(sessionExpiredEvent, expire);
  }, []);
  useEffect(() => {
    if (!session) return;
    const expire = () => {
      if (Date.now() >= Date.parse(session.expiresAt)) {
        operation.current++;
        advanceAuthEpoch();
        setSession(null);
        setPassword("");
        setError("Die Sitzung ist abgelaufen. Bitte erneut anmelden.");
      }
    };
    const timer = window.setTimeout(
      expire,
      Math.max(0, Date.parse(session.expiresAt) - Date.now()),
    );
    document.addEventListener("visibilitychange", expire);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", expire);
    };
  }, [session]);
  useEffect(() => {
    const recheck = () => {
      operation.current++;
      advanceAuthEpoch();
      sessionRef.current = null;
      setSession(null);
      setLoading(true);
      setRetry((v) => v + 1);
    };
    window.addEventListener(accessChangedEvent, recheck);
    return () => window.removeEventListener(accessChangedEvent, recheck);
  }, []);
  useEffect(() => {
    if (session?.provider !== "openshift") return;
    const controller = new AbortController();
    let checking = false;
    const check = async () => {
      if (checking) return;
      checking = true;
      const token = operation.current;
      try {
        const response = await fetch("/api/auth/session", {
          signal: controller.signal,
          cache: "no-store",
          credentials: "same-origin",
        });
        if (!response.ok)
          throw new Error("Sitzung konnte nicht geprüft werden.");
        const next = await sessionResponse(response);
        if (
          !controller.signal.aborted &&
          operation.current === token &&
          next.accessVersion !== sessionRef.current?.accessVersion
        )
          window.dispatchEvent(new Event(accessChangedEvent));
      } catch {
        if (!controller.signal.aborted && operation.current === token)
          window.dispatchEvent(new Event(accessChangedEvent));
      } finally {
        checking = false;
      }
    };
    const timer = window.setInterval(() => void check(), 30000);
    const visible = () => {
      if (document.visibilityState === "visible") void check();
    };
    document.addEventListener("visibilitychange", visible);
    return () => {
      controller.abort();
      clearInterval(timer);
      document.removeEventListener("visibilitychange", visible);
    };
  }, [session?.provider]);
  async function login(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setCheckingError("");
    setError("");
    const token = ++operation.current;
    try {
      const response = await fetch("/api/auth/login", {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ username, password }),
      });
      if (response.status === 401)
        throw new Error("Benutzername oder Passwort ist falsch.");
      if (response.status === 429)
        throw new Error(
          `Zu viele Anmeldeversuche. Bitte in ${Number(response.headers.get("Retry-After")) || 60} Sekunden erneut versuchen.`,
        );
      if (!response.ok)
        throw new Error("Anmeldung fehlgeschlagen. Bitte erneut versuchen.");
      const data = await sessionResponse(response);
      if (operation.current === token) {
        advanceAuthEpoch();
        setAccessVersion(data.accessVersion);
        sessionRef.current = data;
        setSession(data);
      }
    } catch (e) {
      if (operation.current === token)
        setError(
          e instanceof TypeError
            ? "Server nicht erreichbar. Bitte die Verbindung prüfen."
            : e instanceof Error
              ? e.message
              : "Anmeldung fehlgeschlagen.",
        );
    } finally {
      setPassword("");
      setBusy(false);
    }
  }
  async function logout() {
    operation.current++;
    advanceAuthEpoch();
    setLoggingOut(true);
    setError("");
    try {
      const response = await fetch("/api/auth/logout", {
        method: "POST",
        credentials: "same-origin",
      });
      if (!response.ok && response.status !== 401)
        throw new Error("logout failed");
      setSession(null);
      setPassword("");
    } catch {
      setError(
        "Abmelden ist fehlgeschlagen und konnte nicht bestätigt werden. Bitte erneut versuchen.",
      );
    } finally {
      setLoggingOut(false);
    }
  }
  if (loading || loggingOut)
    return (
      <main className="auth-page">
        <p role="status">
          {loggingOut ? "Abmelden …" : "Sitzung wird geprüft …"}
        </p>
      </main>
    );
  if (session && !checkingError)
    return (
      <AuthContext.Provider
        key={session.accessVersion}
        value={{
          username: session.username,
          canDecrypt: session.canDecrypt,
          logout: () => void logout(),
        }}
      >
        {error && (
          <p className="error auth-session-error" role="alert">
            {error}
          </p>
        )}
        {children}
      </AuthContext.Provider>
    );
  return (
    <main className="auth-page">
      <div className="auth-heading">
        <div className="brand">
          <img src="/kubekit.svg" width="40" height="40" alt="" />
          <span>KubeKit</span>
        </div>
        <ThemeToggle />
      </div>
      <h1>Anmelden</h1>
      <p className="muted">Mit dem Administrator-Zugang anmelden.</p>
      {openShiftEnabled && (
        <p>
          <button
            type="button"
            className="secondary"
            disabled={busy}
            onClick={() => window.location.assign("/api/auth/openshift/start")}
          >
            Mit OpenShift anmelden
          </button>
        </p>
      )}
      {checkingError ? (
        <>
          <p className="error" role="alert">
            {checkingError}
          </p>
          <button className="secondary" onClick={() => setRetry((v) => v + 1)}>
            Erneut versuchen
          </button>
        </>
      ) : null}
      <form onSubmit={(e) => void login(e)}>
        <label>
          Benutzername
          <input
            name="username"
            autoComplete="username"
            required
            maxLength={128}
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            disabled={busy}
          />
        </label>
        <label>
          Passwort
          <input
            name="password"
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            disabled={busy}
          />
        </label>
        <button className="primary" disabled={busy}>
          {busy ? "Anmeldung läuft …" : "Anmelden"}
        </button>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
      </form>
    </main>
  );
}

import {
  createContext,
  useContext,
  useEffect,
  useLayoutEffect,
  useState,
  type ReactNode,
} from "react";

type Theme = "light" | "dark";
const storageKey = "kubekit-theme";
const darkMode = "(prefers-color-scheme: dark)";
const ThemeContext = createContext<{ theme: Theme; toggle: () => void } | null>(null);

function storedTheme(): Theme | null {
  try {
    const value = localStorage.getItem(storageKey);
    return value === "light" || value === "dark" ? value : null;
  } catch {
    return null;
  }
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [preference, setPreference] = useState(storedTheme);
  const [systemDark, setSystemDark] = useState(() => matchMedia(darkMode).matches);
  const theme = preference ?? (systemDark ? "dark" : "light");

  useEffect(() => {
    const query = matchMedia(darkMode);
    const updateSystemTheme = () => setSystemDark(query.matches);
    query.addEventListener("change", updateSystemTheme);
    updateSystemTheme();
    return () => query.removeEventListener("change", updateSystemTheme);
  }, []);

  useLayoutEffect(() => {
    const root = document.documentElement;
    root.dataset.theme = theme;
    const chromeColor = getComputedStyle(root).getPropertyValue("--browser-theme").trim();
    document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')?.setAttribute("content", chromeColor);
  }, [theme]);

  function toggle() {
    const next = theme === "dark" ? "light" : "dark";
    setPreference(next);
    try {
      localStorage.setItem(storageKey, next);
    } catch {
      // The selected theme still applies if this browser blocks storage.
    }
  }

  return (
    <ThemeContext.Provider value={{ theme, toggle }}>{children}</ThemeContext.Provider>
  );
}

export function useTheme() {
  const value = useContext(ThemeContext);
  if (!value) throw new Error("Theme context missing");
  return value;
}

export function ThemeToggle() {
  const { theme, toggle } = useTheme();
  return (
    <button type="button" className="secondary theme-toggle" onClick={toggle}>
      {theme === "dark" ? "Helles Theme" : "Dunkles Theme"}
    </button>
  );
}

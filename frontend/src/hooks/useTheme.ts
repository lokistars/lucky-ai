import { useCallback, useSyncExternalStore } from "react";

export type ThemePreference = "light" | "dark";
export type ResolvedTheme = "light" | "dark";

type ThemeState = {
  preference: ThemePreference;
  theme: ResolvedTheme;
};

const STORAGE_KEY = "lucky-ai-theme";

const listeners = new Set<() => void>();
let state: ThemeState | null = null;

function emit(): void {
  for (const cb of listeners) cb();
}

function readStoredPreference(): ThemePreference {
  try {
    const value = localStorage.getItem(STORAGE_KEY);
    if (value === "dark") return "dark";
  } catch {}
  return "light";
}

function applyDomTheme(theme: ResolvedTheme): void {
  document.documentElement.classList.toggle("dark", theme === "dark");
}

function ensureState(): ThemeState {
  if (state) return state;
  const preference = readStoredPreference();
  applyDomTheme(preference);
  state = { preference, theme: preference };
  return state;
}

function setState(preference: ThemePreference, persist: boolean): void {
  applyDomTheme(preference);
  if (persist) {
    try {
      localStorage.setItem(STORAGE_KEY, preference);
    } catch {}
  }
  state = { preference, theme: preference };
  emit();
}

function subscribe(cb: () => void): () => void {
  listeners.add(cb);
  ensureState();
  return () => {
    listeners.delete(cb);
  };
}

function getSnapshot(): ThemeState {
  return ensureState();
}

export function useTheme() {
  const snapshot = useSyncExternalStore(subscribe, getSnapshot, getSnapshot);

  const setThemePreference = useCallback((nextPreference: ThemePreference) => {
    const current = ensureState();
    if (current.preference === nextPreference) return;
    setState(nextPreference, true);
  }, []);

  const toggleTheme = useCallback(() => {
    const current = ensureState();
    setThemePreference(current.preference === "dark" ? "light" : "dark");
  }, [setThemePreference]);

  return {
    theme: snapshot.theme,
    preference: snapshot.preference,
    setThemePreference,
    toggleTheme,
    isDark: snapshot.theme === "dark",
  };
}

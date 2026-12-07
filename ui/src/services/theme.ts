import { readonly, ref, type Ref } from "vue";

export type ThemeMode = "system" | "light" | "dark";

const STORAGE_KEY = "shelley-theme";

export function getStoredTheme(): ThemeMode {
  if (typeof localStorage === "undefined") return "system";
  const stored = localStorage.getItem(STORAGE_KEY);
  if (stored === "light" || stored === "dark" || stored === "system") {
    return stored;
  }
  return "system";
}

export function setStoredTheme(theme: ThemeMode): void {
  if (typeof localStorage === "undefined") return;
  localStorage.setItem(STORAGE_KEY, theme);
}

export function getSystemPrefersDark(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") return false;
  return window.matchMedia("(prefers-color-scheme: dark)").matches;
}

export function isDarkModeActive(): boolean {
  const theme = getStoredTheme();
  return theme === "dark" || (theme === "system" && getSystemPrefersDark());
}

const darkMode = ref<boolean>(isDarkModeActive());
const readonlyDarkMode: Readonly<Ref<boolean>> = readonly(darkMode);

export function useDarkMode(): Readonly<Ref<boolean>> {
  return readonlyDarkMode;
}

export function applyTheme(theme: ThemeMode): void {
  const isDark = theme === "dark" || (theme === "system" && getSystemPrefersDark());
  if (typeof document !== "undefined") {
    document.documentElement.classList.toggle("dark", isDark);
  }
  darkMode.value = isDark;
}

let mediaListenerAttached = false;

// Initialize theme on load
export function initializeTheme(): void {
  const theme = getStoredTheme();
  applyTheme(theme);

  // Listen for system preference changes
  if (
    !mediaListenerAttached &&
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function"
  ) {
    mediaListenerAttached = true;
    window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => {
      const currentTheme = getStoredTheme();
      if (currentTheme === "system") {
        applyTheme("system");
      }
    });
  }
}

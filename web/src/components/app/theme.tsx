import { useLayoutEffect, useState } from "react";
import { useMediaQuery } from "@/hooks/use-media-query";
import { Choice } from "./choice";

export type Theme = "system" | "light" | "dark";
export type ThemeProps = { theme: Theme; onTheme: (theme: Theme) => void };

const themes = [
  { name: "System", value: "system" },
  { name: "Light", value: "light" },
  { name: "Dark", value: "dark" },
] as const;
const key = "redpact.theme";

function savedTheme(): Theme {
  try {
    const saved = localStorage.getItem(key);
    if (saved === "light" || saved === "dark") {
      return saved;
    }
  } catch {
    // Browser storage can be unavailable in private sessions.
  }
  return "system";
}

function saveTheme(theme: Theme) {
  try {
    if (theme === "system") {
      localStorage.removeItem(key);
    } else {
      localStorage.setItem(key, theme);
    }
  } catch {
    // Keep the theme for this session even when storage is disabled.
  }
}

// useTheme puts the chosen theme on the page. Without keep, as in a story, it
// starts from the theme the page already shows and saves nothing.
export function useTheme(keep: boolean) {
  const [theme, setTheme] = useState<Theme>(() => {
    if (keep) {
      return savedTheme();
    }
    return document.documentElement.classList.contains("dark") ? "dark" : "light";
  });
  const systemDark = useMediaQuery("(prefers-color-scheme: dark)");
  const dark = theme === "system" ? systemDark : theme === "dark";
  useLayoutEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
  }, [dark]);
  function onTheme(value: Theme) {
    setTheme(value);
    if (keep) {
      saveTheme(value);
    }
  }
  return { theme, dark, onTheme };
}

export function ThemeChoice({ theme, onTheme }: ThemeProps) {
  return <Choice label="Theme" options={themes} value={theme} onValue={onTheme} />;
}

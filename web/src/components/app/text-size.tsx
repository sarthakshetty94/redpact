import { useState } from "react";
import { Choice } from "./choice";

// Sizes scale the root font, which every rem in the page follows.
const sizes = [
  { name: "Small", value: "14px" },
  { name: "Default", value: "" },
  { name: "Large", value: "17px" },
] as const;
const key = "redpact.textSize";

export function savedTextSize() {
  try {
    return localStorage.getItem(key) ?? "";
  } catch {
    // Browser storage can be unavailable in private sessions.
    return "";
  }
}

export function applyTextSize(px: string) {
  document.documentElement.style.fontSize = px;
}

export function TextSize() {
  const [current, setCurrent] = useState(() => document.documentElement.style.fontSize || savedTextSize());
  function pick(px: string) {
    applyTextSize(px);
    setCurrent(px);
    try {
      if (px) {
        localStorage.setItem(key, px);
      } else {
        localStorage.removeItem(key);
      }
    } catch {
      // Keep the size for this session even when storage is disabled.
    }
  }
  return <Choice label="Text size" options={sizes} value={current} onValue={pick} />;
}

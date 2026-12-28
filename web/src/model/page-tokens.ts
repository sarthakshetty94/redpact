/**
 * pageTokens maps the colours a page an agent writes can use, as `--rp-<key>`,
 * to the app's own tokens. page-theme.css holds their values for the pages the
 * runtime serves; theme.test.ts keeps the two alike.
 */
export const pageTokens = {
  bg: "background",
  fg: "foreground",
  line: "border",
  muted: "muted-foreground",
  accent: "primary",
  soft: "muted",
  add: "success",
  del: "destructive",
  "del-bg": "danger-surface",
  warn: "destructive",
  "warn-bg": "danger-surface",
};

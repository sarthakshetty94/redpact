import replays from "./notify.js";

// Drawn small and shown at twice the size, so its text stays readable when the
// diff puts two versions side by side.
const width = 380;
const height = 270;
const counts = Array.from({ length: 10 }, (_, i) => i + 1);
const x = (families: number) => 56 + ((families - 1) / 9) * (width - 56 - 94);
const y = (ms: number) => height - 56 - (ms / 160) * (height - 56 - 84);
const median = (list: number[]) => list.toSorted((a, b) => a - b)[Math.ceil(list.length / 2) - 1];
const text = (at: number, top: number, words: string | number, rest = "") =>
  `<text x="${at.toFixed(1)}" y="${top.toFixed(1)}" ${rest}>${words}</text>`;
const strong = 'fill="#282a30" font-weight="600" ';
const end = 'text-anchor="end"';

// A benchmark picture for the demo's diff, from the same replays as the vacancy
// report. It stands in for a committed .webp: Redpact shows an .svg as text,
// and drawing it here keeps bitmaps out of the repository.
export function latencyPlot(batched: boolean) {
  const colour = batched ? "#5b67ce" : "#8b8c90";
  const runs = counts.map((families) => replays(families, batched));
  const line = runs.map((totals, i) => `${x(i + 1).toFixed(1)} ${y(median(totals)).toFixed(1)}`).join("L");
  // Each version's reading has a row of its own, so an overlay shows both.
  const reading = `8 families: ${Math.round(median(runs[7]))} ms`;
  const svg = [
    `<svg xmlns="http://www.w3.org/2000/svg" width="${width * 2}" height="${height * 2}" viewBox="0 0 ${width} ${height}" font-family="Inter, system-ui, sans-serif" font-size="13" fill="#676670">`,
    '<rect width="100%" height="100%" fill="#fff"/>',
    text(20, 28, "Seat notice latency", strong + 'font-size="16"'),
    text(20, 50, "median of 24 replays"),
    text(width - 20, batched ? 50 : 28, reading, strong + end),
    ...[0, 40, 80, 120, 160].map(
      (ms) => `<path d="M${x(1)} ${y(ms)}H${x(10)}" stroke="#e9e8ea"/>` + text(x(1) - 12, y(ms) + 4, ms || "0 ms", end),
    ),
    ...counts.map((families) => text(x(families), height - 34, families, 'text-anchor="middle"')),
    text(x(10), height - 12, "families notified", end),
    `<g fill="${colour}" fill-opacity=".25">`,
    ...runs.flatMap((totals, i) => totals.map((ms) => `<circle cx="${x(i + 1).toFixed(1)}" cy="${y(ms).toFixed(1)}" r="2.5"/>`)),
    `</g><path d="M${line}" fill="none" stroke="${colour}" stroke-width="2" stroke-linejoin="round"/>`,
    `<circle cx="${x(8)}" cy="${y(median(runs[7]))}" r="4.5" fill="${colour}" stroke="#fff" stroke-width="2"/>`,
    text(x(10) + 12, y(median(runs[9])) + 4, batched ? "This branch" : "main", strong),
    "</svg>",
  ].join("");
  return { blob: "data:image/svg+xml," + encodeURIComponent(svg), size: svg.length };
}

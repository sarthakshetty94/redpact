// oxlint-disable no-unused-vars -- each report uses its own part of this file.
// Drawing helpers the demo's reports share. sample-reports.ts puts them at the
// top of each report's own script, so a report stays one file.
const sum = (list) => list.reduce((total, value) => total + value, 0);
const mean = (list) => sum(list) / list.length;
// The value at or above a share q of the list: 0.95 gives p95.
const quantile = (list, q) => list.toSorted((a, b) => a - b)[Math.ceil(q * list.length) - 1];
const scale = (max, from, to) => (value) => from + (value / max) * (to - from);

const attrs = (values) =>
  Object.entries(values)
    .map(([name, value]) => ` ${name}="${typeof value === "number" ? +value.toFixed(1) : value}"`)
    .join("");
const line = (x1, y1, x2, y2, kind = "grid") => `<line${attrs({ x1, y1, x2, y2, class: kind })}/>`;
const bar = (x1, x2, y, height, kind) =>
  `<rect${attrs({ x: x1, y: y - height / 2, width: Math.max(3, x2 - x1), height, rx: Math.min(2, height / 2), class: kind })}/>`;
const dot = (cx, cy, r, kind) => `<circle${attrs({ cx, cy, r, class: kind })}/>`;
const path = (points, kind) =>
  `<path${attrs({ d: "M" + points.map(([x, y]) => x.toFixed(1) + " " + y.toFixed(1)).join("L"), class: kind })}/>`;
// y is the middle of the words; anchor is start, middle or end.
const text = (x, y, words, kind = "", anchor = "start") =>
  `<text${attrs({ x, y: y + 4, class: kind, "text-anchor": anchor })}>${words}</text>`;

const wide = (width) => width >= 520;

// Draws a figure at the pane's real pixel size and again when the pane changes,
// so its words never scale. describe says what it shows now, for a reader who
// cannot see it. Returns the redraw for a control to call.
function figure(name, height, describe, paint) {
  const box = document.querySelector(`[data-figure="${name}"]`);
  const redraw = () => {
    const width = box.clientWidth;
    if (width) {
      const tall = typeof height === "function" ? height(width) : height;
      box.innerHTML = `<svg aria-hidden="true" width="${width}" height="${tall}">${paint(width, tall)}</svg>`;
      box.setAttribute("aria-label", describe());
    }
  };
  box.setAttribute("role", "img");
  const onResize = new ResizeObserver(redraw);
  onResize.observe(box);
  return redraw;
}

// Fills every place that states a computed value. The HTML already holds the
// starting values, so the report still reads when its script cannot run.
function state(values) {
  for (const [name, value] of Object.entries(values)) {
    for (const place of document.querySelectorAll(`[data-value="${name}"]`)) {
      place.textContent = value;
    }
  }
}

// Ties a range input to a redraw.
function control(name, change) {
  const input = document.querySelector(`[data-control="${name}"]`);
  input.addEventListener("input", () => change(Number(input.value)));
  return input;
}

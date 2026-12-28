import cache from "./sample-reports/cache.html?raw";
import forecast from "./sample-reports/forecast.html?raw";
import kit from "./sample-reports/kit.js?raw";
import notify from "./sample-reports/notify.js?raw";
import signup from "./sample-reports/signup.html?raw";
import vacancy from "./sample-reports/vacancy.html?raw";

// The demo's work reports, written the way the report guide asks agents to:
// one self-contained HTML fragment in the app's own colours. The figures are
// drawn from data by each report's own script.
const style = `<style>
.r{--ink:color-mix(in srgb,var(--rp-fg) 46%,var(--rp-bg));display:grid;gap:28px}
.r>*{min-width:0}
.r p,.r figure{margin:0}
.r [data-value]{white-space:nowrap}
.r h2{margin:0 0 6px;font-size:17px;text-wrap:balance}
.r figcaption,.r .note{color:var(--rp-muted);font-size:13px;line-height:1.5}
.r figcaption{margin-top:12px}
.r code{font-size:.88em}
.r svg{display:block;overflow:visible;fill:none;stroke-linecap:round;stroke-linejoin:round}
.r text{fill:var(--rp-muted);font:12px var(--rp-sans);font-variant-numeric:tabular-nums;white-space:pre}
.r .strong{fill:var(--rp-fg);font-weight:600}
.r .halo{paint-order:stroke;stroke:var(--rp-bg);stroke-width:4px}
.r .good{fill:var(--rp-add)}
.r .bad{fill:var(--rp-del)}
.r :is(rect,circle).ink{fill:var(--ink)}
.r :is(rect,circle).accent{fill:var(--rp-accent)}
.r .pale{opacity:.42}
.r .point{opacity:.8}
.r .ring{stroke:var(--rp-bg);stroke-width:2}
.r .hollow{stroke:var(--rp-accent);stroke-width:1.5}
.r .picked{stroke:var(--rp-fg);stroke-width:1.5}
.r .curve{stroke-width:2}
.r .curve.ink{stroke:var(--ink)}
.r .curve.accent{stroke:var(--rp-accent)}
.r .grid{stroke:var(--rp-line)}
.r :is(.mark,.cut){stroke:var(--rp-muted);stroke-dasharray:4 4}
.r .cursor{stroke:var(--ink)}
.r .gap{stroke:var(--rp-accent)}
.r .hand.accent{stroke:var(--rp-accent)}
.r .hand.ink{stroke:var(--ink)}
.r .curve.real{stroke:var(--rp-fg);stroke-width:1.5}
.r .spread{opacity:.14}
.r .spread.ink{fill:var(--ink)}
.r .spread.accent{fill:var(--rp-accent)}
.r .less{fill-opacity:.18;stroke:var(--rp-accent);stroke-width:1.5}
.r .truth{stroke:var(--rp-fg);stroke-width:1.5}
.r .band{fill:color-mix(in srgb,var(--rp-fg) 9%,transparent)}
.r .track{stroke:var(--rp-line);stroke-width:10;stroke-linecap:butt}
.r .control{display:flex;align-items:center;gap:12px;min-height:44px;margin-top:8px;font-size:14px}
.r .control input{flex:1;min-width:0;max-width:260px;height:44px;margin:0;accent-color:var(--rp-accent);cursor:pointer}
.r .control output{min-width:4ch;font-weight:600;font-variant-numeric:tabular-nums}
.r figure:not(:has(svg)){height:0;margin-top:-28px;overflow:hidden}
</style>`;

const page = (body: string) => style + body.replace("/* kit */", () => kit);
export const vacancyReport = page(vacancy.replace("/* notify */", () => notify.replace("export default replays;", "")));
export const signupReport = page(signup);
export const forecastReport = page(forecast);
export const cacheReport = page(cache);

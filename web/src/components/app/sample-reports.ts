import { statusPage } from "./review-examples";

// The demo's work reports, written the way the report guide asks agents to:
// one self-contained HTML fragment in the app's own colours.
const style = `<style>
.r{display:grid;gap:28px}
.r p{margin:0}
.r h2{margin:0 0 6px}
.r .pair{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px}
.r figure{margin:0;min-width:0}
.r figcaption,.r .note{color:var(--rp-muted);font-size:13px;line-height:1.5}
.r figcaption{margin-top:8px}
.r figcaption b{color:var(--rp-fg);font-weight:600}
.r img{display:block;width:100%;height:auto;border:1px solid var(--rp-line);border-radius:12px}
.r ol{list-style:none;margin:12px 0 0;padding:0;display:grid;gap:12px}
.r .flow{grid-template-columns:repeat(3,minmax(0,1fr))}
.r li{min-width:0;padding:12px 14px;border-radius:10px;background:var(--rp-soft);font-size:14px;line-height:1.5}
.r li b{display:block;font-weight:600}
.r li span{color:var(--rp-muted)}
.r .add{background:var(--rp-add-bg)}
.r .del{background:var(--rp-del-bg)}
.r .add b{color:var(--rp-add)}
.r .del b{color:var(--rp-del)}
@media(max-width:440px){.r .flow,.r .tries{grid-template-columns:minmax(0,1fr)}}
</style>`;

export const vacancyReport = `${style}<section class="r" lang="en">
<p>Families on a waitlist could not see how long they had left, so they phoned the daycare to ask. The status page now shows their place in line, and a notice goes out as soon as a seat opens.</p>
<div class="pair">
<figure><img src="${statusPage.before}" width="720" height="780" alt="Status page that only says the family is on the waitlist"><figcaption><b>Before</b> · no place given</figcaption></figure>
<figure><img src="${statusPage.after}" width="720" height="780" alt="Status page that says the family is 2nd in line"><figcaption><b>After</b> · 2nd in line</figcaption></figure>
</div>
<div>
<h2>One open seat reaches the family at the front</h2>
<p>Three families are waiting and the daycare opens one seat.</p>
<ol class="flow">
<li><b>1. Seat opens</b><span>The first family leaves the line.</span></li>
<li class="add"><b>2. Notice sent</b><span>Only that family hears about it.</span></li>
<li><b>3. Counts refresh</b><span>The cached seat count is dropped, so the page is right on the next read.</span></li>
</ol>
</div>
<p class="note">Notices are written in Korean for every family for now.</p>
</section>`;

export const signupReport = `${style}<section class="r" lang="en">
<p>When a signup was slow to answer, the old client sent it again and the family took two places in line. The second signup is now ignored.</p>
<div class="pair tries">
<div><h2>Before</h2><ol>
<li><b>First signup</b><span>Family 7 joins the line.</span></li>
<li class="del"><b>✕ Retry</b><span>Family 7 joins again.</span></li>
</ol></div>
<div><h2>After</h2><ol>
<li><b>First signup</b><span>Family 7 joins the line.</span></li>
<li class="add"><b>✓ Retry</b><span>Ignored. Family 7 keeps its place.</span></li>
</ol></div>
</div>
<div>
<h2>One MySQL test still fails</h2>
<p>After a retry it expects one signup and finds none. The new migration, which clears the old client’s placeholder rows, is the first place to look.</p>
</div>
</section>`;

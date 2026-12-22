const API = "/api/v1/public/dashboard";
let selectedRange = "24h";
const number = value => new Intl.NumberFormat().format(Number(value || 0));
const safe = value => String(value ?? "").replace(/[&<>"']/g, ch => ({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[ch]));
async function get(path) {
  const response = await fetch(path, {headers: {"Accept":"application/json"}});
  if (!response.ok) throw new Error("HTTP " + response.status);
  return response.json();
}
function setText(id, value) { document.getElementById(id).textContent = value; }
function renderTimeseries(items) {
  const root = document.getElementById("timeseries");
  if (!items.length) { root.innerHTML = '<div class="empty">No measurements in this period.</div>'; return; }
  const width = 900, height = 205, pad = 12;
  const max = Math.max(1, ...items.map(x => Number(x.results)));
  const points = items.map((x, i) => {
    const px = pad + i * (width - 2 * pad) / Math.max(1, items.length - 1);
    const py = height - pad - Number(x.results) / max * (height - 2 * pad);
    return [px, py];
  });
  const anomaly = items.map((x, i) => {
    const px = pad + i * (width - 2 * pad) / Math.max(1, items.length - 1);
    const py = height - pad - Number(x.anomalies) / max * (height - 2 * pad);
    return [px, py];
  });
  const line = list => list.map(p => p.join(",")).join(" ");
  const grid = [0.25,0.5,0.75,1].map(v => {
    const y = height - pad - v * (height - 2 * pad);
    return '<line x1="0" y1="'+y+'" x2="'+width+'" y2="'+y+'" stroke="#24354c" stroke-dasharray="4 7"/>';
  }).join("");
  root.innerHTML = '<svg viewBox="0 0 '+width+' '+height+'" preserveAspectRatio="none" aria-hidden="true">'+grid+
    '<polyline fill="none" stroke="#61a9ff" stroke-width="3" stroke-linecap="round" stroke-linejoin="round" points="'+line(points)+'"/>'+
    '<polyline fill="none" stroke="#f07878" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" points="'+line(anomaly)+'"/></svg>'+
    '<div class="chart-labels"><span>'+safe(new Date(items[0].time).toLocaleString())+'</span><span>'+safe(new Date(items[items.length-1].time).toLocaleString())+'</span></div>';
}
function renderVerdicts(items) {
  const root = document.getElementById("verdicts");
  if (!items.length) { root.innerHTML = '<div class="empty">No classified results in this period.</div>'; return; }
  const max = Math.max(1, ...items.map(x => Number(x.count)));
  root.innerHTML = items.map(x => '<div class="bar-row"><span class="bar-label" title="'+safe(x.verdict)+'">'+safe(x.verdict)+'</span><div class="bar-track"><div class="bar-fill" style="width:'+Math.max(1,Number(x.count)/max*100)+'%"></div></div><span class="bar-value">'+number(x.count)+'</span></div>').join("");
}
function renderProviders(items) {
  const root = document.getElementById("providers");
  if (!items.length) { root.innerHTML = '<div class="empty">No provider groups meet the publication threshold.</div>'; return; }
  root.innerHTML = items.map(x => '<div class="provider-row"><span>'+safe(x.provider)+'</span><strong>'+number(x.scans)+'</strong></div>').join("");
}
function renderComparison(items) {
  const root = document.getElementById("comparison");
  if (!items.length) { root.innerHTML = '<div class="empty">Not enough independent vantage points for a public comparison yet.</div>'; return; }
  root.innerHTML = items.map(x => '<div class="comparison-row"><div class="comparison-main"><strong>'+safe(x.provider)+'</strong><span>'+safe(x.verdict)+'</span></div><div class="comparison-bar"><div class="comparison-fill" style="width:'+Math.max(0,Math.min(100,Number(x.share_percent)))+'%"></div></div><div class="comparison-meta"><span>'+number(x.measurements)+' measurements</span><span>'+number(x.agents)+' agents</span><strong>'+Number(x.share_percent).toFixed(1)+'%</strong></div></div>').join("");
}
async function refresh() {
  setText("series-note", selectedRange === "24h" ? "Last 24 hours" : selectedRange === "7d" ? "Last 7 days" : "Last 30 days");
  try {
    const [overview, series, verdicts, providers, comparison] = await Promise.all([
      get(API+"/overview"), get(API+"/timeseries?range="+selectedRange),
      get(API+"/verdicts?range="+selectedRange), get(API+"/providers?range="+selectedRange),
      get(API+"/comparison?range="+selectedRange)
    ]);
    setText("scans", number(overview.scans_total));
    setText("results", number(overview.results_total));
    setText("agents", number(overview.active_agents));
    setText("anomalies", number(overview.anomalies_24h));
    setText("updated", "UPDATED "+new Date(overview.updated_at).toLocaleTimeString());
    renderTimeseries(series.items || []);
    renderVerdicts(verdicts.items || []);
    renderProviders(providers.items || []);
    renderComparison(comparison.items || []);
  } catch (error) {
    document.getElementById("timeseries").innerHTML = '<div class="empty">Dashboard data is temporarily unavailable. Retry shortly.</div>';
    document.getElementById("comparison").innerHTML = '<div class="empty">Provider comparison is temporarily unavailable.</div>';
    console.error("dashboard refresh failed", error);
  }
}
document.querySelectorAll("[data-range]").forEach(button => button.addEventListener("click", () => {
  selectedRange = button.dataset.range;
  document.querySelectorAll("[data-range]").forEach(item => item.classList.toggle("active", item === button));
  refresh();
}));
refresh();
setInterval(refresh, 30000);

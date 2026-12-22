const API = "/api/v1/public/dashboard";
let selectedRange = "24h";

const messages = {
  en: {
    portal: "PUBLIC RESEARCH PORTAL", publicData: "PUBLIC DATA", loading: "Loading…",
    eyebrow: "DISTRIBUTED NETWORK MEASUREMENTS",
    headline: "Network observability<br><span>across independent vantage points.</span>",
    lead: "Aggregated measurements from the CheckRKNTools research network. A heuristic anomaly is an observation, not proof of intentional blocking.",
    timeRange: "Time range", analyticsFilters: "Analytics filters", dateFrom: "From", dateTo: "To", providerFilter: "Provider", allProviders: "All providers", bucketFilter: "Aggregation", bucket15m: "15 minutes", bucket1h: "1 hour", bucket6h: "6 hours", bucket1d: "1 day", applyFilters: "Apply filters", filterLimit: "Maximum selectable period: 366 days. Dates are interpreted in UTC.", overviewStats: "Overview statistics", totalScans: "Total scans",
    measurements: "Measurements", aggregateRegistered: "Aggregate count · registered agents",
    activeAgents: "Active agents", registeredAgents: "Registered agents",
    recentAnomalies: "Recent anomalies", last24Hours: "Last 24 hours",
    completedJobs: "Completed jobs", measurementVolume: "MEASUREMENT VOLUME",
    activityOverTime: "Activity over time", last24: "Last 24 hours", last7: "Last 7 days", last30: "Last 30 days", last90: "Last 90 days",
    measurementChart: "Measurement volume chart", loadingMeasurements: "Loading measurements…",
    anomalies: "Anomalies", timeseriesPrivacy: "Time buckets and verdict categories include measurements from registered agents.",
    anomalyAnalysis: "ANOMALY ANALYSIS", anomalyRateTrend: "Anomaly rate over time",
    derivedMetric: "Derived from measurements in each time bucket", anomalyRateChart: "Anomaly rate over time",
    loadingAnalytics: "Loading analytics…",
    anomalyRateNote: "Rate = non-OK verdicts divided by all measurements in the same time bucket. This is a heuristic signal, not proof of blocking.",
    classification: "CLASSIFICATION", verdictDistribution: "Verdict distribution",
    loadingVerdicts: "Loading verdicts…", networkContext: "NETWORK CONTEXT",
    providerActivity: "Provider activity", loadingProviders: "Loading providers…",
    providerPrivacy: "Provider groups include measurements from registered agents.",
    providerAnalysis: "PROVIDER ANALYSIS", providerOutcome: "Provider outcome breakdown",
    singleAgentIncluded: "Single-agent cohorts included",
    providerOutcomeDescription: "Verdict distribution across provider cohorts. Provider/verdict groups are shown when at least one registered agent contributes measurements.",
    loadingComparison: "Loading provider comparison…", researchNotVerdict: "Research data, not a blocking verdict.",
    disclaimer: "Results depend on measurement time, network path, resolver, endpoint behavior and probe methodology. Values marked as suspected are heuristic. Public views contain aggregate statistics and omit agent identities, target IP addresses and raw observations.",
    openSourceMeasurement: "Open-source network measurement", sourceCode: "Source code ↗",
    noMeasurements: "No measurements in this period.", noClassified: "No classified results in this period.",
    noProviderMeasurements: "No provider measurements in this period.", noComparison: "No provider comparison data in this period.",
    unavailable: "Dashboard data is temporarily unavailable. Retry shortly.",
    comparisonUnavailable: "Provider comparison is temporarily unavailable.",
    updated: "UPDATED", measurementsShort: "measurements", agentsShort: "agents",
    temporalPatterns: "TEMPORAL PATTERNS", activityHeatmap: "Activity by weekday and hour", heatmapTimezone: "UTC", lessActivity: "Less", moreActivity: "More", heatmapNote: "Cells show measurement counts aggregated by UTC weekday and hour for the selected period and provider.", providerAnomaliesTitle: "Anomaly statistics by provider", providerAnomaliesNote: "Non-OK verdicts", providerAnomalyDefinition: "Anomaly rate = non-OK measurements / all measurements. Leading verdict is the most frequent non-OK category.", weekdayNames: ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"], hourLabel: "Hour", providerColumn: "Provider", measurementsColumn: "Measurements", anomaliesColumn: "Anomalies", anomalyRateColumn: "Anomaly rate", leadingVerdictColumn: "Leading verdict",    switchToRussian: "Switch language to Russian", switchToEnglish: "Switch language to English"
  },
  ru: {
    portal: "ПУБЛИЧНЫЙ ИССЛЕДОВАТЕЛЬСКИЙ ПОРТАЛ", publicData: "ПУБЛИЧНЫЕ ДАННЫЕ", loading: "Загрузка…",
    eyebrow: "РАСПРЕДЕЛЁННЫЕ СЕТЕВЫЕ ИЗМЕРЕНИЯ",
    headline: "Наблюдаемость сети<br><span>из независимых точек измерения.</span>",
    lead: "Агрегированные измерения исследовательской сети CheckRKNTools. Эвристическая аномалия — это наблюдение, а не доказательство намеренной блокировки.",
    timeRange: "Период", analyticsFilters: "Фильтры аналитики", dateFrom: "Начало", dateTo: "Окончание", providerFilter: "Провайдер", allProviders: "Все провайдеры", bucketFilter: "Интервал агрегации", bucket15m: "15 минут", bucket1h: "1 час", bucket6h: "6 часов", bucket1d: "1 день", applyFilters: "Применить фильтры", filterLimit: "Максимальный период: 366 дней. Даты интерпретируются в UTC.", overviewStats: "Общая статистика", totalScans: "Всего сканирований",
    measurements: "Измерения", aggregateRegistered: "Агрегированные данные · зарегистрированные агенты",
    activeAgents: "Активные агенты", registeredAgents: "Зарегистрированные агенты",
    recentAnomalies: "Недавние аномалии", last24Hours: "За последние 24 часа",
    completedJobs: "Завершённые задания", measurementVolume: "ОБЪЁМ ИЗМЕРЕНИЙ",
    activityOverTime: "Активность во времени", last24: "Последние 24 часа", last7: "Последние 7 дней", last30: "Последние 30 дней", last90: "Последние 90 дней",
    measurementChart: "График объёма измерений", loadingMeasurements: "Загрузка измерений…",
    anomalies: "Аномалии", timeseriesPrivacy: "Временные интервалы и категории вердиктов включают измерения зарегистрированных агентов.",
    anomalyAnalysis: "АНАЛИЗ АНОМАЛИЙ", anomalyRateTrend: "Доля аномалий во времени",
    derivedMetric: "Рассчитывается по измерениям в каждом временном интервале", anomalyRateChart: "График доли аномалий",
    loadingAnalytics: "Загрузка аналитики…",
    anomalyRateNote: "Доля = количество вердиктов, отличных от OK, делённое на общее число измерений в интервале. Это эвристический сигнал, а не доказательство блокировки.",
    classification: "КЛАССИФИКАЦИЯ", verdictDistribution: "Распределение вердиктов",
    loadingVerdicts: "Загрузка вердиктов…", networkContext: "СЕТЕВОЙ КОНТЕКСТ",
    providerActivity: "Активность провайдеров", loadingProviders: "Загрузка провайдеров…",
    providerPrivacy: "Группы провайдеров включают измерения зарегистрированных агентов.",
    providerAnalysis: "АНАЛИЗ ПРОВАЙДЕРОВ", providerOutcome: "Распределение результатов по провайдерам",
    singleAgentIncluded: "Включены данные от одного агента",
    providerOutcomeDescription: "Распределение вердиктов по группам провайдеров. Группа отображается, если измерения предоставил хотя бы один зарегистрированный агент.",
    loadingComparison: "Загрузка сравнения провайдеров…", researchNotVerdict: "Исследовательские данные, а не вердикт о блокировке.",
    disclaimer: "Результаты зависят от времени измерения, сетевого маршрута, резолвера, поведения конечной точки и методики проверки. Значения с пометкой suspected являются эвристическими. Публичное представление содержит агрегированную статистику и не раскрывает идентификаторы агентов, целевые IP-адреса и сырые наблюдения.",
    openSourceMeasurement: "Открытая платформа сетевых измерений", sourceCode: "Исходный код ↗",
    noMeasurements: "За этот период измерений нет.", noClassified: "За этот период нет классифицированных результатов.",
    noProviderMeasurements: "За этот период нет измерений с данными о провайдерах.", noComparison: "За этот период нет данных для сравнения провайдеров.",
    unavailable: "Данные панели временно недоступны. Повторите попытку позже.",
    comparisonUnavailable: "Сравнение провайдеров временно недоступно.",
    updated: "ОБНОВЛЕНО", measurementsShort: "измерений", agentsShort: "агентов",
    temporalPatterns: "ВРЕМЕННЫЕ ЗАКОНОМЕРНОСТИ", activityHeatmap: "Активность по дням недели и часам", heatmapTimezone: "UTC", lessActivity: "Меньше", moreActivity: "Больше", heatmapNote: "Ячейки показывают количество измерений по дню недели и часу UTC за выбранный период и провайдера.", providerAnomaliesTitle: "Статистика аномалий по провайдерам", providerAnomaliesNote: "Вердикты, отличные от OK", providerAnomalyDefinition: "Доля аномалий = измерения с вердиктом, отличным от OK / все измерения. Основной вердикт — самая частая категория аномалий.", weekdayNames: ["Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"], hourLabel: "Час", providerColumn: "Провайдер", measurementsColumn: "Измерения", anomaliesColumn: "Аномалии", anomalyRateColumn: "Доля аномалий", leadingVerdictColumn: "Основной вердикт",    switchToRussian: "Переключить язык на русский", switchToEnglish: "Switch language to English"
  }
};

let language = "en";
try {
  const savedLanguage = localStorage.getItem("checkrkn-dashboard-language");
  if (savedLanguage === "ru" || savedLanguage === "en") language = savedLanguage;
} catch {}

const number = value => new Intl.NumberFormat(language === "ru" ? "ru-RU" : "en-US").format(Number(value || 0));
const safe = value => String(value ?? "").replace(/[&<>"']/g, ch => ({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[ch]));
const t = key => messages[language][key] || messages.en[key] || key;

function localDateTimeString(date) {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  const hours = String(date.getHours()).padStart(2, "0");
  const minutes = String(date.getMinutes()).padStart(2, "0");
  return year + "-" + month + "-" + day + "T" + hours + ":" + minutes;
}
function setDateRange(days) {
  const to = new Date();
  const from = new Date(to);
  from.setDate(from.getDate() - days);
  document.getElementById("filter-from").value = localDateTimeString(from);
  document.getElementById("filter-to").value = localDateTimeString(to);
  document.getElementById("filter-bucket").value = days <= 1 ? "15 minutes" : days <= 7 ? "1 hour" : days <= 30 ? "6 hours" : "1 day";
}
function analyticsQuery() {
  const fromValue = document.getElementById("filter-from").value;
  const toValue = document.getElementById("filter-to").value;
  const params = new URLSearchParams({
    from: fromValue ? new Date(fromValue).toISOString() : "",
    to: toValue ? new Date(toValue).toISOString() : "",
    bucket: document.getElementById("filter-bucket").value,
    provider: document.getElementById("filter-provider").value
  });
  return "?" + params.toString();
}

async function get(path) {
  const response = await fetch(path, {headers: {"Accept":"application/json"}});
  if (!response.ok) throw new Error("HTTP " + response.status);
  return response.json();
}
function setText(id, value) { document.getElementById(id).textContent = value; }
function emptyMessage(key) { return '<div class="empty">' + safe(t(key)) + '</div>'; }

function applyLanguage() {
  document.documentElement.lang = language;
  document.querySelectorAll("[data-i18n]").forEach(node => {
    const value = t(node.dataset.i18n);
    if (node.dataset.i18n === "headline") node.innerHTML = value;
    else node.textContent = value;
  });
  document.querySelectorAll("[data-i18n-aria]").forEach(node => {
    node.setAttribute("aria-label", t(node.dataset.i18nAria));
  });
  const toggle = document.getElementById("language-toggle");
  toggle.textContent = language === "en" ? "RU" : "EN";
  toggle.setAttribute("aria-label", t(language === "en" ? "switchToRussian" : "switchToEnglish"));
  toggle.title = t(language === "en" ? "switchToRussian" : "switchToEnglish");
  refresh();
}

function renderTimeseries(items) {
  const root = document.getElementById("timeseries");
  if (!items.length) { root.innerHTML = emptyMessage("noMeasurements"); return; }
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
    return '<line x1="0" y1="' + y + '" x2="' + width + '" y2="' + y + '" stroke="#24354c" stroke-dasharray="4 7"/>';
  }).join("");
  const locale = language === "ru" ? "ru-RU" : "en-US";
  root.innerHTML = '<svg viewBox="0 0 ' + width + ' ' + height + '" preserveAspectRatio="none" aria-hidden="true">' + grid +
    '<polyline fill="none" stroke="#61a9ff" stroke-width="3" stroke-linecap="round" stroke-linejoin="round" points="' + line(points) + '"/>' +
    '<polyline fill="none" stroke="#f07878" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" points="' + line(anomaly) + '"/></svg>' +
    '<div class="chart-labels"><span>' + safe(new Date(items[0].time).toLocaleString(locale)) + '</span><span>' + safe(new Date(items[items.length-1].time).toLocaleString(locale)) + '</span></div>';
}

function renderAnomalyRate(items) {
  const root = document.getElementById("anomaly-rate");
  const rates = items.filter(x => Number(x.results) > 0).map(x => ({
    time: x.time,
    rate: Math.max(0, Math.min(100, Number(x.anomalies) / Number(x.results) * 100))
  }));
  if (!rates.length) { root.innerHTML = emptyMessage("noMeasurements"); return; }
  const width = 900, height = 170, pad = 12;
  const maxRate = Math.max(5, ...rates.map(x => x.rate));
  const points = rates.map((x, i) => {
    const px = pad + i * (width - 2 * pad) / Math.max(1, rates.length - 1);
    const py = height - pad - x.rate / maxRate * (height - 2 * pad);
    return [px, py];
  });
  const line = points.map(p => p.join(",")).join(" ");
  const grid = [0.25,0.5,0.75,1].map(v => {
    const y = height - pad - v * (height - 2 * pad);
    return '<line x1="0" y1="' + y + '" x2="' + width + '" y2="' + y + '" stroke="#24354c" stroke-dasharray="4 7"/>';
  }).join("");
  const locale = language === "ru" ? "ru-RU" : "en-US";
  root.innerHTML = '<svg viewBox="0 0 ' + width + ' ' + height + '" preserveAspectRatio="none" aria-hidden="true">' + grid +
    '<polyline fill="none" stroke="#f0b35e" stroke-width="3" stroke-linecap="round" stroke-linejoin="round" points="' + line + '"/>' +
    '</svg><div class="chart-labels"><span>' + safe(new Date(rates[0].time).toLocaleString(locale)) + '</span><strong>' +
    safe(new Intl.NumberFormat(locale, {maximumFractionDigits: 1}).format(Math.max(...rates.map(x => x.rate)))) +
    '% max</strong><span>' + safe(new Date(rates[rates.length-1].time).toLocaleString(locale)) + '</span></div>';
}

function renderActivityHeatmap(items) {
  const root = document.getElementById("activity-heatmap");
  if (!items.length) { root.innerHTML = emptyMessage("noMeasurements"); return; }
  const cells = new Map(items.map(item => [Number(item.weekday) * 24 + Number(item.hour), item]));
  const max = Math.max(1, ...items.map(item => Number(item.results)));
  const locale = language === "ru" ? "ru-RU" : "en-US";
  const weekdayNames = t("weekdayNames");
  let markup = '<div class="heatmap-grid"><div class="heatmap-corner">' + safe(t("hourLabel")) + '</div>';
  for (let hour = 0; hour < 24; hour++) {
    markup += '<div class="heatmap-hour">' + (hour % 3 === 0 ? String(hour).padStart(2, "0") : "") + '</div>';
  }
  for (let day = 0; day < 7; day++) {
    markup += '<div class="heatmap-day">' + safe(weekdayNames[day]) + '</div>';
    for (let hour = 0; hour < 24; hour++) {
      const item = cells.get(day * 24 + hour) || {results: 0, anomalies: 0};
      const count = Number(item.results);
      const rate = count ? Number(item.anomalies) / count * 100 : 0;
      const level = count === 0 ? 0 : Math.min(4, Math.max(1, Math.ceil(count / max * 4)));
      const title = weekdayNames[day] + " " + String(hour).padStart(2, "0") + ":00 UTC · " +
        number(count) + " " + t("measurementsShort") + " · " +
        number(item.anomalies) + " " + t("anomalies") + " (" +
        new Intl.NumberFormat(locale, {maximumFractionDigits: 1}).format(rate) + "%)";
      markup += '<div class="heatmap-cell heat-level-' + level + '" title="' + safe(title) + '" aria-label="' + safe(title) + '"></div>';
    }
  }
  root.innerHTML = markup + '</div>';
}

function renderProviderAnomalies(items) {
  const root = document.getElementById("provider-anomalies");
  if (!items.length) { root.innerHTML = emptyMessage("noProviderMeasurements"); return; }
  const rows = items.map(item => '<tr><th scope="row">' + safe(item.provider) + '</th>' +
    '<td>' + number(item.measurements) + '</td><td>' + number(item.anomalies) + '</td>' +
    '<td><div class="anomaly-rate-cell"><span>' + Number(item.anomaly_rate_percent).toFixed(2) + '%</span>' +
    '<div class="bar-track"><div class="bar-fill anomaly-fill" style="width:' + Math.max(0, Math.min(100, Number(item.anomaly_rate_percent))) + '%"></div></div></div></td>' +
    '<td><span class="verdict-name">' + safe(item.top_verdict || "—") + '</span>' +
    (Number(item.top_verdict_count) ? '<small>' + number(item.top_verdict_count) + '×</small>' : '') + '</td></tr>').join("");
  root.innerHTML = '<div class="table-scroll"><table class="anomaly-table"><thead><tr>' +
    '<th>' + safe(t("providerColumn")) + '</th><th>' + safe(t("measurementsColumn")) + '</th>' +
    '<th>' + safe(t("anomaliesColumn")) + '</th><th>' + safe(t("anomalyRateColumn")) + '</th>' +
    '<th>' + safe(t("leadingVerdictColumn")) + '</th></tr></thead><tbody>' + rows + '</tbody></table></div>';
}

function renderVerdicts(items) {
  const root = document.getElementById("verdicts");
  if (!items.length) { root.innerHTML = emptyMessage("noClassified"); return; }
  const max = Math.max(1, ...items.map(x => Number(x.count)));
  root.innerHTML = items.map(x => '<div class="bar-row"><span class="bar-label" title="' + safe(x.verdict) + '">' + safe(x.verdict) + '</span><div class="bar-track"><div class="bar-fill" style="width:' + Math.max(1, Number(x.count) / max * 100) + '%"></div></div><span class="bar-value">' + number(x.count) + '</span></div>').join("");
}

function renderProviders(items) {
  const root = document.getElementById("providers");
  if (!items.length) { root.innerHTML = emptyMessage("noProviderMeasurements"); return; }
  const max = Math.max(1, ...items.map(x => Number(x.scans)));
  root.innerHTML = items.map(x => '<div class="provider-bar-row"><span class="bar-label" title="' + safe(x.provider) + '">' + safe(x.provider) + '</span><div class="bar-track"><div class="bar-fill provider-fill" style="width:' + Math.max(1, Number(x.scans) / max * 100) + '%"></div></div><span class="bar-value">' + number(x.scans) + '</span></div>').join("");
}

function renderComparison(items) {
  const root = document.getElementById("comparison");
  if (!items.length) { root.innerHTML = emptyMessage("noComparison"); return; }
  root.innerHTML = items.map(x => '<div class="comparison-row"><div class="comparison-main"><strong>' + safe(x.provider) + '</strong><span>' + safe(x.verdict) + '</span></div><div class="comparison-bar"><div class="comparison-fill" style="width:' + Math.max(0, Math.min(100, Number(x.share_percent))) + '%"></div></div><div class="comparison-meta"><span>' + number(x.measurements) + ' ' + safe(t("measurementsShort")) + '</span><span>' + number(x.agents) + ' ' + safe(t("agentsShort")) + '</span><strong>' + Number(x.share_percent).toFixed(1) + '%</strong></div></div>').join("");
}

async function refresh() {
  setText("series-note", document.getElementById("filter-from").value + " — " + document.getElementById("filter-to").value);
  try {
    const query = analyticsQuery();
    const [overview, series, verdicts, providers, comparison, heatmap, providerAnomalies] = await Promise.all([
      get(API + "/overview"), get(API + "/analytics" + query),
      get(API + "/analytics/verdicts" + query), get(API + "/analytics/providers" + query),
      get(API + "/analytics/comparison" + query), get(API + "/analytics/heatmap" + query),
      get(API + "/analytics/provider-anomalies" + query)
    ]);
    const providerSelect = document.getElementById("filter-provider");
    const selectedProvider = providerSelect.value;
    providerSelect.innerHTML = ['<option value="">' + safe(t("allProviders")) + '</option>']
      .concat((series.providers || []).map(name => '<option value="' + safe(name) + '">' + safe(name) + '</option>')).join("");
    if (selectedProvider && !(series.providers || []).includes(selectedProvider)) {
      providerSelect.insertAdjacentHTML("beforeend", '<option value="' + safe(selectedProvider) + '">' + safe(selectedProvider) + '</option>');
    }
    providerSelect.value = selectedProvider;

    setText("scans", number(overview.scans_total));
    setText("results", number(overview.results_total));
    setText("agents", number(overview.active_agents));
    setText("anomalies", number(overview.anomalies_24h));
    setText("jobs", number(overview.completed_jobs_24h));
    const locale = language === "ru" ? "ru-RU" : "en-US";
    setText("updated", t("updated") + " " + new Date(overview.updated_at).toLocaleTimeString(locale));
    renderTimeseries(series.items || []);
    renderAnomalyRate(series.items || []);
    renderVerdicts(verdicts.items || []);
    renderProviders(providers.items || []);
    renderComparison(comparison.items || []);
    renderActivityHeatmap(heatmap.items || []);
    renderProviderAnomalies(providerAnomalies.items || []);
  } catch (error) {
    document.getElementById("timeseries").innerHTML = emptyMessage("unavailable");
    document.getElementById("anomaly-rate").innerHTML = emptyMessage("unavailable");
    document.getElementById("comparison").innerHTML = emptyMessage("comparisonUnavailable");
    document.getElementById("activity-heatmap").innerHTML = emptyMessage("unavailable");
    document.getElementById("provider-anomalies").innerHTML = emptyMessage("unavailable");
    console.error("dashboard refresh failed", error);
  }
}

document.querySelectorAll("[data-range]").forEach(button => button.addEventListener("click", () => {
  selectedRange = button.dataset.range;
  const days = selectedRange === "24h" ? 1 : selectedRange === "7d" ? 7 : selectedRange === "30d" ? 30 : 90;
  setDateRange(days);
  document.querySelectorAll("[data-range]").forEach(item => item.classList.toggle("active", item === button));
  refresh();
}));
document.getElementById("apply-filters").addEventListener("click", () => {
  selectedRange = "custom";
  document.querySelectorAll("[data-range]").forEach(item => item.classList.remove("active"));
  refresh();
});
document.getElementById("language-toggle").addEventListener("click", () => {
  language = language === "en" ? "ru" : "en";
  try { localStorage.setItem("checkrkn-dashboard-language", language); } catch {}
  applyLanguage();
});

setDateRange(1);
applyLanguage();
setInterval(refresh, 30000);

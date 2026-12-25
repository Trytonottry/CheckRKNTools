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
    recentAnomalies: "Recent suspected outcomes", last24Hours: "Last 24 hours",
    completedJobs: "Completed jobs", measurementVolume: "MEASUREMENTS",
    activityOverTime: "How many measurements were made", last24: "Last 24 hours", last7: "Last 7 days", last30: "Last 30 days", last90: "Last 90 days",
    measurementChart: "Number of measurements over time", loadingMeasurements: "Loading measurements…",
    anomalies: "Suspected outcomes", timeseriesPrivacy: "Charts combine all methodology versions unless a version-separated table is shown below.", methodologyQualityTitle: "Measurement quality by methodology", methodologyQualityNote: "Versions are separate. Unreliable vantage points are included in indeterminate; suspected is not confirmed blocking.", methodologyVersion: "Methodology", suspectedColumn: "Suspected", networkErrorsColumn: "Network errors", indeterminateColumn: "Indeterminate", unreliableColumn: "Unreliable vantage", portClosedColumn: "Port closed", indeterminateShare: "Indeterminate share",
    reliabilityTitle: "Control health, repeatability and cross-agent comparison", reliabilityNote: "Control health follows the selected date/provider filters. Repeat stability and cross-agent comparison use the latest 24 hours across all providers.", controlHealthy: "Healthy scans", controlDegraded: "Degraded scans", controlUnavailable: "Unavailable scans", controlUnknown: "Unknown scans", repeatedMeasurements: "Repeated", repeatStable: "Consistent", repeatUnstable: "Mixed outcomes", repeatIndeterminate: "Indeterminate verdict", vantageGroups: "Comparable groups", vantageSamples: "Agent samples", agreement: "Agreement", disagreement: "Disagreement", vantageIndeterminate: "Indeterminate samples", agreementRate: "Agreement rate",
    anomalyAnalysis: "SUSPECTED OUTCOME ANALYSIS", anomalyRateTrend: "How often suspected outcomes appeared",
    derivedMetric: "Share of checks with suspected outcomes", anomalyRateChart: "Suspected outcome rate over time",
    loadingAnalytics: "Loading analytics…",
    anomalyRateNote: "The percentage shows suspected outcomes only. It is not a confirmed blocking rate.",
    classification: "CLASSIFICATION", verdictDistribution: "What results did the checks return?",
    loadingVerdicts: "Loading verdicts…", networkContext: "NETWORK CONTEXT",
    providerActivity: "Checks by internet provider", loadingProviders: "Loading providers…",
    providerPrivacy: "Provider groups include measurements from registered agents.",
    providerAnalysis: "PROVIDER ANALYSIS", providerOutcome: "How results differ by internet provider",
    singleAgentIncluded: "Single-agent cohorts included",
    providerOutcomeDescription: "Verdict distribution across provider cohorts. Provider/verdict groups are shown when at least one registered agent contributes measurements.",
    loadingComparison: "Loading provider comparison…", researchNotVerdict: "Research data, not a blocking verdict.",
    disclaimer: "Results depend on measurement time, network path, resolver, endpoint behavior and probe methodology. Values marked as suspected are heuristic. Public views contain aggregate statistics and omit agent identities, target IP addresses and raw observations.",
    openSourceMeasurement: "Open-source network measurement", sourceCode: "Source code ↗",
    noMeasurements: "No measurements in this period.", noClassified: "No classified results in this period.",
    noProviderMeasurements: "No provider measurements in this period.", noComparison: "No provider comparison data in this period.",
    unavailable: "Dashboard data is temporarily unavailable. Retry shortly.",
    comparisonUnavailable: "Provider comparison is temporarily unavailable.",
    updated: "UPDATED", measurementsShort: "measurements", agentsShort: "agents", allChecksLegend: "All measurements", unusualChecksLegend: "Suspected outcomes", chartAxisCount: "Measurements", chartAxisPercent: "Share", chartHowToRead: "Each point represents one time interval. Higher values mean more measurements were recorded.", anomalyHowToRead: "This chart shows the percentage of suspected outcomes, not their number.", averageRate: "Average for the selected period",
    temporalPatterns: "TEMPORAL PATTERNS", activityHeatmap: "Activity by weekday and hour", heatmapTimezone: "UTC", lessActivity: "Less", moreActivity: "More", heatmapNote: "Cells show measurement counts aggregated by UTC weekday and hour for the selected period and provider.", providerAnomaliesTitle: "Suspected outcomes by internet provider", providerAnomaliesNote: "Results that need a closer look", providerAnomalyDefinition: "Suspected rate = suspected outcomes / all measurements. This is not a confirmed blocking rate.", weekdayNames: ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"], hourLabel: "Hour", providerColumn: "Provider", measurementsColumn: "Measurements", anomaliesColumn: "Suspected", anomalyRateColumn: "Suspected rate", leadingVerdictColumn: "Leading verdict",    switchToRussian: "Switch language to Russian", switchToEnglish: "Switch language to English"
  },
  ru: {
    portal: "ПУБЛИЧНЫЙ ИССЛЕДОВАТЕЛЬСКИЙ ПОРТАЛ", publicData: "ПУБЛИЧНЫЕ ДАННЫЕ", loading: "Загрузка…",
    eyebrow: "РАСПРЕДЕЛЁННЫЕ СЕТЕВЫЕ ИЗМЕРЕНИЯ",
    headline: "Наблюдаемость сети<br><span>из независимых точек измерения.</span>",
    lead: "Агрегированные измерения исследовательской сети CheckRKNTools. Эвристическая аномалия — это наблюдение, а не доказательство намеренной блокировки.",
    timeRange: "Период", analyticsFilters: "Фильтры аналитики", dateFrom: "Начало", dateTo: "Окончание", providerFilter: "Провайдер", allProviders: "Все провайдеры", bucketFilter: "Интервал агрегации", bucket15m: "15 минут", bucket1h: "1 час", bucket6h: "6 часов", bucket1d: "1 день", applyFilters: "Применить фильтры", filterLimit: "Максимальный период: 366 дней. Даты интерпретируются в UTC.", overviewStats: "Общая статистика", totalScans: "Всего сканирований",
    measurements: "Измерения", aggregateRegistered: "Агрегированные данные · зарегистрированные агенты",
    activeAgents: "Активные агенты", registeredAgents: "Зарегистрированные агенты",
    recentAnomalies: "Недавние подозрительные результаты", last24Hours: "За последние 24 часа",
    completedJobs: "Завершённые задания", measurementVolume: "КОЛИЧЕСТВО ПРОВЕРОК",
    activityOverTime: "Сколько измерений выполнялось", last24: "Последние 24 часа", last7: "Последние 7 дней", last30: "Последние 30 дней", last90: "Последние 90 дней",
    measurementChart: "Количество измерений во времени", loadingMeasurements: "Загрузка измерений…",
    anomalies: "Подозрительные результаты", timeseriesPrivacy: "Графики объединяют все версии методики; таблица ниже показывает версии отдельно.", methodologyQualityTitle: "Качество измерений по версиям методики", methodologyQualityNote: "Версии разделены. Ненадёжные точки входят в категорию недостаточных данных; подозрительные результаты не подтверждают блокировку.", methodologyVersion: "Методика", suspectedColumn: "Подозрительные", networkErrorsColumn: "Сетевые ошибки", indeterminateColumn: "Недостаточно данных", unreliableColumn: "Ненадёжная точка", portClosedColumn: "Порт закрыт", indeterminateShare: "Доля недостаточных данных",
    reliabilityTitle: "Контрольная связность, повторы и сравнение агентов", reliabilityNote: "Контрольная связность учитывает выбранные период и провайдера. Повторы и сравнение агентов — последние 24 часа по всем провайдерам. INDETERMINATE — итоговая категория, а не отдельная непересекающаяся группа.", controlHealthy: "Сканы: контроль доступен", controlDegraded: "Сканы: контроль деградировал", controlUnavailable: "Сканы: контроль недоступен", controlUnknown: "Сканы: статус неизвестен", repeatedMeasurements: "Повторные", repeatStable: "Одинаковый исход", repeatUnstable: "Разные исходы", repeatIndeterminate: "Итог INDETERMINATE", vantageGroups: "Сравнимые группы", vantageSamples: "Выборка агентов", agreement: "Совпадение", disagreement: "Расхождение", vantageIndeterminate: "Недостаточно данных", agreementRate: "Доля совпадения",
    anomalyAnalysis: "АНАЛИЗ ПОДОЗРИТЕЛЬНЫХ РЕЗУЛЬТАТОВ", anomalyRateTrend: "Как часто появлялись подозрительные результаты",
    derivedMetric: "Доля проверок с подозрительными результатами", anomalyRateChart: "Доля подозрительных результатов во времени",
    loadingAnalytics: "Загрузка аналитики…",
    anomalyRateNote: "Показатель учитывает только подозрительные результаты. Это не доля подтверждённых блокировок.",
    classification: "КЛАССИФИКАЦИЯ", verdictDistribution: "Какие результаты получили проверки?",
    loadingVerdicts: "Загрузка вердиктов…", networkContext: "СЕТЕВОЙ КОНТЕКСТ",
    providerActivity: "Количество проверок по интернет-провайдерам", loadingProviders: "Загрузка провайдеров…",
    providerPrivacy: "Группы провайдеров включают измерения зарегистрированных агентов.",
    providerAnalysis: "АНАЛИЗ ПРОВАЙДЕРОВ", providerOutcome: "Чем отличаются результаты у интернет-провайдеров",
    singleAgentIncluded: "Включены данные от одного агента",
    providerOutcomeDescription: "Распределение вердиктов по группам провайдеров. Группа отображается, если измерения предоставил хотя бы один зарегистрированный агент.",
    loadingComparison: "Загрузка сравнения провайдеров…", researchNotVerdict: "Исследовательские данные, а не вердикт о блокировке.",
    disclaimer: "Результаты зависят от времени измерения, сетевого маршрута, резолвера, поведения конечной точки и методики проверки. Значения с пометкой suspected являются эвристическими. Публичное представление содержит агрегированную статистику и не раскрывает идентификаторы агентов, целевые IP-адреса и сырые наблюдения.",
    openSourceMeasurement: "Открытая платформа сетевых измерений", sourceCode: "Исходный код ↗",
    noMeasurements: "За этот период измерений нет.", noClassified: "За этот период нет классифицированных результатов.",
    noProviderMeasurements: "За этот период нет измерений с данными о провайдерах.", noComparison: "За этот период нет данных для сравнения провайдеров.",
    unavailable: "Данные панели временно недоступны. Повторите попытку позже.",
    comparisonUnavailable: "Сравнение провайдеров временно недоступно.",
    updated: "ОБНОВЛЕНО", measurementsShort: "измерений", agentsShort: "агентов", allChecksLegend: "Все измерения", unusualChecksLegend: "Подозрительные результаты", chartAxisCount: "Измерения", chartAxisPercent: "Доля", chartHowToRead: "Каждая точка — отдельный временной интервал. Чем выше значение, тем больше измерений зафиксировано.", anomalyHowToRead: "Здесь показан процент подозрительных результатов, а не их количество.", averageRate: "Среднее за выбранный период",
    temporalPatterns: "ВРЕМЕННЫЕ ЗАКОНОМЕРНОСТИ", activityHeatmap: "Активность по дням недели и часам", heatmapTimezone: "UTC", lessActivity: "Меньше", moreActivity: "Больше", heatmapNote: "Ячейки показывают количество измерений по дню недели и часу UTC за выбранный период и провайдера.", providerAnomaliesTitle: "Подозрительные результаты у разных интернет-провайдеров", providerAnomaliesNote: "Подозрительные результаты", providerAnomalyDefinition: "Доля подозрительных результатов = подозрительные измерения / все измерения. Это не доля подтверждённых блокировок.", weekdayNames: ["Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"], hourLabel: "Час", providerColumn: "Провайдер", measurementsColumn: "Измерения", anomaliesColumn: "Подозрительные", anomalyRateColumn: "Доля подозрительных", leadingVerdictColumn: "Основной вердикт",    switchToRussian: "Переключить язык на русский", switchToEnglish: "Switch language to English"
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
const verdictLabels = {
  ru: {OK:"Доступно",UNREACHABLE:"Не удалось подключиться",PORT_CLOSED:"Порт закрыт",SNI_BLOCK_SUSPECTED:"Возможная проблема с именем сайта (SNI)",TLS_FINGERPRINT_SUSPECTED:"Различия при проверке TLS",TLS_BLOCK_SUSPECTED:"Возможная проблема TLS-соединения",TLS_UNAVAILABLE:"TLS-соединение не установлено",HTTP_BLOCKPAGE:"Обнаружена страница ограничения доступа",UNSTABLE:"Нестабильное соединение"},
  en: {OK:"Reachable",UNREACHABLE:"Connection failed",PORT_CLOSED:"Port closed",SNI_BLOCK_SUSPECTED:"Possible site-name (SNI) issue",TLS_FINGERPRINT_SUSPECTED:"Different TLS test outcomes",TLS_BLOCK_SUSPECTED:"Possible TLS connection issue",TLS_UNAVAILABLE:"TLS connection not completed",HTTP_BLOCKPAGE:"Access restriction page detected",UNSTABLE:"Unstable connection"}
};
const friendlyVerdict = value => verdictLabels[language][value] || String(value || "").replaceAll("_"," ").toLowerCase();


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

function chartDate(value) {
  const locale = language === "ru" ? "ru-RU" : "en-US";
  return new Date(value).toLocaleString(locale, {month:"short",day:"numeric",hour:"2-digit",minute:"2-digit"});
}
function renderTimeseries(items) {
  const root=document.getElementById("timeseries");
  if(!items.length){root.innerHTML=emptyMessage("noMeasurements");return;}
  const width=900,height=250,left=58,right=16,top=14,bottom=32,plotW=width-left-right,plotH=height-top-bottom;
  const maxValue=Math.max(1,...items.map(x=>Number(x.results)));
  const axisStep=Math.max(1,Math.ceil(maxValue/4));
  const axisMax=axisStep*4;
  const x=i=>left+i*plotW/Math.max(1,items.length-1);
  const y=v=>top+plotH-Number(v)/axisMax*plotH;
  const line=key=>items.map((item,i)=>x(i)+","+y(item[key])).join(" ");
  let grid="";
  for(let i=0;i<=4;i++){
    const value=axisMax*i/4,py=y(value);
    grid+='<line x1="'+left+'" y1="'+py+'" x2="'+(width-right)+'" y2="'+py+'" class="chart-grid"/>'+
      '<text x="'+(left-10)+'" y="'+(py+4)+'" text-anchor="end" class="chart-axis-label">'+safe(number(value))+'</text>';
  }
  const dots=items.map((item,i)=>'<circle cx="'+x(i)+'" cy="'+y(item.results)+'" r="3" class="chart-dot-blue"><title>'+safe(chartDate(item.time))+': '+safe(number(item.results))+'</title></circle>'+
    '<circle cx="'+x(i)+'" cy="'+y(item.anomalies)+'" r="3" class="chart-dot-red"><title>'+safe(chartDate(item.time))+': '+safe(number(item.anomalies))+'</title></circle>').join("");
  root.innerHTML='<svg viewBox="0 0 '+width+' '+height+'" role="img" aria-label="'+safe(t("measurementChart"))+'">'+grid+
    '<text x="12" y="'+(top+plotH/2)+'" transform="rotate(-90 12 '+(top+plotH/2)+')" class="chart-axis-title">'+safe(t("chartAxisCount"))+'</text>'+
    '<polyline fill="none" class="chart-line-blue" points="'+line("results")+'"/>'+
    '<polyline fill="none" class="chart-line-red" points="'+line("anomalies")+'"/>'+dots+
    '<text x="'+left+'" y="'+(height-5)+'" class="chart-axis-label">'+safe(chartDate(items[0].time))+'</text>'+
    '<text x="'+(width-right)+'" y="'+(height-5)+'" text-anchor="end" class="chart-axis-label">'+safe(chartDate(items[items.length-1].time))+'</text></svg>';
}
function renderAnomalyRate(items) {
  const root=document.getElementById("anomaly-rate");
  const rates=items.filter(x=>Number(x.results)>0).map(x=>({time:x.time,results:Number(x.results),anomalies:Number(x.anomalies),rate:Math.max(0,Math.min(100,Number(x.anomalies)/Number(x.results)*100))}));
  if(!rates.length){root.innerHTML=emptyMessage("noMeasurements");return;}
  const width=900,height=230,left=58,right=16,top=14,bottom=32,plotW=width-left-right,plotH=height-top-bottom;
  const x=i=>left+i*plotW/Math.max(1,rates.length-1),y=v=>top+plotH-v/100*plotH;
  let grid="";
  for(let i=0;i<=4;i++){const value=i*25,py=y(value);grid+='<line x1="'+left+'" y1="'+py+'" x2="'+(width-right)+'" y2="'+py+'" class="chart-grid"/><text x="'+(left-10)+'" y="'+(py+4)+'" text-anchor="end" class="chart-axis-label">'+value+'%</text>';}
  const points=rates.map((item,i)=>x(i)+","+y(item.rate)).join(" ");
  const dots=rates.map((item,i)=>'<circle cx="'+x(i)+'" cy="'+y(item.rate)+'" r="3.5" class="chart-dot-amber"><title>'+safe(chartDate(item.time))+': '+safe(item.rate.toFixed(1))+'%</title></circle>').join("");
  const totalResults=rates.reduce((sum,item)=>sum+item.results,0);
  const avg=totalResults ? rates.reduce((sum,item)=>sum+item.anomalies,0)/totalResults*100 : 0;
  root.innerHTML='<svg viewBox="0 0 '+width+' '+height+'" role="img" aria-label="'+safe(t("anomalyRateChart"))+'">'+grid+
    '<text x="12" y="'+(top+plotH/2)+'" transform="rotate(-90 12 '+(top+plotH/2)+')" class="chart-axis-title">'+safe(t("chartAxisPercent"))+'</text>'+
    '<polyline fill="none" class="chart-line-amber" points="'+points+'"/>'+dots+
    '<text x="'+left+'" y="'+(height-5)+'" class="chart-axis-label">'+safe(chartDate(rates[0].time))+'</text>'+
    '<text x="'+(width-right)+'" y="'+(height-5)+'" text-anchor="end" class="chart-axis-label">'+safe(chartDate(rates[rates.length-1].time))+'</text></svg>'+
    '<div class="chart-summary">'+safe(t("averageRate"))+': <strong>'+safe(avg.toFixed(1))+'%</strong></div>';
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
    '<td><span class="verdict-name">' + safe(friendlyVerdict(item.top_verdict || "—")) + '</span>' +
    (Number(item.top_verdict_count) ? '<small>' + number(item.top_verdict_count) + '×</small>' : '') + '</td></tr>').join("");
  root.innerHTML = '<div class="table-scroll"><table class="anomaly-table"><thead><tr>' +
    '<th>' + safe(t("providerColumn")) + '</th><th>' + safe(t("measurementsColumn")) + '</th>' +
    '<th>' + safe(t("anomaliesColumn")) + '</th><th>' + safe(t("anomalyRateColumn")) + '</th>' +
    '<th>' + safe(t("leadingVerdictColumn")) + '</th></tr></thead><tbody>' + rows + '</tbody></table></div>';
}

function renderMethodologyQuality(items) {
  const root = document.getElementById("methodology-quality");
  if (!items.length) { root.innerHTML = emptyMessage("noMeasurements"); return; }
  const qualityRows = items.map(item => '<tr><th scope="row">' + safe(item.methodology_version) + '</th>' +
    '<td>' + number(item.measurements) + '</td><td>' + number(item.suspected) + '</td>' +
    '<td>' + number(item.network_errors) + '</td><td>' + number(item.indeterminate) + '</td>' +
    '<td>' + (Number(item.measurements) ? (Number(item.indeterminate) / Number(item.measurements) * 100).toFixed(1) + '%' : '0.0%') + '</td>' +
    '<td>' + number(item.potentially_unreliable) + '</td><td>' + number(item.port_closed) + '</td></tr>').join("");
  const reliabilityRows = items.map(item => {
    const conclusive = Number(item.cross_vantage_agreement) + Number(item.cross_vantage_disagreement);
    const agreementRate = conclusive > 0 ? Number(item.cross_vantage_agreement_rate).toFixed(1) + '%' : '—';
    return '<tr><th scope="row">' + safe(item.methodology_version) + '</th>' +
      '<td>' + number(item.control_healthy) + '</td><td>' + number(item.control_degraded) + '</td>' +
      '<td>' + number(item.control_unavailable) + '</td><td>' + number(item.control_unknown) + '</td>' +
      '<td>' + number(item.repeated_measurements) + '</td><td>' + number(item.repeat_stable) + '</td>' +
      '<td>' + number(item.repeat_unstable) + '</td><td>' + number(item.repeat_indeterminate) + '</td>' +
      '<td>' + number(item.cross_vantage_groups) + '</td><td>' + number(item.cross_vantage_samples) + '</td>' +
      '<td>' + number(item.cross_vantage_agreement) + '</td><td>' + number(item.cross_vantage_disagreement) + '</td>' +
      '<td>' + number(item.cross_vantage_indeterminate) + '</td><td>' + agreementRate + '</td></tr>';
  }).join("");
  root.innerHTML = '<div class="table-scroll"><table class="anomaly-table"><thead><tr>' +
    '<th>' + safe(t("methodologyVersion")) + '</th><th>' + safe(t("measurementsColumn")) + '</th>' +
    '<th>' + safe(t("suspectedColumn")) + '</th><th>' + safe(t("networkErrorsColumn")) + '</th>' +
    '<th>' + safe(t("indeterminateColumn")) + '</th><th>' + safe(t("indeterminateShare")) + '</th><th>' + safe(t("unreliableColumn")) + '</th>' +
    '<th>' + safe(t("portClosedColumn")) + '</th></tr></thead><tbody>' + qualityRows + '</tbody></table></div>' +
    '<h3 class="quality-subheading">' + safe(t("reliabilityTitle")) + '</h3>' +
    '<div class="table-scroll"><table class="anomaly-table"><thead><tr>' +
    '<th>' + safe(t("methodologyVersion")) + '</th><th>' + safe(t("controlHealthy")) + '</th>' +
    '<th>' + safe(t("controlDegraded")) + '</th><th>' + safe(t("controlUnavailable")) + '</th>' +
    '<th>' + safe(t("controlUnknown")) + '</th><th>' + safe(t("repeatedMeasurements")) + '</th>' +
    '<th>' + safe(t("repeatStable")) + '</th><th>' + safe(t("repeatUnstable")) + '</th>' +
    '<th>' + safe(t("repeatIndeterminate")) + '</th><th>' + safe(t("vantageGroups")) + '</th>' +
    '<th>' + safe(t("vantageSamples")) + '</th><th>' + safe(t("agreement")) + '</th>' +
    '<th>' + safe(t("disagreement")) + '</th><th>' + safe(t("vantageIndeterminate")) + '</th>' +
    '<th>' + safe(t("agreementRate")) + '</th></tr></thead><tbody>' + reliabilityRows + '</tbody></table></div>' +
    '<p class="privacy-note">' + safe(t("reliabilityNote")) + '</p>';
}

function renderVerdicts(items) {
  const root = document.getElementById("verdicts");
  if (!items.length) { root.innerHTML = emptyMessage("noClassified"); return; }
  const max = Math.max(1, ...items.map(x => Number(x.count)));
  root.innerHTML = items.map(x => '<div class="bar-row"><span class="bar-label" title="' + safe(friendlyVerdict(x.verdict)) + '">' + safe(friendlyVerdict(x.verdict)) + '</span><div class="bar-track"><div class="bar-fill" style="width:' + Math.max(1, Number(x.count) / max * 100) + '%"></div></div><span class="bar-value">' + number(x.count) + '</span></div>').join("");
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
  root.innerHTML = items.map(x => '<div class="comparison-row"><div class="comparison-main"><strong>' + safe(x.provider) + '</strong><span>' + safe(friendlyVerdict(x.verdict)) + '</span></div><div class="comparison-bar"><div class="comparison-fill" style="width:' + Math.max(0, Math.min(100, Number(x.share_percent))) + '%"></div></div><div class="comparison-meta"><span>' + number(x.measurements) + ' ' + safe(t("measurementsShort")) + '</span><span>' + number(x.agents) + ' ' + safe(t("agentsShort")) + '</span><strong>' + Number(x.share_percent).toFixed(1) + '%</strong></div></div>').join("");
}

async function refresh() {
  setText("series-note", document.getElementById("filter-from").value + " — " + document.getElementById("filter-to").value);
  try {
    const query = analyticsQuery();
    const [overview, series, verdicts, providers, comparison, heatmap, providerAnomalies, methodologyQuality] = await Promise.all([
      get(API + "/overview"), get(API + "/analytics" + query),
      get(API + "/analytics/verdicts" + query), get(API + "/analytics/providers" + query),
      get(API + "/analytics/comparison" + query), get(API + "/analytics/heatmap" + query),
      get(API + "/analytics/provider-anomalies" + query),
      get(API + "/analytics/methodology-quality" + query)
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
    renderMethodologyQuality(methodologyQuality.items || []);
  } catch (error) {
    document.getElementById("timeseries").innerHTML = emptyMessage("unavailable");
    document.getElementById("anomaly-rate").innerHTML = emptyMessage("unavailable");
    document.getElementById("comparison").innerHTML = emptyMessage("comparisonUnavailable");
    document.getElementById("activity-heatmap").innerHTML = emptyMessage("unavailable");
    document.getElementById("provider-anomalies").innerHTML = emptyMessage("unavailable");
    document.getElementById("methodology-quality").innerHTML = emptyMessage("unavailable");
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

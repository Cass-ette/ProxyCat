const elements = Object.fromEntries([
  "lookup-form", "ip-input", "my-ip", "lookup-submit", "notice", "report", "address-family",
  "ip-address", "copy-ip", "country-flag", "location", "checked-at", "coordinates", "map", "asn-traffic",
  "map-empty", "isp", "asn", "network-type", "timezone", "risk-score", "risk-unit", "risk-source", "risk-scale", "risk-flags", "service-rows", "test-connectivity", "toast"
].map(id => [id, document.getElementById(id)]));

const services = [
  { name: "Google", host: "www.google.com", url: "https://www.google.com/generate_204", type: "HTTPS request" },
  { name: "GitHub", host: "github.com", url: "https://github.com/robots.txt", type: "HTTPS request" },
  { name: "OpenAI API", host: "api.openai.com", url: "https://api.openai.com/", type: "TLS / HTTP" },
  { name: "Anthropic", host: "claude.ai", url: "https://claude.ai/", type: "HTTPS request" },
  { name: "Google AI", host: "daily-cloudcode-pa.googleapis.com", url: "https://daily-cloudcode-pa.googleapis.com/", type: "TLS / HTTP" }
];

let lookupGeneration = 0;
let toastTimer;

function setNotice(message, kind = "info") {
  elements.notice.textContent = message;
  elements.notice.dataset.kind = kind;
  elements.notice.hidden = !message;
}

function showToast(message) {
  elements.toast.textContent = message;
  elements.toast.classList.add("is-visible");
  window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => elements.toast.classList.remove("is-visible"), 1800);
}

function text(id, value) {
  document.getElementById(id).textContent = value || "未知";
}

function compact(value) {
  return typeof value === "string" ? value.trim() : "";
}

function prettyASN(value) {
  if (typeof value === "number" || /^(?:AS)?\d+$/i.test(String(value ?? ""))) {
    return `AS${String(value).replace(/^AS/i, "")}`;
  }
  return compact(value);
}

function displayMap(latitude, longitude) {
  const located = Number.isFinite(latitude) && Math.abs(latitude) <= 90
    && Number.isFinite(longitude) && Math.abs(longitude) <= 180;
  elements.map.dataset.located = String(located);
  elements["map-empty"].hidden = located;
  if (!located) {
    elements["map-empty"].textContent = "位置数据不可用";
    return;
  }

  elements.map.style.setProperty("--map-x", `${(longitude + 180) / 3.6}%`);
  elements.map.style.setProperty("--map-y", `${(90 - latitude) / 1.8}%`);
}

const riskChecks = [
  { key: "is_proxy", label: "代理", icon: "⇄" },
  { key: "is_vpn", label: "VPN", icon: "◇" },
  { key: "is_tor", label: "Tor 出口", icon: "◉" },
  { key: "is_datacenter", label: "机房 IP", icon: "▤" },
  { label: "滥用记录", icon: "⚑" },
  { label: "风险名单", icon: "⊘" },
  { label: "爬虫", icon: "⌘" }
];

function displayRisk(risk = {}, security = {}, status = "评分未提供") {
  const checks = {
    is_proxy: security.proxy,
    is_vpn: security.vpn,
    is_tor: security.tor,
    is_datacenter: security.hosting,
    ...risk
  };
  const providerScore = Number.isFinite(risk.risk_score) ? risk.risk_score : null;
  const attributeScore = [
    checks.is_tor === true ? 85 : 0,
    checks.is_proxy === true ? 55 : 0,
    checks.is_vpn === true ? 35 : 0,
    checks.is_datacenter === true ? 10 : 0,
    risk.is_mobile === true ? 3 : 0
  ].reduce((highest, value) => Math.max(highest, value), 0);
  // IPQuery's zero means that provider found no listed risk signal. PureIP
  // also scores network attributes, so a datacenter/anycast classification
  // must not remain at zero in the composite display.
  const score = providerScore === null ? (attributeScore || null) : Math.max(providerScore, attributeScore);
  const hasScore = Number.isFinite(score) && score >= 0 && score <= 100;
  const bucket = hasScore ? Math.min(9, Math.floor(score / 10)) : -1;
  elements["risk-score"].textContent = hasScore ? score : "—";
  elements["risk-unit"].hidden = !hasScore;
  elements["risk-source"].textContent = hasScore ? "ProxyCat 综合风险估算" : status;
  Array.from(elements["risk-scale"].children).forEach((segment, index) => {
    segment.classList.toggle("active", index === bucket);
  });
  elements["risk-flags"].replaceChildren(...riskChecks.map(({ key, label, icon }) => {
    const value = key ? checks[key] : undefined;
    const item = document.createElement("li");
    item.className = "signal-card";
    item.dataset.state = value === true ? "flagged" : value === false ? "clear" : "unknown";
    const symbol = document.createElement("span");
    symbol.className = "signal-symbol";
    symbol.setAttribute("aria-hidden", "true");
    symbol.textContent = icon;
    const name = document.createElement("strong");
    name.textContent = label;
    const result = document.createElement("span");
    result.className = "signal-result";
    result.textContent = value === true ? "已命中" : value === false ? "未命中" : "未检测";
    item.append(symbol, name, result);
    return item;
  }));
  return riskChecks.filter(({ key }) => key && checks[key] === true).map(({ label }) => label);
}

async function loadRisk(address, generation, data) {
  let risk;
  let status = "评分未提供";
  const controller = new AbortController();
  const timeout = window.setTimeout(() => controller.abort(), 6500);
  try {
    const response = await fetch(`https://api.ipquery.io/${encodeURIComponent(address)}?format=json`, {
      credentials: "omit",
      signal: controller.signal
    });
    if (!response.ok) throw new Error("Risk lookup failed");
    const result = await response.json();
    risk = result?.risk;
  } catch {
    status = "风险服务暂不可用";
  } finally {
    window.clearTimeout(timeout);
  }
  if (generation !== lookupGeneration) return;
  const labels = displayRisk(risk, data.security, status);
  if (risk?.is_mobile === true) labels.push("移动网络");
  text("network-type", labels.join(" · ") || data.connection?.type || "未分类");
}

function renderReport(data, generation) {
  if (generation !== lookupGeneration) return;
  if (!data || data.success === false) {
    throw new Error(data?.message || data?.reason || "数据源没有返回查询结果。");
  }

  const address = compact(data.ip);
  text("provider", data.provider);
  if (!address) throw new Error("数据源返回了不完整的 IP 结果。");
  elements["ip-address"].textContent = address;
  elements["copy-ip"].disabled = false;
  elements["address-family"].textContent = data.type || (address.includes(":") ? "IPv6" : "IPv4");
  elements["country-flag"].textContent = data.flag?.emoji || "◎";
  text("location", [data.city, data.region, data.country].filter((value, index, parts) => value && parts.indexOf(value) === index).join(", "));
  text("checked-at", `检查于 ${new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" })}`);
  text("isp", data.connection?.isp || data.connection?.org);
  const asn = prettyASN(data.connection?.asn);
  const org = compact(data.connection?.org);
  text("asn", asn);
  text("asn-org", org);
  const traffic = elements["asn-traffic"];
  traffic.hidden = !/^AS[1-9]\d*$/.test(asn);
  if (!traffic.hidden) traffic.href = `https://asnbase.com/${asn}`;
  text("timezone", data.timezone?.id || data.timezone?.utc);

  displayMap(data.latitude, data.longitude);
  text("coordinates", elements.map.dataset.located === "true"
    ? `${data.latitude.toFixed(2)}°, ${data.longitude.toFixed(2)}°`
    : "位置未返回");
  const labels = displayRisk(undefined, data.security, "正在查询评分…");
  text("network-type", labels.join(" · ") || data.connection?.type || "未分类");
  void loadRisk(address, generation, data);
  setNotice("");
}

function isIP(address) {
  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(address)) {
    return address.split(".").every(part => Number(part) <= 255 && String(Number(part)) === part);
  }
  if (!address.includes(":") || !/^[0-9a-f:.]+$/i.test(address)) return false;
  try {
    return Boolean(new URL(`https://[${address}]/`).hostname);
  } catch {
    return false;
  }
}

async function lookup(primary, address, signal) {
  try {
    const response = await fetch(primary, { signal, cache: "no-store" });
    if (!response.ok) throw new Error(`ipwho.is 返回 HTTP ${response.status}`);
    const data = await response.json();
    if (!data.success || !data.ip) throw new Error("ipwho.is 未返回 IP 信息");
    return { ...data, provider: "ipwho.is" };
  } catch (error) {
    if (signal.aborted) throw error;
  }

  const path = address ? `${encodeURIComponent(address)}/json` : "json";
  const response = await fetch(`https://ipinfo.io/${path}`, { signal, cache: "no-store" });
  if (!response.ok) throw new Error(`备用数据源 IPinfo 返回 HTTP ${response.status}。`);
  const data = await response.json();
  const [latitude, longitude] = data.loc?.split(",").map(Number) ?? [];
  const [, asn, org] = (data.org || "").match(/^(AS\d+)\s+(.+)$/) || [];
  return {
    ip: data.ip, city: data.city, region: data.region, country: data.country,
    latitude, longitude, timezone: { id: data.timezone },
    connection: { asn, org }, provider: "IPinfo"
  };
}

async function queryIP(value, current = false) {
  const address = value.trim();
  if (!current && !address) {
    setNotice("输入公网 IP 地址后再查询。", "warning");
    elements["ip-input"].focus();
    return;
  }

  if (!current && !isIP(address)) {
    setNotice("请输入有效的 IPv4 或 IPv6 地址。", "warning");
    elements["ip-input"].focus();
    return;
  }

  const generation = ++lookupGeneration;
  elements["lookup-submit"].disabled = true;
  elements["my-ip"].disabled = true;
  elements["ip-address"].innerHTML = '正在检查<span class="loading-caret">_</span>';
  elements["copy-ip"].disabled = true;
  elements["address-family"].textContent = "LOOKUP";
  setNotice(current ? "正在查询此浏览器的公网出口…" : "正在查询 IP 信息…", "info");

  const endpoint = current || !address ? "https://ipwho.is/" : `https://ipwho.is/${encodeURIComponent(address)}`;
  const controller = new AbortController();
  const timeout = window.setTimeout(() => controller.abort(), 12000);
  try {
    const data = await lookup(endpoint, current ? "" : address, controller.signal);
    renderReport(data, generation);
  } catch (error) {
    if (generation !== lookupGeneration) return;
    const message = error.name === "AbortError" ? "IP 查询超时。" : error.message || "暂时无法读取 IP 数据。";
    setNotice(`${message} 检查网络后重试。`, "error");
    elements["ip-address"].textContent = "查询失败";
    elements["address-family"].textContent = "查询失败";
    for (const id of ["location", "checked-at", "isp", "asn", "asn-org", "network-type", "timezone", "provider", "coordinates"]) text(id, "—");
    elements["asn-traffic"].hidden = true;
    displayRisk(undefined, undefined, "评分未提供");
    displayMap();
  } finally {
    window.clearTimeout(timeout);
    if (generation === lookupGeneration) {
      elements["lookup-submit"].disabled = false;
      elements["my-ip"].disabled = false;
    }
  }
}

function renderServiceRows(results = {}) {
  elements["service-rows"].innerHTML = services.map(service => {
    const result = results[service.host];
    const state = !result ? "pending" : result.state;
    const label = !result ? "等待测试" : result.label;
    const elapsed = result ? `${result.elapsed} ms` : "—";
    return `<div class="connectivity-row" role="row" data-state="${state}">
      <span class="service-name" role="cell"><i class="service-dot"></i>${service.name}<small>${service.host}</small></span>
      <span class="service-type" role="cell">${service.type}</span>
      <strong class="service-result" role="cell">${label}</strong>
      <span class="service-latency" role="cell">${elapsed}</span>
    </div>`;
  }).join("");
}

async function probe(service) {
  const startedAt = performance.now();
  const controller = new AbortController();
  const timeout = window.setTimeout(() => controller.abort(), 6500);
  try {
    const response = await fetch(service.url, {
      mode: "no-cors", credentials: "omit", cache: "no-store", signal: controller.signal, referrerPolicy: "no-referrer"
    });
    return {
      state: "up", label: response.type === "opaque" ? "收到响应" : `HTTP ${response.status}`,
      elapsed: Math.round(performance.now() - startedAt)
    };
  } catch {
    return {
      state: "down", label: controller.signal.aborted ? "超时" : "请求未完成",
      elapsed: Math.round(performance.now() - startedAt)
    };
  } finally {
    window.clearTimeout(timeout);
  }
}

async function runConnectivity() {
  elements["test-connectivity"].disabled = true;
  elements["test-connectivity"].innerHTML = '测试中 <span class="spinner">↻</span>';
  const results = {};
  renderServiceRows(results);
  await Promise.all(services.map(async service => {
    results[service.host] = await probe(service);
    renderServiceRows(results);
  }));
  elements["test-connectivity"].disabled = false;
  elements["test-connectivity"].innerHTML = '重新测试 <span>↻</span>';
}

elements["lookup-form"].addEventListener("submit", event => {
  event.preventDefault();
  queryIP(elements["ip-input"].value, false);
});
elements["my-ip"].addEventListener("click", () => {
  elements["ip-input"].value = "";
  queryIP("", true);
});
elements["test-connectivity"].addEventListener("click", runConnectivity);
elements["copy-ip"].addEventListener("click", async () => {
  const address = elements["ip-address"].textContent.trim();
  if (!address || address === "查询失败") return;
  try {
    await navigator.clipboard.writeText(address);
    showToast("IP 地址已复制");
  } catch {
    showToast("无法访问剪贴板");
  }
});

renderServiceRows();

displayRisk(undefined, undefined, "等待查询");
document.querySelector('a[href="#risk-help"]').addEventListener("click", () => {
  document.getElementById("risk-help").open = true;
});

const form = document.getElementById("add-form");
const formError = document.getElementById("form-error");
const sitesBody = document.getElementById("sites-body");
const sitesTable = document.getElementById("sites-table");
const empty = document.getElementById("empty");
const healthEl = document.getElementById("health");
const historyCard = document.getElementById("history-card");
const historyBody = document.getElementById("history-body");
const historyTitle = document.getElementById("history-title");

let selectedSiteId = null;

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  hideError();

  const url = document.getElementById("url").value.trim();
  const interval = Number(document.getElementById("interval").value);

  try {
    const res = await fetch("/api/sites", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ url, interval_seconds: interval }),
    });
    const data = await res.json();
    if (!res.ok) {
      throw new Error(data.error || "не удалось добавить сайт");
    }
    form.reset();
    document.getElementById("interval").value = "30";
    await loadSites();
  } catch (err) {
    showError(err.message);
  }
});

document.getElementById("refresh").addEventListener("click", () => {
  loadSites();
  if (selectedSiteId) loadHistory(selectedSiteId);
});

document.getElementById("close-history").addEventListener("click", () => {
  selectedSiteId = null;
  historyCard.hidden = true;
});

async function loadHealth() {
  try {
    const res = await fetch("/healthz");
    healthEl.textContent = res.ok ? "сервис доступен" : "сервис недоступен";
    healthEl.className = "health " + (res.ok ? "ok" : "bad");
  } catch {
    healthEl.textContent = "сервис недоступен";
    healthEl.className = "health bad";
  }
}

async function loadSites() {
  const res = await fetch("/api/sites");
  const sites = await res.json();
  sitesBody.innerHTML = "";

  if (!sites.length) {
    empty.hidden = false;
    sitesTable.hidden = true;
    return;
  }

  empty.hidden = true;
  sitesTable.hidden = false;

  for (const site of sites) {
    const tr = document.createElement("tr");
    tr.innerHTML = `
      <td><span class="badge ${escapeHtml(site.current_status)}">${escapeHtml(site.current_status)}</span></td>
      <td><a href="${escapeAttr(site.url)}" target="_blank" rel="noreferrer">${escapeHtml(site.url)}</a></td>
      <td>${site.interval_seconds} с</td>
      <td>${formatTime(site.last_checked_at)}</td>
      <td class="row-actions">
        <button type="button" class="ghost" data-history="${site.id}">История</button>
        <button type="button" class="ghost" data-delete="${site.id}">Удалить</button>
      </td>
    `;
    sitesBody.appendChild(tr);
  }
}

async function loadHistory(siteId) {
  selectedSiteId = siteId;
  const res = await fetch(`/api/sites/${siteId}/checks?limit=20`);
  if (!res.ok) {
    selectedSiteId = null;
    historyCard.hidden = true;
    return;
  }
  const checks = await res.json();
  historyTitle.textContent = `История проверок #${siteId}`;
  historyBody.innerHTML = checks.map((check) => `
    <tr>
      <td>${formatTime(check.checked_at)}</td>
      <td>${check.success ? "успех" : "ошибка"}</td>
      <td>${check.status_code ?? "—"}</td>
      <td>${check.latency_ms} мс</td>
      <td>${escapeHtml(check.error || "—")}</td>
    </tr>
  `).join("") || `<tr><td colspan="5">Проверок ещё не было</td></tr>`;
  historyCard.hidden = false;
}

sitesBody.addEventListener("click", async (event) => {
  const historyId = event.target.dataset.history;
  const deleteId = event.target.dataset.delete;
  if (historyId) {
    await loadHistory(historyId);
  }
  if (deleteId && confirm("Удалить этот сайт?")) {
    await fetch(`/api/sites/${deleteId}`, { method: "DELETE" });
    if (String(selectedSiteId) === String(deleteId)) {
      selectedSiteId = null;
      historyCard.hidden = true;
    }
    await loadSites();
  }
});

function showError(message) {
  formError.hidden = false;
  formError.textContent = message;
}

function hideError() {
  formError.hidden = true;
  formError.textContent = "";
}

function formatTime(value) {
  if (!value) return "ещё не проверялся";
  return new Date(value).toLocaleString("ru-RU");
}

function escapeHtml(value) {
  return String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function escapeAttr(value) {
  return escapeHtml(value).replaceAll("'", "&#39;");
}

loadHealth();
loadSites();
setInterval(() => {
  loadHealth();
  loadSites();
  if (selectedSiteId) loadHistory(selectedSiteId);
}, 4000);

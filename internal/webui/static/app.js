"use strict";

const T = {
  en: {},
  "zh-TW": {
    tagline: "用 KernelSU 讓 Android Studio 模擬器（x86_64）取得 root，不必重編核心。",
    quit: "結束",
    chooseTitle: "選擇要安裝的內容",
    variant: "Root 方案",
    variantSusfs: "KernelSU Next + SUSFS（預覽版）",
    version: "版本",
    latest: "最新版",
    allowShell: "設定期間允許 adb shell 取得 root",
    allowShellHelp: "勾選後，avd-ksu 會自己安裝 ksud 和 SUSFS 模組。16 KB 分頁的映像必須勾選。結束時會再把 adb shell 的 root 關掉。",
    advanced: "進階",
    inPlace: "直接修改 SDK 的 ramdisk",
    inPlaceHelp: "這樣從 Android Studio 冷開機就有 root，但所有使用同一個系統映像的 AVD 都會受影響，SDK 更新映像時也會被蓋掉。預設 avd-ksu 會另存一份 patch 過的 ramdisk，並用它啟動模擬器。",
    avdTitle: "選擇模擬器",
    refresh: "重新整理",
    colName: "名稱", colAndroid: "Android", colSupport: "核心", colRoot: "Root", colActions: "操作",
    noAvds: "找不到模擬器。請先在 Android Studio 的 Device Manager 建立一台使用 x86_64 Google Play 系統映像的模擬器。",
    goTitle: "開始 root",
    goHelp: "avd-ksu 會 patch ramdisk、啟動模擬器、安裝管理器 App，再重開一次。完成前（約 5 分鐘）請不要操作模擬器。",
    go: "Root 選取的模擬器",
    continue: "繼續",
    cancel: "停止",
    log: "詳細記錄",
    dataDir: "patch 過的 ramdisk 存放在",
    supported: "支援", unsupported: "不支援這個核心", running: "執行中",
    rootNone: "—", rootSetup: "已設定：{0} {1}", rootInPlace: "SDK ramdisk 已 patch",
    start: "啟動", copy: "複製啟動指令", copied: "已複製", restore: "還原", susfsRemove: "移除 SUSFS",
    whyPick: "先在上面選一台模擬器。", whyUnsupported: "這台模擬器的核心沒有對應的版本。",
    whyRunning: "請先關閉這台模擬器。", why16k: "16 KB 映像需要勾選「允許 adb shell 取得 root」。",
    whyBusy: "正在進行設定。",
    confirmInPlace: "會修改 SDK 的 ramdisk.img，影響所有使用這個系統映像的 AVD。確定嗎？",
    confirmRestore: "還原 {0}？會移除 avd-ksu 的 patch（AVD 裡已安裝的管理器和資料不會被刪除）。",
    finishedOk: "完成！", finishedErr: "失敗：{0}", stopped: "已停止。",
    step_patch: "Patch ramdisk", step_boot1: "啟動模擬器", step_manager: "安裝管理器 App",
    step_open: "開啟管理器", step_ksud: "安裝 16 KB 對齊的 ksud", step_boot2: "重新啟動模擬器",
    step_verify: "檢查 root", step_susfs: "安裝 SUSFS 模組", step_boot3: "用最終的 ramdisk 重新啟動",
    loading: "讀取中…", networkErr: "無法連線到 GitHub：{0}",
  },
};
const EN = {
  latest: "Latest", supported: "Supported", unsupported: "No build for this kernel", running: "running",
  rootNone: "—", rootSetup: "Set up: {0} {1}", rootInPlace: "SDK ramdisk patched",
  start: "Start", copy: "Copy start command", copied: "Copied", restore: "Restore", susfsRemove: "Remove SUSFS",
  whyPick: "Pick an emulator above first.", whyUnsupported: "There is no build for this emulator's kernel.",
  whyRunning: "Close this emulator first.", why16k: "16 KB page images need \"Allow root for adb shell\".",
  whyBusy: "A setup is running.",
  confirmInPlace: "This changes the SDK's ramdisk.img and affects every AVD that uses this system image. Continue?",
  confirmRestore: "Restore {0}? This removes avd-ksu's patch (the manager app and data on the AVD stay).",
  finishedOk: "Done!", finishedErr: "Failed: {0}", stopped: "Stopped.",
  step_patch: "Patch the ramdisk", step_boot1: "Start the emulator", step_manager: "Install the manager app",
  step_open: "Open the manager", step_ksud: "Install the 16 KB aligned ksud", step_boot2: "Restart the emulator",
  step_verify: "Check root", step_susfs: "Install the SUSFS module", step_boot3: "Restart with the final ramdisk",
  loading: "Loading…", networkErr: "Cannot reach GitHub: {0}",
};
const lang = (navigator.languages || [navigator.language]).some(l => /^zh(-(TW|HK|Hant))?/i.test(l)) ? "zh-TW" : "en";
function t(key, ...args) {
  let s = (T[lang] && T[lang][key]) || EN[key] || key;
  args.forEach((a, i) => { s = s.replace("{" + i + "}", a); });
  return s;
}

const $ = sel => document.querySelector(sel);
let avds = [], selected = "", busy = false;

async function api(path, body) {
  const opt = body === undefined ? {} : {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  };
  const r = await fetch("/api/" + path, opt);
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error || r.statusText);
  return data;
}

function el(tag, attrs = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (v === true) e.setAttribute(k, "");
    else if (v !== false && v != null) e.setAttribute(k, v);
  }
  for (const k of kids) if (k != null) e.append(k);
  return e;
}

function showMsg(text, kind) {
  const m = $("#action-msg");
  m.textContent = text;
  m.className = "banner " + (kind || "");
  m.hidden = !text;
}

async function loadVersions() {
  const v = $("#variant").value, sel = $("#ver");
  sel.replaceChildren(el("option", { value: "" }, t("latest")));
  try {
    const vers = await api("versions?variant=" + encodeURIComponent(v));
    for (const x of vers) sel.append(el("option", { value: x.version }, x.version + (x.prerelease ? " (preview)" : "")));
  } catch (e) {
    showMsg(t("networkErr", e.message), "error");
  }
}

async function loadAVDs() {
  const q = "variant=" + encodeURIComponent($("#variant").value) + "&version=" + encodeURIComponent($("#ver").value);
  const tbody = $("#avds tbody");
  tbody.replaceChildren(el("tr", {}, el("td", { colspan: 6, class: "muted" }, t("loading"))));
  try {
    avds = await api("avds?" + q);
  } catch (e) {
    avds = [];
    showMsg(e.message, "error");
  }
  renderAVDs();
}

function renderAVDs() {
  const tbody = $("#avds tbody");
  tbody.replaceChildren();
  $("#avd-empty").hidden = avds.length > 0;
  if (!avds.some(a => a.name === selected)) selected = "";
  for (const a of avds) {
    const ok = !a.error && a.target;
    const radio = el("input", { type: "radio", name: "avd", value: a.name, "aria-label": a.name,
      checked: a.name === selected, onchange: () => { selected = a.name; updateGo(); } });
    const android = a.api ? "API " + a.api + (a.page16k ? " · 16 KB" : "") : "?";
    const support = a.error ? el("span", { class: "tag bad", title: a.error }, a.error.slice(0, 60))
      : el("span", { class: "tag " + (ok ? "ok" : "bad"), title: a.kernel }, ok ? t("supported") : t("unsupported"));
    let root = t("rootNone");
    if (a.setup) root = t("rootSetup", a.setup.variant, a.setup.version);
    else if (a.in_place) root = t("rootInPlace");
    const rootCell = el("td", {}, root, a.running ? el("span", { class: "tag warn" }, " " + t("running")) : null);
    const actions = el("div", { class: "actions" });
    if (a.setup && !a.running) actions.append(el("button", { class: "small", onclick: () => act("start", a.name) }, t("start")));
    if (a.launch) actions.append(el("button", { class: "small secondary", onclick: ev => copy(a.launch, ev.target) }, t("copy")));
    if (a.setup || a.in_place) actions.append(el("button", { class: "small secondary", onclick: () => restore(a.name) }, t("restore")));
    if (a.setup && a.setup.variant === "kernelsu-next-susfs" && a.running)
      actions.append(el("button", { class: "small secondary", onclick: () => act("susfs-remove", a.name) }, t("susfsRemove")));
    tbody.append(el("tr", { class: ok ? "" : "disabled" },
      el("td", {}, radio), el("td", {}, el("strong", {}, a.name)), el("td", {}, android),
      el("td", {}, support, el("div", { class: "muted" }, el("small", {}, a.kernel || ""))), rootCell, el("td", {}, actions)));
  }
  updateGo();
}

function updateGo() {
  const a = avds.find(x => x.name === selected);
  let why = "";
  if (busy) why = t("whyBusy");
  else if (!a) why = t("whyPick");
  else if (!a.target) why = t("whyUnsupported");
  else if (a.running) why = t("whyRunning");
  else if (a.page16k && $("#variant").value !== "kernelsu" && !$("#allow-shell").checked) why = t("why16k");
  $("#go").disabled = !!why;
  $("#go-why").textContent = why;
}

async function act(what, name) {
  showMsg("");
  try {
    const r = await api(what, { avd: name });
    if (r.message) showMsg(r.message, "ok");
  } catch (e) {
    showMsg(e.message, "error");
  }
  setTimeout(loadAVDs, what === "start" ? 3000 : 300);
}

async function restore(name) {
  if (!confirm(t("confirmRestore", name))) return;
  act("restore", name);
}

async function copy(text, btn) {
  try {
    await navigator.clipboard.writeText(text);
    const old = btn.textContent;
    btn.textContent = t("copied");
    setTimeout(() => { btn.textContent = old; }, 1500);
  } catch (e) {
    showMsg(text, "");
  }
}

// ---- setup progress
const stepEls = {};
function stepItem(id) {
  if (!stepEls[id]) {
    stepEls[id] = el("li", {}, el("span", { class: "label" }, t("step_" + id)));
    $("#steps").append(stepEls[id]);
  }
  return stepEls[id];
}

function onMessage(m) {
  if (m.kind === "log") {
    const log = $("#log");
    const atEnd = log.scrollTop + log.clientHeight >= log.scrollHeight - 4;
    log.append(m.line + "\n");
    if (atEnd) log.scrollTop = log.scrollHeight;
    return;
  }
  if (m.kind === "event") {
    const e = m.event;
    if (e.step === "finish") { showResult(e.message, "ok"); return; }
    const li = stepItem(e.step);
    if (e.step === "prepare") li.querySelector(".label").textContent = e.message;
    li.className = e.status;
    li.querySelector(".err")?.remove();
    if (e.status === "failed") li.append(el("span", { class: "err" }, e.message));
    if (e.status === "waiting") {
      $("#wait-msg").textContent = e.message;
      $("#wait").hidden = false;
    } else if (e.step === "susfs") {
      $("#wait").hidden = true;
    }
    return;
  }
  if (m.kind === "end") {
    busy = false;
    $("#cancel").hidden = true;
    $("#wait").hidden = true;
    if (m.error) showResult(m.error === "stopped" ? t("stopped") : t("finishedErr", m.error), "error");
    loadAVDs();
  }
}

function showResult(text, kind) {
  const r = $("#result");
  r.textContent = (kind === "ok" ? t("finishedOk") + " " : "") + text;
  r.className = "banner " + kind;
  r.hidden = false;
}

function follow() {
  const es = new EventSource("/api/events");
  es.onmessage = ev => {
    const m = JSON.parse(ev.data);
    onMessage(m);
    if (m.kind === "end") es.close();
  };
  es.addEventListener("idle", () => es.close());
  es.onerror = () => { es.close(); if (busy) setTimeout(follow, 2000); };
}

function resetProgress() {
  $("#steps").replaceChildren();
  for (const k of Object.keys(stepEls)) delete stepEls[k];
  $("#log").textContent = "";
  $("#result").hidden = true;
  $("#wait").hidden = true;
  $("#progress").hidden = false;
  $("#cancel").hidden = false;
}

async function go() {
  const inPlace = $("#in-place").checked;
  if (inPlace && !confirm(t("confirmInPlace"))) return;
  showMsg("");
  resetProgress();
  busy = true;
  updateGo();
  try {
    await api("setup", { AVD: selected, Variant: $("#variant").value, Version: $("#ver").value,
      AllowShell: $("#allow-shell").checked, InPlace: inPlace });
    follow();
  } catch (e) {
    busy = false;
    showResult(t("finishedErr", e.message), "error");
    updateGo();
  }
}

async function init() {
  document.documentElement.lang = lang;
  if (lang !== "en") document.querySelectorAll("[data-i18n]").forEach(e => {
    const s = T[lang][e.dataset.i18n];
    if (s) e.textContent = s;
  });
  const info = await api("info");
  $("#version").textContent = info.version;
  $("#data-dir").textContent = info.data;
  if (info.sdk_error) { $("#sdk-error").textContent = info.sdk_error; $("#sdk-error").hidden = false; }
  $("#variant").addEventListener("change", async () => { await loadVersions(); loadAVDs(); });
  $("#ver").addEventListener("change", loadAVDs);
  $("#allow-shell").addEventListener("change", updateGo);
  $("#refresh").addEventListener("click", loadAVDs);
  $("#go").addEventListener("click", go);
  $("#continue").addEventListener("click", () => { $("#wait").hidden = true; api("continue", {}); });
  $("#cancel").addEventListener("click", () => api("cancel", {}));
  $("#quit").addEventListener("click", async () => {
    await api("quit", {}).catch(() => {});
    document.body.replaceChildren(el("main", {}, el("p", {}, lang === "en" ? "avd-ksu has quit. You can close this tab." : "avd-ksu 已結束，可以關閉這個分頁。")));
  });
  // A setup started earlier (page reloaded): show it.
  resetProgress();
  $("#progress").hidden = true;
  const es = new EventSource("/api/events");
  es.onmessage = ev => {
    $("#progress").hidden = false;
    busy = true;
    const m = JSON.parse(ev.data);
    onMessage(m);
    if (m.kind === "end") es.close();
  };
  es.addEventListener("idle", () => es.close());
  es.onerror = () => es.close();
  await loadVersions();
  loadAVDs();
}

init();

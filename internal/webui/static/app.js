"use strict";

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
function t(key, ...args) {
  let s = EN[key] || key;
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
  if (!r.ok) {
    const err = new Error(data.error || r.statusText);
    err.log = data.log;
    throw err;
  }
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
    logBlock(r.log);
    if (r.message) showMsg(r.message, "ok");
  } catch (e) {
    logBlock(e.log);
    appendLog("# " + what + " " + name + " failed: " + e.message);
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

// ---- command log
function appendLog(line) {
  const log = $("#log");
  $("#log-empty")?.remove();
  const atEnd = log.scrollTop + log.clientHeight >= log.scrollHeight - 4;
  let cls = "";
  if (line.startsWith("$ ")) cls = "cmd";
  else if (line.startsWith("#")) cls = "note";
  else if (/^  \(exit status|^error:|failed/i.test(line)) cls = "bad";
  log.append(el("span", cls ? { class: cls } : {}, line + "\n"));
  if (atEnd) log.scrollTop = log.scrollHeight;
}

function logBlock(text) {
  if (text) text.split("\n").forEach(appendLog);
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
    appendLog(m.line);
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
  r.textContent = text;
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
  appendLog("# setup " + selected + ": " + $("#variant").value + " " + ($("#ver").value || "latest") +
    ($("#allow-shell").checked ? ", root for adb shell during setup" : "") + (inPlace ? ", SDK ramdisk patched in place" : ""));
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
    document.body.replaceChildren(el("main", {}, el("p", {}, "avd-ksu has quit. You can close this tab.")));
  });
  $("#log-copy").addEventListener("click", ev => copy($("#log").textContent, ev.target));
  $("#log-clear").addEventListener("click", () => {
    $("#log").replaceChildren(el("span", { id: "log-empty", class: "muted" }, "Nothing has run yet."));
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

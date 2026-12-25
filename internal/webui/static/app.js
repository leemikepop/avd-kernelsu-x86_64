"use strict";

const SUSFS = "kernelsu-next-susfs";
const PRODUCTS = { "kernelsu": "KernelSU", "kernelsu-next": "KernelSU Next", [SUSFS]: "KernelSU Next + SUSFS" };
const ANDROID = { 33: 13, 34: 14, 35: 15, 36: 16, 37: 17 };

const NEW = "+"; // the "new emulator" entry of the emulator menu; not a valid AVD name

const $ = sel => document.querySelector(sel);
let info = {}, text = {}, english = {};
let avds = [], versions = [], releaseError = "";
let busy = false, changing = false, offline = "", loaded = false;
let run = { avd: "", kind: "root" }; // what the progress panel shows
let images = null, lastAvd = "";

// ---- language
function t(key, ...args) {
  return (text[key] || english[key] || key).replace(/\{(\d)\}/g, (m, i) => args[i] ?? m);
}

// A cookie, not localStorage: every run uses another port, and only cookies are shared across ports.
function savedLang() { return (document.cookie.match(/(?:^|; )avd_ksu_lang=([^;]+)/) || [])[1]; }

function pickLang() {
  const codes = info.languages.map(l => l.code);
  for (const want of [savedLang(), ...navigator.languages]) {
    if (!want) continue;
    const hit = codes.find(c => c === want) || codes.find(c => c.split("-")[0] === want.split("-")[0]);
    if (hit) return hit;
  }
  return "en";
}

async function setLang(code) {
  text = await (await fetch("/i18n/" + code + ".json")).json();
  document.documentElement.lang = code;
  $("#lang").value = code;
  for (const e of document.querySelectorAll("[data-i18n]")) e.textContent = t(e.dataset.i18n);
  for (const e of document.querySelectorAll("[data-step]")) e.textContent = t("step_" + e.dataset.step);
  if (busy) $("#progress-title").textContent = runTitle();
}

// ---- helpers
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
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  e.append(...kids);
  return e;
}

function banner(box, message, kind) {
  box.replaceChildren(message);
  box.className = "banner " + kind;
  box.hidden = !message;
}

const notice = (message, kind = "error") => banner($("#notice"), message, kind);
const current = () => avds.find(a => a.name === $("#avd").value);
const isRooted = a => !!a && (!!a.setup || a.in_place);

// Same choice as the tool: the newest stable version, or the newest preview if there is no stable one.
const latest = () => versions.find(v => !v.prerelease) || versions[0];

// ---- data
let versionsAsk = 0;
async function loadVersions() {
  const ask = ++versionsAsk, variant = $("#variant").value;
  versions = [];
  offline = "";
  render();
  try {
    const got = await api("versions?variant=" + encodeURIComponent(variant));
    if (ask === versionsAsk) versions = got;
  } catch (e) {
    if (ask === versionsAsk) offline = e.message;
  }
  if (ask !== versionsAsk) return;
  renderVersions();
  await loadAVDs();
}

let avdsAsk = 0;
async function loadAVDs() {
  const ask = ++avdsAsk;
  const q = "variant=" + encodeURIComponent($("#variant").value) + "&version=" + encodeURIComponent($("#ver").value);
  try {
    const r = await api("avds?" + q);
    if (ask !== avdsAsk) return; // a newer choice is loading
    avds = r.avds;
    releaseError = r.release_error;
    loaded = true;
  } catch (e) {
    if (ask === avdsAsk && !info.sdk_error) notice(e.message);
    return;
  }
  renderAVDs();
  render();
}

// ---- drawing
function fill(sel, options, value) {
  const same = sel.options.length === options.length &&
    options.every(([v, label], i) => sel.options[i].value === v && sel.options[i].textContent === label);
  if (!same) sel.replaceChildren(...options.map(([v, label]) => el("option", { value: v }, label))); // keeps an open menu open
  if (options.some(([v]) => v === value)) sel.value = value;
}

function avdLabel(a) {
  const android = ANDROID[parseInt(a.api, 10)];
  return a.name + (android ? " · Android " + android : "") + (isRooted(a) ? " · " + t("rootedTag") : "");
}

function renderAVDs() { fill($("#avd"), [...avds.map(a => [a.name, avdLabel(a)]), [NEW, t("newAvd")]], $("#avd").value); }

function renderVariants() {
  fill($("#variant"), info.variants.map(v => [v, PRODUCTS[v] + (v === SUSFS ? " (" + t("preview") + ")" : "")]), $("#variant").value);
}

function renderVersions() {
  const l = latest();
  fill($("#ver"), [["", l ? t("latest") + " (" + l.version + ")" : t("latest")],
    ...versions.filter(v => v !== l).map(v => [v.version, v.version])], $("#ver").value);
}

// Why the chosen emulator cannot be rooted now, "" if it can.
function problem(a) {
  if (!a) return t("loading");
  if (a.error) return t("badAvd", a.error);
  if (a.running) return t("running");
  if (offline || releaseError) return t("offline", offline || releaseError);
  if (!versions.length) return t("loading");
  if (!a.target) return t("unsupported", a.kernel);
  return "";
}

function render() {
  if (info.sdk_error) { notice(t("noSdk", info.sdk_error)); $("#main").hidden = true; return; }
  $("#main").hidden = busy || !$("#progress").hidden;
  const a = current(), rooted = isRooted(a) && !changing;
  $("#avd").disabled = !loaded;
  const creating = $("#avd").value === NEW;
  $("#create").hidden = !creating;
  if (creating) {
    $("#rooted").hidden = $("#install").hidden = true;
    renderCreate();
    return;
  }
  $("#rooted").hidden = !rooted;
  $("#install").hidden = rooted;
  $("#back").hidden = !isRooted(a);

  if (rooted) {
    const s = a.setup, l = latest();
    $("#installed").textContent = s ? t("installed", PRODUCTS[s.variant] || s.variant, s.version) : t("installedImage");
    const newer = s && l && $("#variant").value === s.variant && l.version !== s.version;
    $("#change").textContent = newer ? t("update", l.version) : t("reinstall");
    $("#start").disabled = !!a.running;
    $("#start-hint").textContent = a.running ? t("runningRooted") : a.launch ? t("startHint") : "";
    $("#restore").disabled = !!a.running;
    $("#change").disabled = $("#reset").disabled = !!a.running;
    $("#reset").hidden = !s;
    $("#launch").hidden = !a.launch;
    // render runs every few seconds: leave the text alone so a selection in it survives.
    if ($("#command").textContent !== (a.launch || "")) $("#command").textContent = a.launch || "";
    return;
  }
  const why = problem(a), shell = a && ($("#variant").value === SUSFS ||
    a.page16k && $("#variant").value.startsWith("kernelsu-next"));
  $("#go").disabled = !!why;
  $("#go-hint").textContent = why || t(shell ? "goHintShell" : "goHint");
  $("#go-hint").classList.toggle("bad", !!why && why !== t("loading"));
  if (offline || releaseError) {
    const b = el("button", { class: "link" }, t("retry"));
    b.addEventListener("click", loadVersions);
    $("#go-hint").append(" ", b);
  }
}

const gb = bytes => (bytes / 1e9).toFixed(1);
const chosenImage = () => images?.images?.find(i => i.package === $("#image").value);
const androidName = i => "Android " + (ANDROID[parseInt(i.api, 10)] || i.api);

async function loadImages() {
  images = null;
  render();
  try {
    images = await api("images?variant=" + encodeURIComponent($("#variant").value));
  } catch (e) {
    images = { error: e.message };
  }
  renderImages();
  suggestName();
  render();
}

function renderImages() {
  fill($("#image"), (images?.images || []).map(i => [i.package, androidName(i) + " (API " + i.api + (i.page16k ? ", 16 KB" : "") + ")" +
    (i.installed ? "" : " · " + t("download", gb(i.size)))]), $("#image").value);
}

const taken = name => avds.some(a => a.name.toLowerCase() === name.toLowerCase());

function suggestName() {
  const i = chosenImage();
  if (!i || $("#name").dataset.typed) return;
  const base = "Android" + (ANDROID[parseInt(i.api, 10)] || i.api) + (i.page16k ? "-16K" : "");
  let name = base;
  for (let n = 2; taken(name); n++) name = base + "-" + n;
  $("#name").value = name;
}

function renderCreate() {
  const i = chosenImage(), name = $("#name").value, license = i?.license;
  $("#create-back").hidden = !avds.length;
  $("#license").hidden = !license;
  if (license && $("#license-text").dataset.id !== license) {
    $("#license-text").dataset.id = license;
    $("#license-text").textContent = images.licenses[license];
    $("#accept").checked = false;
  }
  let why = "";
  if (!images) why = t("images");
  else if (images.problem) why = t(images.problem);
  else if (images.error && !images.images?.length) why = t("imagesOffline", images.error);
  else if (!i) why = t("noImages");
  else if (!$("#name").checkValidity() || !name) why = t("badName");
  else if (taken(name)) why = t("nameTaken");
  else if (license && !$("#accept").checked) why = t("needAccept");
  $("#image").disabled = $("#name").disabled = !i;
  $("#make").disabled = !!why;
  $("#create-hint").textContent = why || (i.installed ? t("createHint") : t("createHintDownload", gb(i.size)));
  $("#create-hint").classList.toggle("bad", !!why && !!images && why !== t("needAccept"));
}

// Another emulator was chosen: offer what it already has first.
function avdChanged() {
  changing = false;
  notice("");
  $("#wipe").checked = false;
  if ($("#avd").value === NEW) {
    delete $("#name").dataset.typed;
    loadImages();
    return;
  }
  lastAvd = $("#avd").value;
  const v = current()?.setup?.variant;
  if (v && info.variants.includes(v) && v !== $("#variant").value) {
    $("#variant").value = v;
    $("#ver").value = "";
    loadVersions();
  } else {
    render();
  }
}

// ---- log
function appendLog(line) {
  const log = $("#log"), atEnd = log.scrollTop + log.clientHeight >= log.scrollHeight - 4;
  let cls = "";
  if (line.startsWith("$ ")) cls = "cmd";
  else if (line.startsWith("#")) cls = "muted";
  else if (/^  \(exit status|^error:|failed/i.test(line)) cls = "bad";
  log.append(el("span", { class: cls }, line + "\n"));
  if (atEnd) log.scrollTop = log.scrollHeight;
}

const logBlock = lines => { if (lines) lines.split("\n").forEach(appendLog); };

async function copy(value, btn) {
  await navigator.clipboard.writeText(value);
  const old = btn.dataset.i18n;
  btn.textContent = t("copied");
  setTimeout(() => { btn.textContent = t(old); }, 1500);
}

// ---- actions
async function act(what, done) {
  const name = $("#avd").value;
  notice("");
  try {
    logBlock((await api(what, { avd: name })).log);
    notice(t(done, name), "ok");
  } catch (e) {
    appendLog("error: " + e.message);
    notice(e.message);
  }
  loadAVDs();
}

// ---- setup
const runTitle = () => t(run.kind === "create" ? "creating" : "rooting", run.avd);

function openProgress(name, kind) {
  busy = true;
  run = { avd: name, kind };
  $("#steps").replaceChildren();
  $("#progress-title").textContent = runTitle();
  $("#result").hidden = $("#done").hidden = true;
  $("#progress").hidden = $("#cancel").hidden = false;
  $("#cancel").disabled = false;
  render();
}

function onMessage(m) {
  if (m.kind === "log") {
    appendLog(m.line);
  } else if (m.kind === "event" && m.event.step !== "finish") {
    const e = m.event;
    let li = document.getElementById("step-" + e.step);
    if (!li) {
      li = el("li", { id: "step-" + e.step }, el("span", { "data-step": e.step }, t("step_" + e.step)));
      $("#steps").append(li);
    }
    li.className = e.status;
    // Only the download reports how far it is.
    if (e.step === "image") li.dataset.progress = e.status === "running" ? e.message : "";
  } else if (m.kind === "end") {
    endProgress(m.error);
  }
}

function endProgress(error) {
  busy = false;
  $("#cancel").hidden = true;
  $("#done").hidden = false;
  $("#progress-title").textContent = run.avd;
  $("#done").dataset.i18n = error ? "back" : "ok"; // setLang redraws it from this key
  $("#done").textContent = t($("#done").dataset.i18n);
  const box = $("#result");
  if (!error && run.kind === "create") {
    $("#progress").hidden = true;
    loadAVDs().then(() => { // go on with the new emulator
      $("#avd").value = run.avd;
      avdChanged();
      notice(t("created", run.avd), "ok");
    });
    return;
  }
  if (!error) {
    banner(box, t("success", run.avd), "ok");
    if (!$("#in-place").checked) box.append(el("br"), t("startHint"));
  } else if (error === "stopped") {
    banner(box, t("stopped"), "");
  } else {
    banner(box, t(run.kind === "create" ? "createFailed" : "failed", error), "error");
    $("#log-box").open = true;
  }
  loadAVDs();
}

function follow() {
  const es = new EventSource("/api/events");
  let first = true;
  es.onmessage = ev => {
    if (first) { $("#log").replaceChildren(); first = false; } // the stream always starts from the beginning
    const m = JSON.parse(ev.data);
    if (m.kind === "end") es.close();
    onMessage(m);
  };
  es.addEventListener("idle", () => es.close());
  es.onerror = () => { es.close(); if (busy) setTimeout(follow, 2000); };
}

async function begin(path, name, kind, body) {
  notice("");
  openProgress(name, kind);
  try {
    await api(path, body);
    follow();
  } catch (e) {
    endProgress(e.message);
  }
}

function go() {
  const inPlace = $("#in-place").checked, wipe = $("#wipe").checked, name = $("#avd").value;
  if (inPlace && !confirm(t("confirmInPlace"))) return;
  if (wipe && !confirm(t("confirmWipe", name))) return;
  begin("setup", name, "root", { AVD: name, Variant: $("#variant").value, Version: $("#ver").value, InPlace: inPlace, Wipe: wipe });
}

// Erase the data and install the same build again: wiping alone would leave a patched ramdisk
// without its manager app.
function reset() {
  const { name, setup: s } = current();
  if (!confirm(t("confirmReset", name, PRODUCTS[s.variant] + " " + s.version))) return;
  $("#in-place").checked = s.in_place;
  begin("setup", name, "root", { AVD: name, Variant: s.variant, Version: s.version, InPlace: s.in_place, Wipe: true });
}

function create(ev) {
  ev.preventDefault();
  const name = $("#name").value;
  begin("create", name, "create", { Name: name, Package: $("#image").value, AcceptLicense: !$("#license").hidden && $("#accept").checked });
}

// ---- start
async function init() {
  [info, english] = await Promise.all([api("info"), fetch("/i18n/en.json").then(r => r.json())]);
  $("#version").textContent = info.version;
  fill($("#lang"), info.languages.map(l => [l.code, l.name]));
  await setLang(pickLang());
  renderVariants();
  renderVersions();

  $("#lang").addEventListener("change", async ev => {
    document.cookie = "avd_ksu_lang=" + ev.target.value + "; path=/; max-age=31536000; samesite=strict";
    await setLang(ev.target.value);
    notice("");
    renderVariants();
    renderVersions();
    renderAVDs();
    renderImages();
    render();
  });
  $("#avd").addEventListener("change", avdChanged);
  $("#variant").addEventListener("change", () => { $("#ver").value = ""; loadVersions(); });
  $("#ver").addEventListener("change", loadAVDs);
  $("#change").addEventListener("click", () => { changing = true; notice(""); render(); });
  $("#back").addEventListener("click", () => { avdChanged(); });
  $("#start").addEventListener("click", () => act("start", "starting"));
  $("#restore").addEventListener("click", () => {
    if (confirm(t("confirmRestore", $("#avd").value))) act("restore", "restored");
  });
  $("#copy").addEventListener("click", ev => copy(current().launch, ev.target));
  $("#go").addEventListener("click", go);
  $("#reset").addEventListener("click", reset);
  $("#create").addEventListener("submit", create);
  $("#create-back").addEventListener("click", () => { $("#avd").value = lastAvd || avds[0].name; avdChanged(); });
  $("#image").addEventListener("change", () => { suggestName(); render(); });
  $("#name").addEventListener("input", ev => { ev.target.dataset.typed = "1"; render(); });
  $("#accept").addEventListener("change", render);
  $("#cancel").addEventListener("click", ev => { ev.target.disabled = true; api("cancel", {}); });
  $("#done").addEventListener("click", () => { $("#progress").hidden = true; avdChanged(); });
  $("#log-copy").addEventListener("click", ev => copy($("#log").textContent, ev.target));
  $("#quit").addEventListener("click", async () => {
    await api("quit", {}).catch(() => {});
    busy = true; // no more polling
    document.body.replaceChildren(el("main", {}, el("p", {}, t("quitDone"))));
  });

  if (info.busy) { openProgress(info.busy, info.busy_kind); follow(); } // the page was reloaded during a setup
  await loadVersions();
  if (!busy) avdChanged();
  // Notice emulators being opened, closed or created.
  setInterval(() => { if (!busy && !document.hidden && !info.sdk_error) loadAVDs(); }, 5000);
}

init();

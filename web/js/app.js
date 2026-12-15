// Application bootstrap and UI wiring.
import { api, connectEvents, native, detectCapabilities, setMediaBase, mediaInfo } from "./api.js";
import { S, setLibrary, itemById, audioItems, videoItems, albums, artists, sortItems, entryFor, entryForFile } from "./store.js";
import { t, setLanguage, getLanguage, LANGUAGES, languageName } from "./i18n.js";
import { $, $$, icon, esc, fmtTime, fmtBytes, fmtDate, artHTML, toast, modal, promptDlg, confirmDlg, contextMenu, closeMenus, clamp, debounce, gradient } from "./ui.js";

import { openPhotoViewer, isPhotoViewerOpen, photoBgmState } from "./photos.js";

const SPLASH_START = performance.now();
const SPLASH_MIN_MS = 1900;

const VIDEO_EXTS = ["mp4","m4v","mkv","avi","mov","wmv","flv","webm","ts","m2ts","mts","mpg","mpeg","vob","rmvb","rm","3gp","ogv","asf","divx","f4v","mxf"];
const PHOTO_EXTS = ["jpg","jpeg","jpe","jfif","png","webp","gif","bmp","tif","tiff","svg","avif","heic","heif","ico","psd","psb","dng","cr2","cr3","nef","arw","orf","rw2","pef","raf","srw","x3f","3fr","erf","kdc","mrw","nrw","rwl","sr2","srf","dcr","iiq"];

// ---------- runtime diagnostics ----------
let clientErrLast = 0;
function reportClientError(message, source, stack) {
  const now = Date.now();
  if (now - clientErrLast < 1500) return;
  clientErrLast = now;
  try {
    fetch("/api/client-log", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ message: String(message || "").slice(0, 1800), source: String(source || ""), stack: String(stack || "").slice(0, 3500) }),
    }).catch(() => {});
  } catch { /* ignore */ }
}
window.addEventListener("error", (e) => reportClientError(e.message, (e.filename || "") + ":" + (e.lineno || 0), e.error && e.error.stack));
window.addEventListener("unhandledrejection", (e) => {
  const r = e.reason;
  reportClientError(r && r.message ? r.message : String(r), "unhandledrejection", r && r.stack);
});

// Graceful placeholder when cached artwork is missing or unreadable.
window.__artFail = (img) => {
  const ph = document.createElement("div");
  ph.className = "art-ph";
  ph.style.background = gradient(img.currentSrc || img.src || "art");
  ph.innerHTML = icon(img.closest(".video, .card.video") ? "film" : "note", 22);
  if (img.parentElement) img.parentElement.replaceChild(ph, img);
};
import { player, SOUND_PRESETS, SOUND_IDS } from "./player.js";
import { visualizer, STYLES } from "./visualizer.js";
import { npAura } from "./npaura.js";
import { renderSubs } from "./subtitles.js";
import { setViewRenderer, navigate, back, rerender, onRoute } from "./router.js";
import { renderView, playList, openItemMenu, openAddSongs } from "./views.js";

const EQ_FREQS = [31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000];
const PRESETS = {
  flat: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0],
  acoustic: [4, 3, 1, 1, 0, 1, 2, 3, 3, 2],
  bassBoost: [7, 6, 4, 2, 0, 0, 0, 0, 0, 0],
  classical: [4, 3, 2, 1, -1, -1, 0, 2, 3, 3],
  dance: [5, 6, 3, 1, 0, 0, -1, 1, 3, 4],
  electronic: [5, 4, 0, -1, -2, 1, 2, 3, 4, 5],
  hiphop: [6, 4, 1, 2, -1, -1, 1, 2, 3, 4],
  jazz: [3, 2, 1, 2, 0, 0, 1, 2, 3, 4],
  pop: [-1, 1, 3, 4, 3, 1, 0, 1, 2, 3],
  rock: [5, 3, -1, -2, 0, 1, 2, 3, 4, 5],
  trebleBoost: [0, 0, 0, 0, 0, 0, 2, 4, 6, 7],
  vocalBoost: [-2, -1, 0, 2, 3, 3, 2, 1, 0, -1],
  custom: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0],
};

function normalizeEqPreset(entry) {
  if (Array.isArray(entry)) {
    const bands = entry.slice(0, 10).map((v) => clamp(Number(v) || 0, -12, 12));
    while (bands.length < 10) bands.push(0);
    return { bands, preamp: 0, balance: 0, mono: false, limiter: true };
  }
  const p = entry || {};
  const bands = (Array.isArray(p.bands) ? p.bands : []).slice(0, 10).map((v) => clamp(Number(v) || 0, -12, 12));
  while (bands.length < 10) bands.push(0);
  return {
    bands,
    preamp: clamp(Number(p.preamp) || 0, -12, 12),
    balance: clamp(Number(p.balance) || 0, -1, 1),
    mono: !!p.mono,
    limiter: p.limiter !== false,
  };
}

function normalizeCustomPresets(custom) {
  const out = {};
  for (const [k, v] of Object.entries(custom || {})) {
    const name = String(k).trim().slice(0, 60);
    if (name) out[name] = normalizeEqPreset(v);
  }
  return out;
}

let events = null;
let scanTimer = null;

// ---------- boot ----------
async function boot() {
  // Show the window as soon as the first frame (the static splash) is ready.
  signalReady();
  try {
    const b = await api.bootstrap();
    applyBootstrap(b);
  } catch (err) {
    document.getElementById("content").innerHTML = `<div class="empty"><h3>Cannot reach the player service</h3><p>${esc(err.message)}</p></div>`;
    dismissSplash(true);
    return;
  }
  initUI();
  setViewRenderer(renderView);
  onRoute(afterRoute);
  await refreshLibrary(true);
  S.ready = true;
  navigate(currentRouteFromSettings(), { replace: true });
  events = connectEvents(handleEvent);
  api.capabilities(detectCapabilities());
  loadHardware(0);
  api.system().then((sys) => { if (sys) S.system = sys; }).catch(() => {});
  scanTimer = setInterval(pollScan, 5000);
  player.init({
    getSettings: () => S.settings,
    saveSettings: saveSettings,
    lang: S.lang,
  });
  player.onState = onPlayerState;
  player.onError = (msg) => toast(msg, true);
  player.onMutedAutoplay = () => toast(t("player.tapForSound"));
  player.onPreparedChange = onPrepareChange;
  player.onAnalyser = (a) => visualizer.setAnalyser(a);
  updateStaticI18n();
  renderNav();
  updatePlayerUI();
  setInterval(() => { if (player.playing) renderSubtitleTick(); }, 120);
  attachKeyboard();
  // Never let Ctrl+wheel / touchpad pinch zoom the whole app; only the photo
  // viewer handles the gesture.
  document.addEventListener("wheel", (e) => {
    if ((e.ctrlKey || e.metaKey) && !isPhotoViewerOpen()) e.preventDefault();
  }, { passive: false });
  document.addEventListener("gesturestart", (e) => e.preventDefault());
  const fsActivity = () => { if (fullscreen) showFsControls(); };
  document.addEventListener("mousemove", fsActivity, { passive: true });
  document.addEventListener("pointerdown", () => {
    if (!fullscreen) return;
    fsPointerDown = true;
    showFsControls();
  }, true);
  document.addEventListener("pointerup", () => {
    if (!fullscreen) return;
    fsPointerDown = false;
    showFsControls();
  }, true);
  document.addEventListener("touchstart", fsActivity, { passive: true });
  document.addEventListener("touchmove", fsActivity, { passive: true });
  document.addEventListener("wheel", fsActivity, { passive: true });
  initDropOverlay();
  const unlock = () => player.unlockAudio();
  window.addEventListener("pointerdown", unlock, true);
  window.addEventListener("keydown", unlock, true);
  attachPlayerControls();
  attachHeaderControls();
  bindSelection();
  bindShareMenu();
  attachQueue();
  attachVisualizer();
  native.onFileDrop(handleDrop);
  applyTheme();
  applyStyle();
  setInterval(() => pushOverlayState(), 500);
  pushOverlayState(true);
  document.addEventListener("visibilitychange", () => { if (!document.hidden) syncVisualizer(); });
  dismissSplash();
}

// signalReady asks the desktop host to reveal the window once the first frame
// (static splash) has painted, so the user never sees an empty WebView surface.
function signalReady() {
  const go = () => api.ready().catch(() => {});
  // requestAnimationFrame is throttled while the window is hidden, so a timer
  // is used instead; the first paint happens before the host shows the window.
  setTimeout(go, 40);
}

function dismissSplash(immediate = false) {
  const sp = document.getElementById("splash");
  if (!sp || sp.classList.contains("splash-out")) return;
  const wait = immediate ? 0 : Math.max(0, SPLASH_MIN_MS - (performance.now() - SPLASH_START));
  setTimeout(() => {
    sp.classList.add("splash-out");
    setTimeout(() => sp.remove(), 520);
  }, wait);
}

function applyBootstrap(b) {
  S.boot = b;
  S.settings = b.settings || {};
  S.lang = b.language || "en";
  S.systemLang = b.systemLang || S.lang;
  S.ffmpegOk = !!(b.ffmpeg && b.ffmpeg.ok);
  S.engine = b.engine || { state: S.ffmpegOk ? "ready" : "preparing", ok: S.ffmpegOk, dir: b.ffmpeg?.dir || "", version: b.ffmpeg?.version || "" };
  if (S.settings.eq) S.settings.eq.custom = normalizeCustomPresets(S.settings.eq.custom);
  S.bgmTracks = Array.isArray(b.bgm) ? b.bgm : [];
  S.scan = b.scan || null;
  setMediaBase(b.mediaBase, b.mediaToken);
  setLanguage(S.lang);
  if (S.settings.visualizerStyle) {
    S.settings.visualizerStyle = visualizer.setStyle(S.settings.visualizerStyle);
  }
  document.documentElement.dataset.theme = resolveTheme(S.settings.theme);
  applyStyle();
  const sv = document.getElementById("splashVer");
  if (sv && b.version) sv.textContent = "V" + b.version;
  const dn = document.getElementById("splashDevName");
  if (dn) dn.textContent = /^zh/i.test(S.lang) ? "布龙" : "Brian";
  if (!S.ffmpegOk) {
    const preparing = ["preparing", "downloading", "extracting", "verifying"].includes(S.engine && S.engine.state);
    setTimeout(() => toast(preparing ? t("engine.preparing") : t("player.ffmpegMissing"), !preparing), 900);
  }
}

function currentRouteFromSettings() {
  const r = S.settings.lastView || "home";
  if (["home", "songs", "albums", "artists", "videos"].includes(r)) return { name: r };
  return { name: "home" };
}

async function refreshLibrary(initial = false) {
  try {
    const data = await api.library();
    setLibrary(data);
    if (!initial) rerender();
    else {
      const b = await api.bootstrap();
      applyBootstrap(b);
    }
    renderNav();
    updateHeaderCounts();
    syncSelectionUI();
  } catch (err) {
    console.warn("library refresh failed", err);
  }
}

function handleEvent(ev) {
  switch (ev.type) {
    case "scan":
      updateScan(ev.data);
      if (ev.data && ev.data.phase === "done") {
        refreshLibrary();
        toast(t("player.scanDone"));
      }
      break;
    case "library":
      refreshLibrary();
      break;
    case "folders":
      S.folders = ev.data || [];
      refreshLibrary();
      break;
    case "playlists":
      refreshLibrary();
      break;
    case "prepare":
      player.handlePrepare(ev.data);
      break;
    case "prepared":
      player.handlePrepared(ev.data);
      break;
    case "overlay":
      handleOverlayAction(ev.data && ev.data.action);
      break;
    case "settings":
      // Settings are persisted by this client; other-client changes are rare and
      // a full rerender here would fight with local UI state. Only adopt the
      // language silently if it differs.
      if (ev.data) {
        if (typeof ev.data.overlayControls === "boolean") S.settings.overlayControls = ev.data.overlayControls;
        if (typeof ev.data.overlayOpacity === "number") S.settings.overlayOpacity = ev.data.overlayOpacity;
        if (typeof ev.data.minimizeToTray === "boolean") S.settings.minimizeToTray = ev.data.minimizeToTray;
        if (typeof ev.data.backgroundScan === "boolean") S.settings.backgroundScan = ev.data.backgroundScan;
        if (typeof ev.data.scanIntervalMinutes === "number") S.settings.scanIntervalMinutes = ev.data.scanIntervalMinutes;
        if (typeof ev.data.soundEffect === "string" && ev.data.soundEffect !== S.settings.soundEffect) {
          S.settings.soundEffect = ev.data.soundEffect;
          player.applySpace(ev.data.soundEffect);
        }
      }
      if (ev.data && ev.data.language && ev.data.language !== S.settings.language) {
        S.settings.language = ev.data.language;
        S.lang = ev.data.language;
        setLanguage(S.lang);
        updateStaticI18n();
        renderNav();
        rerender();
      }
      break;
    case "ffmpeg":
      S.ffmpegOk = !!(ev.data && ev.data.ok);
      break;
    case "engine": {
      const prevOk = !!S.ffmpegOk;
      const eng = ev.data || {};
      S.engine = eng;
      S.ffmpegOk = !!eng.ok;
      S.boot = S.boot || {};
      S.boot.ffmpeg = { ok: !!eng.ok, dir: eng.dir || "", version: eng.version || "" };
      refreshEngineRow();
      if (eng.ok && !prevOk) toast(t("engine.ready"));
      break;
    }
    case "open":
      if (ev.data && ev.data.path) handleOpenPath(ev.data.path);
      break;
  }
}

function handleDrop(paths) {
  for (const p of paths || []) handleOpenPath(p);
}

async function handleOpenPath(p) {
  try {
    const st = await fetch("/api/health").then((r) => r.ok).catch(() => false);
    if (!st) return;
    const ext = (p.split(".").pop() || "").toLowerCase();
    if (PHOTO_EXTS.includes(ext)) {
      await openLoosePhoto(p);
      return;
    }
    const mediaExts = ["mp3","flac","wav","m4a","aac","ogg","oga","opus","wma","ape","aiff","aif","dsf","dff","mka","mpc","wv","tta","ac3","dts","amr","au","m4b","caf", ...VIDEO_EXTS];
    if (!mediaExts.includes(ext)) {
      // Treat as a folder to index.
      await addFolderPath(p);
      return;
    }
    const kind = VIDEO_EXTS.includes(ext) ? "video" : "audio";
    const entry = entryForFile(p, p.split(/[\\/]/).pop(), kind);
    await player.setQueue([entry], 0, true);
    if (kind === "audio") {
      // Opening a single track via file association enters the dedicated
      // now-playing screen with its reactive background.
      setNowPlayingOpen(true);
      npAura.resize();
      syncVisualizer();
    }
  } catch (err) {
    toast(err.message, true);
  }
}

async function openLoosePhoto(p) {
  try {
    const res = await api.openPhotoFile(p);
    if (res && res.item) openPhotoViewer([res.item], 0);
  } catch (err) {
    toast(err.message || String(err), true);
  }
}

// ---------- i18n ----------
function appDisplayTitle() {
  const parts = String((S.boot && S.boot.version) || "").split(".");
  const short = parts.length >= 2 ? parts[0] + "." + parts[1] : "";
  return t("app.name") + (short ? " V" + short : "");
}

function updateStaticI18n() {
  document.querySelectorAll("[data-i18n]").forEach((el) => { el.textContent = t(el.dataset.i18n); });
  document.querySelectorAll("[data-i18n-ph]").forEach((el) => { el.placeholder = t(el.dataset.i18nPh); });
  document.querySelectorAll("[data-i18n-title]").forEach((el) => { el.title = t(el.dataset.i18nTitle); });
  updateStyleButton();
  document.title = appDisplayTitle() + " — " + t("view.home");
}

function updateStyleButton() {
  const id = currentUIStyle();
  const b = document.getElementById("btnStyle");
  if (!b) return;
  b.title = t("style.switch") + " · " + t("style." + id);
  b.setAttribute("aria-label", b.title);
}

function langLabel(id) {
  const l = LANGUAGES.find((x) => x.id === id);
  return l ? l.native : id;
}

// ---------- theme ----------
function resolveTheme(mode) {
  if (mode === "light") return "light";
  if (mode === "dark") return "dark";
  try { return window.matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark"; } catch { return "dark"; }
}

function applyTheme() {
  const mode = S.settings.theme || "dark";
  document.documentElement.dataset.theme = resolveTheme(mode);
  if (mode === "system") {
    try {
      window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => { document.documentElement.dataset.theme = resolveTheme("system"); });
    } catch {}
  }
}

// ---------- interface styles ----------
const UI_STYLES = ["macos", "ubuntu", "win11", "vista", "win32"];

function currentUIStyle() {
  const s = S.settings && S.settings.uiStyle;
  return UI_STYLES.includes(s) ? s : "macos";
}

function applyStyle() {
  const id = currentUIStyle();
  document.documentElement.dataset.style = id;
  const b = document.getElementById("btnStyle");
  if (b) {
    b.title = t("style.switch") + " · " + t("style." + id);
    b.setAttribute("aria-label", b.title);
  }
}

function cycleStyle() {
  const cur = currentUIStyle();
  const next = UI_STYLES[(UI_STYLES.indexOf(cur) + 1) % UI_STYLES.length];
  S.settings.uiStyle = next;
  applyStyle();
  saveSettingsDebounced();
  toast(t("style.changed", { name: t("style." + next) }));
}

// ---------- nav ----------
function renderNav() {
  const nav = document.getElementById("navLibrary");
  if (!nav) return;
  const counts = {
    songs: S.items.filter((i) => i.kind === "audio").length,
    albums: albums().length,
    artists: artists().length,
    videos: videoItems().length,
    photos: S.items.filter((i) => i.kind === "photo").length,
  };
  const items = [
    { id: "home", label: t("nav.home"), icon: "home" },
    { id: "songs", label: t("nav.songs"), icon: "note", count: counts.songs },
    { id: "albums", label: t("nav.albums"), icon: "disc" },
    { id: "artists", label: t("nav.artists"), icon: "mic" },
    { id: "videos", label: t("nav.videos"), icon: "film", count: counts.videos },
    { id: "photos", label: t("nav.photos"), icon: "image", count: counts.photos },
  ];
  nav.innerHTML = items.map((it) => {
    const active = S.route.name === it.id || (it.id === "albums" && S.route.name === "album") || (it.id === "artists" && S.route.name === "artist");
    return `<button class="side-item ${active ? "active" : ""}" data-nav="${it.id}">
      <span class="si-icon">${icon(it.icon, 18)}</span><span>${esc(it.label)}</span>
      ${it.count ? `<span class="count">${it.count}</span>` : ""}
    </button>`;
  }).join("");
  nav.querySelectorAll("[data-nav]").forEach((b) => b.addEventListener("click", () => navigate({ name: b.dataset.nav })));

  const pls = document.getElementById("navPlaylists");
  if (pls) {
    pls.innerHTML = S.playlists.map((pl) => `
      <button class="side-item ${S.route.name === "playlist" && S.route.id === pl.id ? "active" : ""}" data-pl="${esc(pl.id)}">
        <span class="si-icon">${icon("playlist", 18)}</span><span>${esc(pl.name)}</span>
        <span class="pl-dot"></span>
      </button>`).join("");
    pls.querySelectorAll("[data-pl]").forEach((b) => b.addEventListener("click", () => navigate({ name: "playlist", id: b.dataset.pl })));
  }
}

let lastSelectRouteName = "";
function afterRoute(route) {
  if (route.name !== "search") S.lastView = route.name;
  S.settings.lastView = route.name;
  updateStaticI18n();
  applyViewMode();
  renderNav();
  const sb = document.getElementById("searchBox");
  if (sb) sb.classList.toggle("searching", !!S.search);
  if (selectMode && lastSelectRouteName && lastSelectRouteName !== route.name) exitSelection();
  lastSelectRouteName = route.name;
  syncSelectionUI();
}

function updateHeaderCounts() {
  // counts are rendered inside the nav
}

// ---------- scan ----------
function pollScan() {
  api.scanStatus().then((s) => updateScan(s)).catch(() => {});
}

function updateScan(st) {
  for (const fn of scanWatchers) { try { fn(st); } catch {} }
  const banner = document.getElementById("scanBanner");
  if (!banner) return;
  if (!st || (!st.running && st.phase !== "error")) {
    if (st && st.phase === "done") { /* keep hidden */ }
    banner.classList.add("hidden");
    return;
  }
  S.scan = st;
  banner.classList.remove("hidden");
  const pct = st.total ? Math.round((st.done / st.total) * 100) : 0;
  document.getElementById("scanBar").style.width = Math.min(100, pct) + "%";
  const err = st.phase === "error" ? ` — ${st.error || ""}` : "";
  document.getElementById("scanLabel").textContent = `${t("player.scanning")} ${st.done}/${st.total}${err}`;
  if (st.phase === "error") {
    banner.classList.remove("hidden");
  }
}

// ---------- player UI ----------
let videoStageUserClosed = false;
let lastVideoEntryId = "";

function onPlayerState(pl) {
  updatePlayerUI();
  updateQueueActive();
  if (pl.kind === "video" && pl.plan) {
    const id = (pl.entry && pl.entry.id) || "";
    if (id !== lastVideoEntryId) {
      lastVideoEntryId = id;
      videoStageUserClosed = false;
      if (fullscreen) showFsControls();
    }
    if (!videoStageUserClosed) showVideoStage(true);
  } else {
    lastVideoEntryId = "";
    showVideoStage(false);
  }
  visualizer.setPlaying(pl.playing);
  if (pl.plan && pl.plan.kind === "video") renderSubtitleTick();
}

function updatePlayerUI() {
  if (fullscreen && !player.entry) exitFullscreen();
  const st = S.settings || {};
  const entry = player.entry;
  const plan = player.plan;
  const title = plan?.title || entry?.title || "";
  const artist = plan?.artist || entry?.artist || "";
  const art = plan?.art || entry?.art || "";

  const preparing = !!(player.pending || (player.plan && player.plan.state === "preparing"));
  $("#miniTitle").textContent = title || t("player.noTrack");
  $("#miniSub").textContent = preparing
    ? `${t("player.preparing")} ${Math.round(player.preparePct || 0)}%`
    : (artist || (plan?.album || ""));
  $("#miniSub").title = preparing ? t("player.prepareHint") : "";
  $("#miniSub").style.cursor = preparing ? "pointer" : "";
  const mini = $("#miniArt");
  if (mini && mini.dataset.src !== (art || "")) {
    mini.dataset.src = art || "";
    mini.innerHTML = art ? `<img src="${esc(art)}" onerror="window.__artFail&&window.__artFail(this)">` : `<div class="art-ph">${icon("note", 22)}</div>`;
  }

  const playing = player.playing;
  const hasQueue = player.queue.length > 0;
  for (const id of ["btnPlay", "npPlay", "vsPlay", "btnPrev", "npPrev", "vsPrev", "btnNext", "npNext", "vsNext"]) {
    const b = document.getElementById(id);
    if (b) b.disabled = !hasQueue;
  }
  const fsBtn = document.getElementById("btnFullscreen");
  if (fsBtn) fsBtn.disabled = !player.entry;
  const shareBtn = document.getElementById("btnShare");
  if (shareBtn) shareBtn.disabled = !player.entry;
  const seekable = !!(player.entry && player.duration > 0 && !player.live);
  for (const id of ["seekBar", "npSeek", "vsSeek"]) {
    const s = document.getElementById(id);
    if (s) s.classList.toggle("disabled", !seekable);
  }
  for (const [playSel, pauseSel] of [["#btnPlay .i-play", "#btnPlay .i-pause"], ["#npPlay .i-play", "#npPlay .i-pause"], ["#vsPlay .i-play", "#vsPlay .i-pause"]]) {
    const p = $(playSel), q = $(pauseSel);
    if (p) p.classList.toggle("hidden", playing);
    if (q) q.classList.toggle("hidden", !playing);
  }

  const dur = player.duration || (plan?.duration || 0);
  const cur = player.currentTime || 0;
  const pct = dur > 0 ? Math.min(100, (cur / dur) * 100) : 0;
  const pctB = dur > 0 ? Math.min(100, (player.buffered || 0) * 100) : 0;
  setSeek("#seekFill", "#seekThumb", "#seekBuffer", pct, pctB, player.live);
  setSeek("#npFill", "#npThumb", "#npBuffer", pct, pctB, player.live);
  setSeek("#vsFill", "#vsThumb", "#vsBuffer", pct, pctB, player.live);

  $("#timeNow").textContent = player.live ? t("player.liveStream") : fmtTime(cur);
  $("#timeTotal").textContent = player.live ? "LIVE" : fmtTime(dur);
  $("#npTimeNow").textContent = player.live ? t("player.liveStream") : fmtTime(cur);
  $("#npTimeTotal").textContent = player.live ? "LIVE" : fmtTime(dur);
  $("#vsTimeNow").textContent = fmtTime(cur);
  $("#vsTimeTotal").textContent = player.live ? "LIVE" : fmtTime(dur);

  document.getElementById("btnShuffle")?.classList.toggle("active", player.shuffle);
  document.getElementById("npShuffle")?.classList.toggle("active", player.shuffle);
  document.getElementById("btnRepeat")?.classList.toggle("active", player.repeat !== "off");
  document.getElementById("npRepeat")?.classList.toggle("active", player.repeat !== "off");
  document.getElementById("repeatOne")?.classList.toggle("hidden", player.repeat !== "one");
  document.getElementById("npRepeatOne")?.classList.toggle("hidden", player.repeat !== "one");
  const activeId = player.entry && player.entry.id;
  document.querySelectorAll("#content .row[data-eid]").forEach((el) => {
    el.classList.toggle("active", !!activeId && el.dataset.eid === activeId);
  });

  $("#btnMute .i-vol")?.classList.toggle("hidden", player.muted || player.volume === 0);
  $("#btnMute .i-mute")?.classList.toggle("hidden", !(player.muted || player.volume === 0));
  const vp = Math.round((player.muted ? 0 : player.volume) * 100);
  $("#volFill").style.width = vp + "%";
  $("#volThumb").style.left = vp + "%";
  $("#vsVolFill").style.width = vp + "%";
  $("#vsVolThumb").style.left = vp + "%";

  const subsBtn = document.getElementById("btnSubs");
  if (subsBtn) subsBtn.classList.toggle("hidden", !(plan && plan.kind === "video"));
  const vsSubsBtn = document.getElementById("vsSubsBtn");
  if (vsSubsBtn) vsSubsBtn.classList.toggle("hidden", !(plan && (plan.subtitles || []).length));

  // now playing
  const np = document.getElementById("nowPlaying");
  if (np && !np.classList.contains("hidden")) {
    $("#npTitle").textContent = title || t("player.noTrack");
    $("#npArtist").textContent = artist;
    $("#npAlbum").textContent = plan?.album || "";
    const npArt = $("#npArt");
    if (art) {
      if (npArt.dataset.src !== art) { npArt.src = art; npArt.dataset.src = art; }
      npArt.style.display = "block";
    } else {
      npArt.removeAttribute("src");
      npArt.dataset.src = "";
      npArt.style.display = "none";
    }
    if ($("#npBg").dataset.src !== (art || "")) {
      $("#npBg").dataset.src = art || "";
      $("#npBg").style.backgroundImage = art ? `url('${art}')` : "linear-gradient(135deg,#0a84ff,#bf5af2)";
    }
    $("#npArtPh").style.display = art ? "none" : "grid";
  }

  const vsTitleEl = document.getElementById("vsTitle");
  if (vsTitleEl) vsTitleEl.textContent = title;

  // document title
  if (title) document.title = `${title} — ${appDisplayTitle()}`;
  else document.title = appDisplayTitle();

  // subtitles
  renderSubtitleTick();
  updatePrepareOverlay();
}

function setSeek(fillSel, thumbSel, bufSel, pct, buf, live) {
  const fill = $(fillSel);
  if (fill) fill.style.width = pct + "%";
  const thumb = $(thumbSel);
  if (thumb) thumb.style.left = pct + "%";
  const b = $(bufSel);
  if (b) b.style.width = (live ? 0 : buf) + "%";
}

function renderSubtitleTick() {
  const opts = { ...(S.settings.subtitles || {}), enabled: (S.settings.subtitles || {}).enabled !== false };
  const vs = document.getElementById("vsSubs");
  if (vs) {
    vs.style.display = player.kind === "video" ? "block" : "none";
    renderSubs(vs, player.subs, player.currentTime, opts);
  }
  const npSubs = document.getElementById("npSubs");
  if (npSubs) renderSubs(npSubs, player.subs, player.currentTime, opts);
}

function updatePrepareOverlay() {
  // Preparation progress is shown inline in the player bar: no overlay, no
  // window that pops up and covers the library while a file is transcoded.
  const bar = document.getElementById("playerBar");
  if (!bar) return;
  const preparing = !!(player.pending || (player.plan && player.plan.state === "preparing"));
  bar.classList.toggle("preparing", preparing);
  const line = document.getElementById("prepareLineFill");
  if (line) line.style.width = Math.round(player.preparePct || 0) + "%";
}

function onPrepareChange(plan) {
  updatePrepareOverlay();
  updatePlayerUI();
}

// ---------- sharing ----------
function fileLink(p) {
  const norm = String(p || "").replace(/\\/g, "/");
  return "file:///" + norm.split("/").map((seg, i) => (i === 0 ? seg : encodeURIComponent(seg))).join("/");
}

async function shareCopyFile(path) {
  try {
    await api.shareFiles([path]);
    toast(t("share.fileCopied"));
  } catch (err) {
    toast(err.message || String(err), true);
  }
}

async function shareCopyText(text, msgKey) {
  try {
    await api.copyText(text);
    toast(t(msgKey || "share.linkCopied"));
  } catch (err) {
    toast(err.message || String(err), true);
  }
}

function openShareMenu(x, y, target) {
  const items = [];
  const path = target && target.path ? String(target.path) : "";
  const url = target && target.url ? String(target.url) : "";
  const remote = /^(https?|rtsp|rtmp|mms|ftp):/i.test(path) || /^https?:/i.test(url);
  if (remote) {
    const link = url || path;
    items.push({ label: t("share.copyURL"), icon: "link", action: () => shareCopyText(link, "share.linkCopied") });
  } else if (path) {
    items.push({ label: t("share.copyFile"), icon: "share", action: () => shareCopyFile(path) });
    items.push({ label: t("share.copyPath"), icon: "file", action: () => shareCopyText(path, "share.pathCopied") });
    items.push({ label: t("share.copyURL"), icon: "link", action: () => shareCopyText(fileLink(path), "share.linkCopied") });
  }
  if (!items.length) {
    toast(t("share.nothing"), true);
    return;
  }
  contextMenu(x, y, items);
}

function bindShareMenu() {
  document.addEventListener("contextmenu", (e) => {
    const el = e.target.closest("#content [data-eid]");
    if (!el || selectMode) return;
    const it = itemById(el.dataset.eid);
    if (!it) return;
    e.preventDefault();
    openShareMenu(e.clientX, e.clientY, { path: it.path, url: it.url });
  });
  document.getElementById("btnShare")?.addEventListener("click", (e) => {
    const r = e.currentTarget.getBoundingClientRect();
    const choice = { x: r.left, y: r.bottom + 6 };
    const entry = player.entry || {};
    const plan = player.plan || {};
    const target = {};
    if (entry.source === "url" || plan.source === "url") target.url = entry.url || entry.path || plan.streamUrl || "";
    else target.path = entry.path || plan.path || "";
    if (!target.url && !target.path) {
      toast(t("share.nothing"), true);
      return;
    }
    openShareMenu(choice.x, choice.y, target);
  });
}

// ---------- library multi-select ----------
let selectMode = false;
const selectedIds = new Set();
let pressTimer = null;
let pressStart = null;
let suppressClickUntil = 0;

function syncSelectionUI() {
  document.body.classList.toggle("selecting", selectMode);
  document.querySelectorAll("[data-eid]").forEach((el) => {
    el.classList.toggle("sel", selectMode && selectedIds.has(el.dataset.eid));
  });
  const bar = document.getElementById("selBar");
  if (!bar) return;
  bar.classList.toggle("hidden", !selectMode);
  if (!selectMode) return;
  bar.querySelector("#selCount").textContent = t("selector.count", { n: selectedIds.size });
  bar.querySelector("#selAll").textContent = t("selector.all");
  bar.querySelector("#selRemove").textContent = t("selector.remove");
  bar.querySelector("#selCancel").textContent = t("selector.cancel");
  bar.querySelector("#selRemove").disabled = selectedIds.size === 0;
}

function enterSelection(id) {
  selectMode = true;
  if (id) selectedIds.add(id);
  syncSelectionUI();
}

function exitSelection() {
  selectMode = false;
  selectedIds.clear();
  clearTimeout(pressTimer);
  pressStart = null;
  syncSelectionUI();
}

function toggleSelection(id) {
  if (!id) return;
  if (!selectMode) {
    enterSelection(id);
    return;
  }
  if (selectedIds.has(id)) selectedIds.delete(id);
  else selectedIds.add(id);
  if (selectedIds.size === 0) {
    exitSelection();
    return;
  }
  syncSelectionUI();
}

async function confirmRemoveSelection() {
  const ids = [...selectedIds];
  if (!ids.length) return;
  const m = modal({
    title: t("selector.confirmTitle"),
    body: `<div class="hint" style="line-height:1.6">${esc(t("selector.confirmText", { n: ids.length }))}</div>`,
    foot: `<button class="btn" data-cancel>${esc(t("selector.cancel"))}</button>
           <button class="btn danger" data-ok>${esc(t("selector.remove"))}</button>`,
  });
  m.root.querySelector("[data-cancel]").onclick = () => m.close();
  m.root.querySelector("[data-ok]").onclick = async () => {
    m.close();
    try {
      const r = await api.removeItems(ids);
      toast(t("selector.removed", { n: (r && r.removed) || ids.length }));
      exitSelection();
      await refreshLibrary();
    } catch (err) {
      toast(err.message, true);
    }
  };
}

function bindSelection() {
  document.getElementById("selCancel")?.addEventListener("click", exitSelection);
  document.getElementById("selAll")?.addEventListener("click", () => {
    const ids = [...document.querySelectorAll("#content [data-eid]")].map((el) => el.dataset.eid);
    const all = ids.length > 0 && ids.every((id) => selectedIds.has(id));
    selectedIds.clear();
    if (!all) ids.forEach((id) => selectedIds.add(id));
    if (!selectedIds.size) exitSelection();
    else syncSelectionUI();
  });
  document.getElementById("selRemove")?.addEventListener("click", confirmRemoveSelection);

  const content = document.getElementById("content");
  if (!content) return;
  content.addEventListener("pointerdown", (e) => {
    const el = e.target.closest("[data-eid]");
    if (!el || (e.button !== undefined && e.button !== 0)) return;
    pressStart = { x: e.clientX, y: e.clientY, id: el.dataset.eid };
    clearTimeout(pressTimer);
    pressTimer = setTimeout(() => {
      if (!pressStart) return;
      suppressClickUntil = Date.now() + 800;
      toggleSelection(pressStart.id);
      pressStart = null;
    }, 520);
  }, true);
  content.addEventListener("pointermove", (e) => {
    if (!pressStart) return;
    if (Math.hypot(e.clientX - pressStart.x, e.clientY - pressStart.y) > 10) {
      clearTimeout(pressTimer);
      pressStart = null;
    }
  }, true);
  const endPress = () => { clearTimeout(pressTimer); pressStart = null; };
  content.addEventListener("pointerup", endPress, true);
  content.addEventListener("pointercancel", endPress, true);

  content.addEventListener("click", (e) => {
    const el = e.target.closest("[data-eid]");
    if (!el) return;
    const id = el.dataset.eid;
    const modifier = e.ctrlKey || e.metaKey;
    const suppressed = Date.now() < suppressClickUntil;
    if (selectMode || modifier || suppressed) {
      e.preventDefault();
      e.stopPropagation();
      if (e.stopImmediatePropagation) e.stopImmediatePropagation();
      if (!suppressed && (selectMode || modifier)) toggleSelection(id);
      return;
    }
  }, true);
}
function handleOverlayAction(action) {
  if (!action) return;
  if (action === "toggle") player.toggle();
  else if (action === "next") player.next(false);
  else if (action === "prev") player.prev();
}

function currentSubtitleText() {
  try {
    const subs = player.subs;
    if (!subs || !subs.cues || !subs.cues.length) return "";
    return (subs.activeAt(player.currentTime || 0) || []).join("\n");
  } catch {
    return "";
  }
}

let overlayPushAt = 0;
let overlayIdle = false;
function pushOverlayState(force = false) {
  const now = Date.now();
  if (!force && now - overlayPushAt < 450) return;
  overlayPushAt = now;
  if (S.settings && S.settings.overlayControls === false) {
    // Make sure the panel hides promptly when switched off.
    api.overlayState({ active: false });
    return;
  }
  const entry = player.entry;
  if (!entry) {
    if (overlayIdle && !force) return;
    overlayIdle = true;
    api.overlayState({ active: false });
    return;
  }
  overlayIdle = false;
  const plan = player.plan;
  api.overlayState({
    active: true,
    kind: player.kind || entry.kind || "",
    title: plan?.title || entry?.title || "",
    artist: plan?.artist || entry?.artist || "",
    subtitle: currentSubtitleText(),
    playing: !!player.playing,
    position: player.currentTime || 0,
    duration: player.duration || plan?.duration || 0,
  });
}

// ---------- video stage ----------
let vsHideTimer = null;
let fullscreen = false;
let fsTimer = null;
let fsPointerDown = false;

async function enterFullscreen() {
  if (fullscreen) return;
  fullscreen = true;
  document.body.classList.add("fullscreen");
  const stage = document.getElementById("videoStage");
  if (player.kind === "video" && player.plan) {
    videoStageUserClosed = false;
    showVideoStage(true);
    stage?.classList.add("fs");
  } else {
    setNowPlayingOpen(true);
  }
  try { await api.setFullscreen(true); } catch { /* dev server */ }
  showFsControls();
}

async function exitFullscreen() {
  if (!fullscreen) return;
  fullscreen = false;
  clearTimeout(fsTimer);
  document.body.classList.remove("fullscreen", "fs-hide");
  document.getElementById("videoStage")?.classList.remove("fs");
  try { await api.setFullscreen(false); } catch { /* dev server */ }
}

function toggleFullscreen() {
  if (fullscreen) exitFullscreen();
  else enterFullscreen();
}

function showFsControls() {
  if (!fullscreen) return;
  document.body.classList.remove("fs-hide");
  document.getElementById("videoStage")?.classList.add("show-ui");
  clearTimeout(fsTimer);
  // Fade the controls out only while video is playing and the pointer is idle.
  fsTimer = setTimeout(function tick() {
    if (!fullscreen) return;
    if (fsPointerDown) {
      fsTimer = setTimeout(tick, 700);
      return;
    }
    if (!player.playing) return;
    document.body.classList.add("fs-hide");
    document.getElementById("videoStage")?.classList.remove("show-ui");
  }, 3000);
}

function showVideoStage(on) {
  const stage = document.getElementById("videoStage");
  if (!stage) return;
  const shouldShow = on && !!player.plan && player.plan.kind === "video";
  const wasHidden = stage.classList.contains("hidden");
  stage.classList.toggle("hidden", !shouldShow);
  if (shouldShow) {
    document.getElementById("nowPlaying")?.classList.add("hidden");
    document.getElementById("btnFullscreen")?.classList.add("active");
    // Only (re)start the auto-hide timer when the stage appears; player ticks
    // call this function constantly and must not keep the controls pinned.
    if (wasHidden) {
      if (fullscreen) {
        showFsControls();
      } else {
        stage.classList.add("show-ui");
        clearTimeout(vsHideTimer);
        vsHideTimer = setTimeout(() => stage.classList.remove("show-ui"), 2800);
      }
    }
  }
  if (!shouldShow) {
    document.getElementById("npVideoWrap")?.classList.add("hidden");
    const np = document.getElementById("nowPlaying");
    if (!np || np.classList.contains("hidden")) {
      document.getElementById("btnFullscreen")?.classList.remove("active");
    }
  }
}

function attachVisualizer() {
  syncVisualizer();
}

// Re-attach the visualizer to the live canvas and push the current settings.
// Language/theme switches re-render parts of the UI, so this keeps the effect
// alive no matter what changed underneath.
function syncVisualizer() {
  const cv = document.getElementById("npVis");
  if (!cv) return;
  if (visualizer.canvas !== cv) {
    visualizer.attach(cv, document.getElementById("npArtWrap"));
  }
  visualizer.setStyle(S.settings.visualizerStyle || "classic");
  visualizer.setEnabled(S.settings.visualizer !== false);
  visualizer.setPlaying(!!player.playing);
  visualizer.resize();
  visualizer.refreshPalette();
  npAura.refreshPalette();
  npAura.resize();
}

// ---------- header controls ----------
function attachHeaderControls() {
  document.getElementById("btnSettings")?.addEventListener("click", () => openSettings());
  document.getElementById("btnStyle")?.addEventListener("click", cycleStyle);
  document.getElementById("btnLang")?.addEventListener("click", (e) => { e.stopPropagation(); openLanguageMenu(); });
  document.getElementById("btnSettingsTop")?.addEventListener("click", () => openSettings());
  document.getElementById("btnAddFolder")?.addEventListener("click", () => openImportDialog());
  document.getElementById("btnOpenFile")?.addEventListener("click", openMediaFile);
  document.getElementById("btnAddMedia")?.addEventListener("click", () => {
    const route = S.route.name;
    if (route === "playlist") {
      const pl = (S.playlists || []).find((p) => p.id === S.route.id);
      if (pl) openAddSongs(pl);
      else openImportDialog();
    } else openImportDialog();
  });
  document.getElementById("btnUrlTop")?.addEventListener("click", openUrlDialog);
  document.querySelector(".brand")?.addEventListener("click", openAbout);
  document.getElementById("btnClose")?.addEventListener("click", () => native.quit());
  document.getElementById("btnMin")?.addEventListener("click", () => {
    if (S.settings && S.settings.minimizeToTray !== false) api.hideWindow();
    else native.minimise();
  });
  document.getElementById("btnMax")?.addEventListener("click", () => native.toggleMaximise());
  document.getElementById("btnBack")?.addEventListener("click", back);
  document.getElementById("scanCancel")?.addEventListener("click", () => api.scanCancel());
  document.getElementById("btnNewPlaylist")?.addEventListener("click", newPlaylist);
  document.getElementById("btnSort")?.addEventListener("click", (e) => openSortMenu(e.clientX, e.clientY));
  document.getElementById("btnViewMode")?.addEventListener("click", () => toggleViewMode());

  const search = document.getElementById("searchInput");
  const clear = document.getElementById("searchClear");
  const doSearch = debounce((v) => {
    S.search = v;
    if (v && S.route.name !== "search") {
      S._beforeSearch = S.route;
      navigate({ name: "search" }, { push: false });
    } else if (!v && S.route.name === "search") {
      navigate(S._beforeSearch || { name: "home" }, { push: false });
    } else if (S.route.name === "search") {
      rerender();
    }
    if (clear) clear.classList.toggle("hidden", !v);
  }, 190);
  search?.addEventListener("input", (e) => doSearch(e.target.value));
  clear?.addEventListener("click", () => { search.value = ""; doSearch(""); search.focus(); });

  document.getElementById("btnQueue")?.addEventListener("click", toggleQueue);
  document.getElementById("btnQueueClose")?.addEventListener("click", toggleQueue);
  document.getElementById("btnQueueClear")?.addEventListener("click", () => { player.clearQueue(); renderQueue(); });
  document.getElementById("btnFullscreen")?.addEventListener("click", toggleFullscreen);
  document.getElementById("npClose")?.addEventListener("click", () => {
    if (fullscreen) exitFullscreen();
    closeNowPlaying();
  });
  document.getElementById("miniArt")?.addEventListener("click", openNowPlaying);
  document.getElementById("miniSub")?.addEventListener("click", (e) => {
    if (!(player.pending || (player.plan && player.plan.state === "preparing"))) return;
    e.stopPropagation();
    player.pending = null;
    player.preparePct = 0;
    player.emit();
  });
  document.getElementById("playerLeft")?.addEventListener("click", openNowPlaying);
  document.getElementById("btnVisual")?.addEventListener("click", () => {
    S.settings.visualizer = !S.settings.visualizer;
    visualizer.setEnabled(S.settings.visualizer);
    document.getElementById("btnVisual").classList.toggle("active", S.settings.visualizer);
    if (S.settings.visualizer && player.plan && player.kind !== "video") setNowPlayingOpen(true);
    syncVisualizer();
    saveSettingsDebounced();
  });
}

function openSortMenu(x, y) {
  const route = S.route.name;
  let keys = ["title", "artist", "album", "duration", "year", "added"];
  if (route === "albums") keys = ["title", "artist", "year"];
  if (route === "videos") keys = ["title", "duration", "added"];
  const items = keys.map((k) => ({
    label: t("view.sort" + k.charAt(0).toUpperCase() + k.slice(1)) || k,
    icon: S.sort.key === k ? "check" : "",
    action: () => {
      if (S.sort.key === k) S.sort.desc = !S.sort.desc;
      else { S.sort.key = k; S.sort.desc = k === "added"; }
      rerender();
    },
  }));
  contextMenu(x, y, items);
}

function applyViewMode() {
  const content = document.getElementById("content");
  const list = S.viewMode === "list";
  if (content) content.classList.toggle("view-list", list);
  const btn = document.getElementById("btnViewMode");
  if (btn) {
    btn.innerHTML = icon(list ? "grid" : "list", 17);
    btn.title = t("common.view");
  }
}

function toggleViewMode() {
  S.viewMode = S.viewMode === "list" ? "grid" : "list";
  applyViewMode();
}

// ---------- player controls ----------
function bindSeek(el, onSeek) {
  if (!el) return;
  let dragging = false;
  const pct = (clientX) => {
    const r = el.getBoundingClientRect();
    return clamp((clientX - r.left) / r.width, 0, 1);
  };
  el.addEventListener("pointerdown", (e) => {
    if (player.live || el.classList.contains("disabled")) return;
    dragging = true;
    el.classList.add("dragging");
    try { el.setPointerCapture(e.pointerId); } catch {}
    const p = pct(e.clientX);
    updateSeekPreview(el, p);
  });
  el.addEventListener("pointermove", (e) => {
    if (!dragging) return;
    updateSeekPreview(el, pct(e.clientX));
  });
  el.addEventListener("pointerup", (e) => {
    if (!dragging) return;
    dragging = false;
    el.classList.remove("dragging");
    const p = pct(e.clientX);
    const dur = player.duration || 0;
    if (dur > 0) onSeek(p * dur);
  });
  el.addEventListener("pointercancel", () => { dragging = false; el.classList.remove("dragging"); });
  el.addEventListener("click", (e) => {
    if (player.live || el.classList.contains("disabled")) return;
    const dur = player.duration || 0;
    if (dur <= 0) return;
    onSeek(pct(e.clientX) * dur);
  });
}

function updateSeekPreview(el, p) {
  const thumb = el.querySelector(".seek-thumb");
  const fill = el.querySelector(".seek-fill");
  if (thumb) thumb.style.left = p * 100 + "%";
  if (fill) fill.style.width = p * 100 + "%";
}

function bindVolume(el, fillSel, thumbSel) {
  if (!el) return;
  let dragging = false;
  const setFrom = (clientX) => {
    const r = el.getBoundingClientRect();
    const v = clamp((clientX - r.left) / r.width, 0, 1);
    player.setVolume(v);
    saveSettingsDebounced();
    updatePlayerUI();
  };
  el.addEventListener("pointerdown", (e) => { dragging = true; setFrom(e.clientX); try { el.setPointerCapture(e.pointerId); } catch {} });
  el.addEventListener("pointermove", (e) => { if (dragging) setFrom(e.clientX); });
  el.addEventListener("pointerup", () => { dragging = false; });
  el.addEventListener("pointercancel", () => { dragging = false; });
}

function attachPlayerControls() {
  $("#btnPlay")?.addEventListener("click", () => player.toggle());
  $("#npPlay")?.addEventListener("click", () => player.toggle());
  $("#vsPlay")?.addEventListener("click", () => player.toggle());
  $("#btnPrev")?.addEventListener("click", () => player.prev());
  $("#npPrev")?.addEventListener("click", () => player.prev());
  $("#vsPrev")?.addEventListener("click", () => player.prev());
  $("#btnNext")?.addEventListener("click", () => player.next(false));
  $("#npNext")?.addEventListener("click", () => player.next(false));
  $("#vsNext")?.addEventListener("click", () => player.next(false));
  const doShuffle = () => {
    const on = player.toggleShuffle();
    S.settings.shuffle = on;
    saveSettingsDebounced();
    updatePlayerUI();
  };
  $("#btnShuffle")?.addEventListener("click", doShuffle);
  $("#npShuffle")?.addEventListener("click", doShuffle);
  const doRepeat = () => {
    const r = player.cycleRepeat();
    S.settings.repeat = r;
    saveSettingsDebounced();
    updatePlayerUI();
  };
  $("#btnRepeat")?.addEventListener("click", doRepeat);
  $("#npRepeat")?.addEventListener("click", doRepeat);
  $("#btnMute")?.addEventListener("click", () => { player.setMuted(!player.muted); saveSettingsDebounced(); });
  $("#vsMute")?.addEventListener("click", () => { player.setMuted(!player.muted); saveSettingsDebounced(); });
  $("#btnEq")?.addEventListener("click", toggleEqPanel);
  $("#vsEq")?.addEventListener("click", (e) => { e.stopPropagation(); toggleEqPanel(); });
  $("#btnSubs")?.addEventListener("click", (e) => openSubtitleMenu(e.clientX, e.clientY));
  $("#vsSubsBtn")?.addEventListener("click", (e) => openSubtitleMenu(e.clientX, e.clientY));
  $("#vsFull")?.addEventListener("click", toggleFullscreen);
  $("#vsFsExit")?.addEventListener("click", () => exitFullscreen());
  $("#vsMin")?.addEventListener("click", () => {
    if (fullscreen) exitFullscreen();
    closeVideoStage();
  });
  $("#vsBack")?.addEventListener("click", () => {
    if (fullscreen) exitFullscreen();
    closeVideoStage();
  });
  $("#npVizStyle")?.addEventListener("click", openVizPicker);

  bindSeek($("#seekBar"), (t) => player.seek(t));
  bindSeek($("#npSeek"), (t) => player.seek(t));
  bindSeek($("#vsSeek"), (t) => player.seek(t));
  bindVolume($("#volSlider"), "#volFill", "#volThumb");
  bindVolume($("#vsVol"), "#vsVolFill", "#vsVolThumb");

  $("#volSlider")?.addEventListener("wheel", (e) => {
    e.preventDefault();
    player.setVolume(clamp(player.volume - Math.sign(e.deltaY) * 0.05, 0, 1));
    saveSettingsDebounced(); updatePlayerUI();
  }, { passive: false });

  document.getElementById("videoEl")?.addEventListener("click", () => player.toggle());
  document.getElementById("videoStage")?.addEventListener("mousemove", () => {
    if (fullscreen) { showFsControls(); return; }
    const stage = document.getElementById("videoStage");
    stage.classList.add("show-ui");
    clearTimeout(vsHideTimer);
    vsHideTimer = setTimeout(() => stage.classList.remove("show-ui"), 2800);
  });
  document.getElementById("videoStage")?.addEventListener("dblclick", () => {
    toggleFullscreen();
  });
}

// ---------- queue ----------
function toggleQueue() {
  const panel = document.getElementById("queuePanel");
  panel.classList.toggle("hidden");
  if (!panel.classList.contains("hidden")) renderQueue();
}

function attachQueue() {
  const list = document.getElementById("queueList");
  list?.addEventListener("click", (e) => {
    const row = e.target.closest("[data-qi]");
    if (!row) return;
    if (e.target.closest("[data-qx]")) {
      player.removeFromQueue(parseInt(row.dataset.qi, 10));
      renderQueue();
      return;
    }
    player.playIndex(parseInt(row.dataset.qi, 10));
  });
  list?.addEventListener("contextmenu", (e) => {
    const row = e.target.closest("[data-qi]");
    if (!row) return;
    e.preventDefault();
    e.stopPropagation();
    const i = parseInt(row.dataset.qi, 10);
    contextMenu(e.clientX, e.clientY, [
      { label: t("menu.playNow"), icon: "play", action: () => { player.playIndex(i); renderQueue(); } },
      { label: t("common.remove"), icon: "trash", action: () => { player.removeFromQueue(i); renderQueue(); } },
    ]);
  });
}

function renderQueue() {
  const list = document.getElementById("queueList");
  if (!list) return;
  if (!player.queue.length) {
    list.innerHTML = `<div class="empty" style="padding:40px 16px"><p>${esc(t("player.noTrack"))}</p></div>`;
    return;
  }
  list.innerHTML = player.queue.map((e, i) => {
    const active = i === player.index;
    const art = e.art || "";
    return `<div class="q-row ${active ? "active" : ""}" data-qi="${i}">
      <div class="qa">${art ? `<img src="${esc(art)}" onerror="window.__artFail&&window.__artFail(this)">` : ""}</div>
      <div class="qm"><div class="qt">${esc(e.title)}</div><div class="qs">${esc(e.artist || "")}</div></div>
      <button class="qx" data-qx>${icon("close", 13)}</button>
    </div>`;
  }).join("");
  updateQueueActive();
}

function updateQueueActive() {
  const list = document.getElementById("queueList");
  if (!list) return;
  list.querySelectorAll("[data-qi]").forEach((row) => {
    row.classList.toggle("active", parseInt(row.dataset.qi, 10) === player.index);
  });
}

// ---------- now playing ----------
function setNowPlayingOpen(open) {
  const np = document.getElementById("nowPlaying");
  if (!np) return;
  np.classList.toggle("hidden", !open);
  const btn = document.getElementById("btnFullscreen");
  if (btn) {
    btn.classList.toggle("active", open);
    const svg = btn.querySelector("svg");
    if (svg) svg.style.transform = open ? "rotate(180deg)" : "";
    btn.title = t(open ? "player.library" : "player.expand");
  }
  if (open) {
    syncVisualizer();
    npAura.resize();
    updatePlayerUI();
  }
}

function openNowPlaying() {
  if (player.kind === "video" && player.plan) { showVideoStage(true); return; }
  setNowPlayingOpen(true);
}

function closeNowPlaying() { setNowPlayingOpen(false); }

function toggleNowPlaying() {
  if (player.kind === "video" && player.plan) {
    const stage = document.getElementById("videoStage");
    if (stage && !stage.classList.contains("hidden")) closeVideoStage();
    else { videoStageUserClosed = false; showVideoStage(true); }
    return;
  }
  const np = document.getElementById("nowPlaying");
  if (np.classList.contains("hidden")) setNowPlayingOpen(true);
  else setNowPlayingOpen(false);
}

function closeVideoStage() {
  videoStageUserClosed = true;
  showVideoStage(false);
  player.pause();
  if (document.fullscreenElement) document.exitFullscreen?.().catch(() => {});
}

function styleName(id) {
  const legacy = { mirror: "classic", bars: "led", wave: "neon" };
  const sid = legacy[id] || id;
  const s = STYLES.find((x) => x.id === sid) || STYLES[0];
  return s.name;
}

function openVizPicker() {
  const current = visualizer.setStyle(S.settings.visualizerStyle || "classic");
  const body = `<div class="viz-grid">${STYLES.map((s) => `
      <div class="viz-card ${s.id === current ? "active" : ""}" data-viz="${s.id}">
        <canvas class="viz-thumb" data-viz-thumb="${s.id}"></canvas>
        <div class="viz-name">${esc(t(s.name))}</div>
        <div class="viz-desc">${esc(t(s.desc))}</div>
      </div>`).join("")}</div>
    <div class="hint" style="margin-top:12px">${esc(t("viz.pickHint"))}</div>`;
  const m = modal({
    title: t("viz.pickTitle"),
    body,
    foot: `<button class="btn primary" data-viz-done>${esc(t("common.close"))}</button>`,
    wide: true,
  });
  requestAnimationFrame(() => {
    m.root.querySelectorAll("[data-viz-thumb]").forEach((cv) => {
      visualizer.drawPreview(cv, cv.dataset.vizThumb);
    });
  });
  // Draw again after the dialog has settled: language switches may re-render
  // the modal and leave previews blank otherwise.
  setTimeout(() => {
    m.root.querySelectorAll("[data-viz-thumb]").forEach((cv) => {
      visualizer.drawPreview(cv, cv.dataset.vizThumb);
    });
  }, 180);
  m.root.addEventListener("click", (e) => {
    const card = e.target.closest("[data-viz]");
    if (!card) return;
    const id = card.dataset.viz;
    visualizer.setStyle(id);
    visualizer.refreshPalette();
    visualizer.setPlaying(player.playing);
    S.settings.visualizerStyle = id;
    saveSettings();
    m.root.querySelectorAll(".viz-card").forEach((c) => c.classList.toggle("active", c === card));
    document.querySelectorAll("[data-viz-current]").forEach((el) => {
      el.textContent = t("viz.current", { name: t(styleName(id)) });
    });
    toast(t("toast.saved"));
  });
  m.root.querySelector("[data-viz-done]").onclick = () => m.close();
}

// ---------- subtitle menu ----------
function openSubtitleMenu(x, y) {
  const tracks = (player.plan && player.plan.subtitles) || [];
  const items = [];
  items.push({
    label: t("player.subtitleOff"),
    icon: player.subTrackId === "off" ? "check" : "",
    action: () => player.setSubtitle("off"),
  });
  for (const tr of tracks) {
    items.push({
      label: (tr.label || tr.lang || tr.id) + (tr.kind === "external" ? " · " + t("player.external") : ""),
      icon: player.subTrackId === tr.id ? "check" : "",
      action: () => player.setSubtitle(tr.id).catch((e) => toast(e.message, true)),
    });
  }
  items.push("-");
  items.push({
    label: t("player.subtitleDelay") + " −0.5s",
    action: () => { player.subs.delay -= 500; player.emit(); },
  });
  items.push({
    label: t("player.subtitleDelay") + " +0.5s",
    action: () => { player.subs.delay += 500; player.emit(); },
  });
  items.push({
    label: t("player.subtitleDelay") + " 0",
    action: () => { player.subs.delay = 0; player.emit(); },
  });
  items.push("-");
  items.push({
    label: t("player.loadSubtitle"),
    icon: "file",
    action: async () => {
      const f = await native.chooseFile(t("dialog.chooseSubtitle"), [{ DisplayName: "Subtitles", Pattern: "*.srt;*.ass;*.ssa;*.vtt;*.sub;*.sbv" }]);
      if (f) player.loadExternalSubtitle(f).catch((e) => toast(e.message, true));
    },
  });
  contextMenu(x, y, items);
}

// ---------- about ----------
const DEVELOPER_NAME = "Brian / 布龙";
const DEVELOPER_EMAIL = "brianwsun@gmail.com";

function openAbout() {
  const version = (S.boot && S.boot.version) || "";
  const buildDate = (S.boot && S.boot.buildDate) || "";
  const lang = S.lang || getLanguage() || "";
  const developer = /^zh/i.test(lang) ? "布龙" : "Brian";
  const m = modal({
    title: t("about.title"),
    body: `<div class="about">
      <img class="about-logo" src="/logo.svg" alt="" />
      <div class="about-name">Lumina</div>
      <div class="about-version">${esc(t("about.version"))} V${esc(version)}</div>
      <div class="about-build">${esc(t("about.buildDate"))} ${esc(buildDate)}</div>
      <div class="about-free">${esc(t("about.free"))}</div>
      <div class="about-notice">
        <div class="about-notice-title">${esc(t("about.noticeTitle"))}</div>
        <div>${esc(t("about.ai"))}</div>
        <div>${esc(t("about.privacy"))}</div>
        <div>${esc(t("about.disclaimer"))}</div>
      </div>
      <div class="about-dev">
        <div class="about-dev-row"><span class="about-dev-label">${esc(t("about.developer"))}</span><span class="about-dev-value">${esc(developer)}</span></div>
        <div class="about-dev-row"><span class="about-dev-label">${esc(t("about.contact"))}</span><button class="about-mail" data-mail>${esc(DEVELOPER_EMAIL)}</button></div>
      </div>
    </div>`,
    foot: `<button class="btn primary" data-about-ok>${esc(t("common.close"))}</button>`,
    className: "about-modal",
  });
  m.root.querySelector("[data-mail]")?.addEventListener("click", () => {
    const url = "mailto:" + DEVELOPER_EMAIL;
    if (window.runtime && window.runtime.BrowserOpenURL) window.runtime.BrowserOpenURL(url);
    else window.location.href = url;
  });
  m.root.querySelector("[data-about-ok]").onclick = () => m.close();
}

// ---------- settings ----------
function applyLanguage(id) {
  S.settings.language = id || "";
  S.lang = id || (S.boot && S.boot.systemLang) || "en";
  setLanguage(S.lang);
  saveSettings();
  updateStaticI18n();
  renderNav();
  rerender();
  updatePlayerUI();
  syncVisualizer();
  toast(t("player.languageChanged"));
}

function openLanguageMenu() {
  const btn = document.getElementById("btnLang");
  if (!btn) return;
  closeMenus();
  const anchor = btn.getBoundingClientRect();
  const panel = document.createElement("div");
  panel.className = "menu lang-menu";
  panel.innerHTML = `<div class="lang-search"><input id="langFilter" type="search" placeholder="${esc(t("common.search"))}" /></div>
    <div class="lang-list" id="langList"></div>`;
  document.getElementById("menuRoot").appendChild(panel);
  const width = 300;
  panel.style.left = Math.max(8, Math.min(window.innerWidth - width - 8, anchor.right - width)) + "px";
  panel.style.top = anchor.bottom + 8 + "px";
  const list = panel.querySelector("#langList");
  const current = S.settings.language || "";
  let outside = null;
  const cleanupOutside = () => {
    if (outside) {
      document.removeEventListener("mousedown", outside);
      outside = null;
    }
  };
  const draw = (q = "") => {
    const query = q.toLowerCase();
    const items = [{ id: "", native: t("settings.followSystem"), en: languageName((S.boot && S.boot.systemLang) || "en") }]
      .concat(LANGUAGES.map((l) => ({ id: l.id, native: l.native, en: l.name })))
      .filter((x) => !query || (x.native + " " + x.en).toLowerCase().includes(query));
    list.innerHTML = items.map((x) => `<button class="lang-item ${x.id === current ? "active" : ""}" data-lang-id="${esc(x.id)}">
      ${x.id === current ? icon("check", 14) : ""}
      <span class="native">${esc(x.native)}</span><span class="en">${esc(x.en)}</span>
    </button>`).join("");
    list.querySelectorAll("[data-lang-id]").forEach((b) => {
      b.addEventListener("click", () => {
        cleanupOutside();
        const id = b.dataset.langId;
        closeMenus();
        applyLanguage(id);
      });
    });
  };
  draw();
  panel.querySelector("#langFilter").addEventListener("input", (e) => draw(e.target.value));
  setTimeout(() => panel.querySelector("#langFilter")?.focus(), 30);
  setTimeout(() => {
    outside = (e) => {
      if (!panel.isConnected) {
        cleanupOutside();
        return;
      }
      if (!panel.contains(e.target) && !(e.target.closest && e.target.closest("#btnLang"))) {
        cleanupOutside();
        closeMenus();
      }
    };
    document.addEventListener("mousedown", outside);
  }, 0);
}

async function loadHardware(attempt = 0) {
  try {
    const hw = await api.hardware();
    S.hw = hw;
    if (hw && hw.checked) return;
  } catch { /* ignore */ }
  if (attempt < 8) setTimeout(() => loadHardware(attempt + 1), 1500);
}

function decoderInfoText() {
  const hw = S.hw;
  if (!hw || !hw.checked) return t("common.loading");
  const parts = [];
  if ((hw.hwaccels || []).includes("d3d11va")) parts.push("D3D11VA " + t("decoder.decode"));
  if (hw.preferred) parts.push(encoderLabel(hw.preferred) + " " + t("decoder.encode"));
  return parts.length ? t("decoder.detected", { info: parts.join(" · ") }) : t("decoder.none");
}

function encoderLabel(id) {
  switch (id) {
    case "qsv": return t("decoder.qsv");
    case "nvenc": return t("decoder.nvenc");
    case "amf": return t("decoder.amf");
  }
  return id;
}

function decoderOptions(current) {
  const hw = S.hw || {};
  const opts = [
    ["auto", t("decoder.auto")],
    ["software", t("decoder.software")],
  ];
  if ((hw.hwaccels || []).includes("d3d11va")) opts.push(["d3d11va", t("decoder.d3d11va")]);
  if ((hw.encoders || []).includes("qsv")) opts.push(["qsv", t("decoder.qsv")]);
  if ((hw.encoders || []).includes("nvenc")) opts.push(["nvenc", t("decoder.nvenc")]);
  if ((hw.encoders || []).includes("amf")) opts.push(["amf", t("decoder.amf")]);
  if (current && !opts.some(([v]) => v === current)) {
    opts.push([current, current + " (" + t("decoder.unavailable") + ")"]);
  }
  return opts.map(([v, label]) => `<option value="${v}" ${current === v ? "selected" : ""}>${esc(label)}</option>`).join("");
}

function openSettings(tab = "general") {
  const body = `<div class="settings" style="display:flex;height:100%">
      <div class="settings-nav" id="setNav"></div>
      <div class="settings-main">
        <div class="settings-body" id="setBody"></div>
        <div class="settings-foot"><button class="btn" data-close-settings>${esc(t("common.close"))}</button></div>
      </div>
    </div>`;
  const m = modal({ title: t("settings.title"), body, wide: true, className: "settings-modal" });
  m.root.querySelector("[data-close-settings]").onclick = () => m.close();

  const tabsFor = () => [
    ["general", t("settings.general"), "settings"],
    ["playback", t("settings.playback"), "play"],
    ["audio", t("settings.audio"), "eq"],
    ["subtitles", t("settings.subtitles"), "subs"],
    ["library", t("settings.library"), "folder"],
    ["associations", t("settings.associations"), "link"],
    ["advanced", t("settings.advanced"), "info"],
  ];
  const nav = m.root.querySelector("#setNav");
  const bodyEl = m.root.querySelector("#setBody");
  const renderTab = (id) => {
    const tabs = tabsFor();
    const head = m.root.querySelector(".modal-head h2");
    if (head) head.textContent = t("settings.title");
    nav.innerHTML = tabs.map(([tid, label, ic]) => `<button class="${tid === id ? "active" : ""}" data-tab="${tid}">${icon(ic, 16)} ${esc(label)}</button>`).join("");
    nav.querySelectorAll("[data-tab]").forEach((b) => b.addEventListener("click", () => renderTab(b.dataset.tab)));
    if (id === "associations") {
      bodyEl.innerHTML = `<div class="hint" style="padding:24px 0">${esc(t("common.loading"))}</div>`;
      api.associations().then((res) => {
        S.assoc = res;
        bodyEl.innerHTML = assocHTML();
        bindAssoc(bodyEl);
      }).catch((err) => {
        bodyEl.innerHTML = `<div class="hint">${esc(err.message || String(err))}</div>`;
      });
      return;
    }
    bodyEl.innerHTML = tabHTML(id);
    bindTab(id, bodyEl, () => renderTab(id));
  };
  renderTab(tab);
}

function assocHTML() {
  const data = S.assoc || { groups: [], items: [] };
  let html = `<h3 class="settings-title">${esc(t("settings.associations"))}</h3>
    <div class="hint" style="margin:0 0 12px">${esc(t("assoc.hint"))}</div>`;
  for (const g of data.groups) {
    const items = data.items.filter((i) => i.group === g.id);
    if (!items.length) continue;
    const count = items.filter((i) => i.associated).length;
    html += `<div class="assoc-group">
      <label class="assoc-head"><input type="checkbox" data-assoc-group="${esc(g.id)}" ${count === items.length ? "checked" : ""}>
        <b>${esc(t("assoc." + g.id))}</b><span class="muted">${count}/${items.length}</span></label>
      <div class="assoc-grid">${items.map((i) => `<label class="assoc-item"><input type="checkbox" data-assoc-ext="${esc(i.ext)}" ${i.associated ? "checked" : ""}> ${esc(i.ext)}</label>`).join("")}</div>
    </div>`;
  }
  html += `<div class="inline" style="margin-top:14px">
      <button class="btn primary" data-act="assoc-apply">${esc(t("assoc.apply"))}</button>
      <button class="btn" data-act="assoc-clear">${esc(t("assoc.clear"))}</button>
    </div>
    <div class="hint" style="margin-top:10px">${esc(t("assoc.note"))}</div>`;
  return html;
}

function bindAssoc(root) {
  const groupOfExt = (ext) => (S.assoc?.items.find((i) => i.ext === ext) || {}).group || "";
  const syncGroups = () => {
    root.querySelectorAll("[data-assoc-group]").forEach((g) => {
      const boxes = [...root.querySelectorAll("[data-assoc-ext]")].filter((b) => groupOfExt(b.dataset.assocExt) === g.dataset.assocGroup);
      const checked = boxes.filter((b) => b.checked).length;
      g.checked = boxes.length > 0 && checked === boxes.length;
      g.indeterminate = checked > 0 && checked < boxes.length;
    });
  };
  root.querySelectorAll("[data-assoc-group]").forEach((g) => g.addEventListener("change", () => {
    root.querySelectorAll("[data-assoc-ext]").forEach((b) => {
      if (groupOfExt(b.dataset.assocExt) === g.dataset.assocGroup) b.checked = g.checked;
    });
    syncGroups();
  }));
  root.querySelectorAll("[data-assoc-ext]").forEach((b) => b.addEventListener("change", syncGroups));
  const apply = async (enable, disable) => {
    try {
      S.assoc = await api.saveAssociations(enable, disable);
      root.innerHTML = assocHTML();
      bindAssoc(root);
      toast(t("assoc.applied"));
    } catch (err) {
      toast(err.message || String(err), true);
    }
  };
  root.querySelector('[data-act="assoc-apply"]')?.addEventListener("click", () => {
    const enable = [...root.querySelectorAll("[data-assoc-ext]:checked")].map((b) => b.dataset.assocExt);
    const disable = [...root.querySelectorAll("[data-assoc-ext]:not(:checked)")].map((b) => b.dataset.assocExt);
    apply(enable, disable);
  });
  root.querySelector('[data-act="assoc-clear"]')?.addEventListener("click", () => {
    const all = [...root.querySelectorAll("[data-assoc-ext]")].map((b) => b.dataset.assocExt);
    root.querySelectorAll("[data-assoc-ext]").forEach((b) => { b.checked = false; });
    syncGroups();
    apply([], all);
  });
  syncGroups();
}

function tabHTML(id) {
  const st = S.settings;
  if (id === "general") {
    return `<h3 class="settings-title">${esc(t("settings.general"))}</h3>
      <div class="field"><label>${esc(t("settings.language"))}</label>
        <div class="lang-grid">
          <div class="lang-opt ${!st.language ? "active" : ""}" data-lang="">
            <span class="native">${esc(t("settings.followSystem"))}</span><span class="en">${esc(langLabel(S.systemLang || S.lang))}</span>
          </div>
          ${LANGUAGES.map((l) => `
          <div class="lang-opt ${st.language === l.id ? "active" : ""}" data-lang="${l.id}">
            <span class="native">${esc(l.native)}</span><span class="en">${esc(l.name)}</span>
          </div>`).join("")}</div>
        <div class="hint">${esc(t("settings.languageHint"))}</div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.theme"))}</div></div>
        <div class="set-control"><select data-set="theme">
          <option value="system" ${st.theme === "system" ? "selected" : ""}>${esc(t("settings.themeSystem"))}</option>
          <option value="dark" ${st.theme === "dark" ? "selected" : ""}>${esc(t("settings.themeDark"))}</option>
          <option value="light" ${st.theme === "light" ? "selected" : ""}>${esc(t("settings.themeLight"))}</option>
        </select></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.uiStyle"))}</div><div class="set-desc">${esc(t("style.switch"))}</div></div>
        <div class="set-control"><select data-set="uiStyle">
          ${["macos", "ubuntu", "win11", "vista", "win32"].map((id) => `<option value="${id}" ${(st.uiStyle || "win11") === id ? "selected" : ""}>${esc(t("style." + id))}</option>`).join("")}
        </select></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.visualizer"))}</div><div class="set-desc">${esc(t("settings.visualizerHint"))}</div></div>
        <div class="set-control"><div class="switch ${st.visualizer ? "on" : ""}" data-toggle="visualizer"></div></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.visualizerStyle"))}</div>
        <div class="set-desc" data-viz-current>${esc(t("viz.current", { name: t(styleName(st.visualizerStyle)) }))}</div></div>
        <div class="set-control"><button class="btn" data-act="viz-picker">${icon("sparkles", 14)} ${esc(t("viz.choose"))}</button></div>
      </div>`;
  }
  if (id === "playback") {
    return `<h3 class="settings-title">${esc(t("settings.playback"))}</h3>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.volume"))}</div></div>
        <div class="set-control"><input type="range" min="0" max="100" value="${Math.round((st.volume || 0) * 100)}" data-range="volume" style="width:180px" /></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.defaultSpeed"))}</div></div>
        <div class="set-control"><select data-set="speed">
          ${[0.5, 0.75, 1, 1.25, 1.5, 2].map((v) => `<option value="${v}" ${(st.speed || 1) === v ? "selected" : ""}>${v}×</option>`).join("")}
        </select></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.decoder"))}</div><div class="set-desc">${esc(decoderInfoText())}</div></div>
        <div class="set-control"><select data-set="decoder">${decoderOptions(st.decoder || "auto")}</select></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.resume"))}</div><div class="set-desc">${esc(t("settings.resumeHint"))}</div></div>
        <div class="set-control"><div class="switch ${st.resumePlayback !== false ? "on" : ""}" data-toggle="resumePlayback"></div></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.autoNext"))}</div></div>
        <div class="set-control"><div class="switch ${st.autoPlayNext !== false ? "on" : ""}" data-toggle="autoPlayNext"></div></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.overlay"))}</div><div class="set-desc">${esc(t("settings.overlayHint"))}</div></div>
        <div class="set-control"><div class="switch ${st.overlayControls !== false ? "on" : ""}" data-toggle="overlayControls"></div></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.overlayOpacity"))}</div></div>
        <div class="set-control"><input type="range" min="20" max="100" step="5" value="${st.overlayOpacity || 85}" data-range="overlayOpacity" style="width:150px" /><span class="muted" style="margin-left:8px;min-width:38px" data-val="overlayOpacity">${st.overlayOpacity || 85}%</span></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.minimizeToTray"))}</div><div class="set-desc">${esc(t("settings.minimizeToTrayHint"))}</div></div>
        <div class="set-control"><div class="switch ${st.minimizeToTray !== false ? "on" : ""}" data-toggle="minimizeToTray"></div></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.clearRecent"))}</div></div>
        <div class="set-control"><button class="btn" data-act="clear-recent">${esc(t("settings.clearRecent"))}</button></div>
      </div>`;
  }
  if (id === "audio") {
    return `<h3 class="settings-title">${esc(t("settings.audio"))}</h3>${eqBodyHTML(true)}`;
  }
  if (id === "subtitles") {
    const sb = st.subtitles || {};
    return `<h3 class="settings-title">${esc(t("settings.subtitles"))}</h3>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.subtitlesEnabled"))}</div></div>
        <div class="set-control"><div class="switch ${sb.enabled !== false ? "on" : ""}" data-toggle="subtitles.enabled"></div></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.fontSize"))}</div></div>
        <div class="set-control"><input type="range" min="14" max="48" value="${sb.fontSize || 26}" data-range="subtitles.fontSize" style="width:180px" /><span class="mono" data-val="subtitles.fontSize">${sb.fontSize || 26}px</span></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.textColor"))}</div></div>
        <div class="set-control"><input type="color" value="${sb.color || "#ffffff"}" data-set="subtitles.color" /></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.background"))}</div></div>
        <div class="set-control"><select data-set="subtitles.background">
          <option value="rgba(0,0,0,0.55)" ${(sb.background || "").includes("0.55") ? "selected" : ""}>${esc(t("common.on"))} (50%)</option>
          <option value="rgba(0,0,0,0.85)" ${(sb.background || "").includes("0.85") ? "selected" : ""}>${esc(t("common.on"))} (85%)</option>
          <option value="rgba(0,0,0,0)" ${(sb.background || "").includes(",0)") ? "selected" : ""}>${esc(t("common.off"))}</option>
        </select></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.position"))}</div></div>
        <div class="set-control"><input type="range" min="2" max="40" value="${sb.position != null ? sb.position : 8}" data-range="subtitles.position" style="width:180px" /></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.delay"))}</div><div class="set-desc">${esc(t("settings.delayHint"))}</div></div>
        <div class="set-control"><input class="input" style="width:100px" type="number" step="50" value="${sb.delayMs || 0}" data-set="subtitles.delayMs" /> ms</div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.loadSubtitleFile"))}</div></div>
        <div class="set-control"><button class="btn" data-act="load-subtitle">${esc(t("settings.loadSubtitleFile"))}</button></div>
      </div>`;
  }
  if (id === "library") {
    return `<h3 class="settings-title">${esc(t("settings.musicFolders"))}</h3>
      <div id="folderList">${(S.folders || []).map((f) => `
        <div class="folder-row"><span>${icon("folder", 15)}</span><span class="path" title="${esc(f)}">${esc(f)}</span>
        <button class="text-btn danger" data-rm-folder="${esc(f)}">${esc(t("settings.removeFolder"))}</button></div>`).join("") || `<div class="muted" style="font-size:12.5px;padding:8px 0">${esc(t("settings.noFolders"))}</div>`}</div>
      <div class="inline" style="margin-top:12px">
        <button class="btn primary" data-act="add-folder">${icon("plus", 14)} ${esc(t("settings.addFolder"))}</button>
        <button class="btn" data-act="rescan">${icon("refresh", 14)} ${esc(t("settings.rescan"))}</button>
      </div>
      <div class="hint" style="margin-top:10px">${esc(t("settings.libraryHintShort"))}</div>
      <div class="set-row" style="margin-top:8px"><div><div class="set-label">${esc(t("player.scanDone"))}</div><div class="set-desc">${S.counts.audio || 0} audio · ${S.counts.video || 0} video · ${S.counts.photo || 0} photos</div></div></div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.backgroundScan"))}</div><div class="set-desc">${esc(t("settings.backgroundScanHint"))}</div></div>
        <div class="set-control"><div class="switch ${st.backgroundScan !== false ? "on" : ""}" data-toggle="backgroundScan"></div></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.scanInterval"))}</div></div>
        <div class="set-control"><select data-set="scanIntervalMinutes">
          ${[5, 15, 30, 60, 120].map((v) => `<option value="${v}" ${(st.scanIntervalMinutes || 15) === v ? "selected" : ""}>${v} ${esc(t("settings.minutesShort"))}</option>`).join("")}
        </select></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.scanNow"))}</div><div class="set-desc">${esc(t("settings.scanNowHint"))}</div></div>
        <div class="set-control"><button class="btn" data-act="scan-background">${esc(t("settings.scanNow"))}</button></div>
      </div>
      <div class="set-row"><div><div class="set-label">${esc(t("settings.restoreHidden"))}</div><div class="set-desc">${esc(t("settings.restoreHiddenHint"))}</div></div>
        <div class="set-control"><button class="btn" data-act="restore-hidden">${esc(t("settings.restoreHidden"))}</button></div>
      </div>`;
  }
  // advanced
  return `<h3 class="settings-title">${esc(t("settings.advanced"))}</h3>
    <div id="engineRow">${engineRowHTML()}</div>
    <div class="hint" style="margin:-4px 0 12px">${esc(t("settings.ffmpegHint"))}</div>
    <div class="set-row"><div><div class="set-label">${esc(t("settings.cacheLimit"))}</div></div>
      <div class="set-control"><input class="input" style="width:120px" type="number" min="128" step="128" value="${st.cacheLimitMb || 4096}" data-set="cacheLimitMb" /></div>
    </div>
    <div class="set-row"><div><div class="set-label">${esc(t("settings.clearCache"))}</div></div>
      <div class="set-control"><button class="btn" data-act="clear-cache">${esc(t("settings.clearCache"))}</button></div>
    </div>
    <div class="set-row"><div><div class="set-label">${esc(t("settings.dataFolder"))}</div><div class="set-desc">${esc(S.boot?.paths?.config || "")}</div></div>
      <div class="set-control"><button class="btn" data-act="open-data">${esc(t("settings.configFolder"))}</button></div>
    </div>
    <div class="set-row"><div><div class="set-label">${esc(t("settings.version"))}</div></div>
      <div class="set-control"><span class="mono muted">V${esc(S.boot?.version || "")}</span></div>
    </div>
    <div class="set-row"><div><div class="set-label">${esc(t("settings.about"))}</div><div class="set-desc">${esc(t("settings.aboutText"))}</div></div>
      <div class="set-control"><button class="btn" data-act="about">${esc(t("about.open"))}</button></div></div>`;
}

function engineRowHTML() {
  const eng = S.engine || {};
  const ok = !!(eng.ok || S.ffmpegOk);
  const busy = ["downloading", "extracting", "verifying"].includes(eng.state);
  let desc = "";
  if (busy) desc = t("engine.downloading", { percent: eng.percent || 0 });
  else if (ok) desc = t("settings.ffmpegFound", { version: (eng.version || S.boot?.ffmpeg?.version || "").split(" ")[2] || "" });
  else if (eng.state === "error") desc = t("engine.failed", { error: eng.error || "" });
  else desc = t("engine.preparing");
  const dir = eng.dir || S.boot?.ffmpeg?.dir || "";
  return `<div class="set-row"><div><div class="set-label">${esc(t("settings.ffmpeg"))}</div>
      <div class="set-desc">${esc(desc)}${dir ? `<br>${esc(dir)}` : ""}</div>
      <div class="engine-progress" id="engineProg" style="${busy ? "" : "display:none"}"><div id="engineProgFill" style="width:${clamp(eng.percent || 0, 0, 100)}%"></div></div>
    </div>
    <div class="set-control"><button class="btn" id="engineBtn" data-act="ffmpeg-download" ${busy ? "disabled" : ""}>${esc(t("settings.ffmpegDownload"))}</button></div>
  </div>`;
}

function refreshEngineRow() {
  const row = document.getElementById("engineRow");
  if (!row) return;
  row.innerHTML = engineRowHTML();
  const btn = row.querySelector("#engineBtn");
  if (btn) {
    btn.dataset.bound = "1";
    btn.addEventListener("click", () => startEngineReinstall());
  }
}

async function startEngineReinstall() {
  try {
    const r = await api.downloadEngine(true);
    if (r && r.engine) {
      S.engine = r.engine;
      refreshEngineRow();
    }
    toast(t("engine.downloading", { percent: (S.engine && S.engine.percent) || 0 }));
  } catch (err) {
    toast(err.message || String(err), true);
  }
}

function eqPresetOptionsHTML(eq) {
  const cur = (eq && eq.preset) || "flat";
  const custom = normalizeCustomPresets(eq && eq.custom);
  return Object.keys(PRESETS).map((k) => `<option value="${k}" ${cur === k ? "selected" : ""}>${esc(t("eq.preset." + k))}</option>`).join("")
    + Object.keys(custom).map((k) => `<option value="custom:${esc(k)}" ${cur === "custom:" + k ? "selected" : ""}>${esc(k)}</option>`).join("");
}

function eqBodyHTML(compact) {
  const eq = S.settings.eq || {};
  const bands = eq.bands || new Array(10).fill(0);
  const soundOpts = SOUND_IDS.map((id) => `<option value="${id}" ${(S.settings.soundEffect || "off") === id ? "selected" : ""}>${esc(t("sound." + id))}</option>`).join("");
  const presetOpts = eqPresetOptionsHTML(eq);
  return `<div class="set-row sound-effect"><div><div class="set-label">${esc(t("settings.soundEffect"))}</div><div class="set-desc">${esc(t("settings.soundEffectHint"))}</div></div>
      <div class="set-control"><select data-set="soundEffect">${soundOpts}</select></div></div>
    <div class="eq-head"><div class="eq-title ${eq.enabled ? "on" : ""}"><span class="dot"></span>${esc(t("eq.title"))}</div>
      <div class="switch ${eq.enabled ? "on" : ""}" data-toggle="eq.enabled"></div></div>
    <div class="eq-body">
      <div class="eq-bands">${EQ_FREQS.map((f, i) => `
        <div class="eq-band">
          <div class="db" data-db="${i}">${(bands[i] || 0).toFixed(0)}</div>
          <div class="eq-track" data-eq-track="${i}">
            <div class="eq-zero"></div>
            <div class="eq-knob" style="bottom:${(((bands[i] || 0) + 12) / 24) * 100}%"></div>
          </div>
          <div class="freq">${f >= 1000 ? f / 1000 + "k" : f}</div>
        </div>`).join("")}</div>
      <div class="eq-side">
        <div class="eq-preset"><select id="eqPreset">${presetOpts}</select><button class="icon-btn small" data-act="eq-del-preset" title="${esc(t("eq.deletePreset"))}">${icon("trash", 14)}</button></div>
        <div class="eq-mini"><span>${esc(t("eq.preamp"))}</span><input type="range" min="-12" max="12" step="0.5" value="${eq.preamp || 0}" data-eq-preamp /><span class="val" data-preamp-val>${(eq.preamp || 0).toFixed(1)}</span></div>
        <div class="eq-mini"><span>${esc(t("eq.balance"))}</span><input type="range" min="-1" max="1" step="0.05" value="${eq.balance || 0}" data-eq-balance /><span class="val" data-balance-val>${(eq.balance || 0).toFixed(2)}</span></div>
        <label class="eq-mini" style="cursor:pointer"><input type="checkbox" ${eq.limiter ? "checked" : ""} data-eq-limiter /> ${esc(t("eq.limiter"))}</label>
        <div style="display:flex;gap:6px;margin-top:auto">
          <button class="btn" style="height:28px;padding:0 10px;font-size:12px" data-act="eq-reset">${esc(t("eq.reset"))}</button>
          <button class="btn" style="height:28px;padding:0 10px;font-size:12px" data-act="eq-save">${esc(t("eq.savePreset"))}</button>
        </div>
      </div>
    </div>`;
}

function bindTab(id, root, rerenderTab) {
  root.querySelectorAll("[data-toggle]").forEach((sw) => {
    sw.addEventListener("click", () => {
      const path = sw.dataset.toggle;
      const val = !getPath(S.settings, path);
      setPath(S.settings, path, val);
      sw.classList.toggle("on", val);
      applySettingSideEffects(path, val);
      saveSettings();
      if (path === "eq.enabled") { player.applyEQ(S.settings.eq); }
    });
  });
  root.querySelectorAll("[data-set]").forEach((input) => {
    input.addEventListener("change", () => {
      const path = input.dataset.set;
      let v = input.value;
      if (input.type === "number") v = parseFloat(v) || 0;
      if (path === "scanIntervalMinutes") v = parseInt(v, 10) || 15;
      if (path === "soundEffect") {
        applySoundEffect(v, root);
        return;
      }
      setPath(S.settings, path, v);
      applySettingSideEffects(path, v);
      saveSettings();
      if (path === "theme") applyTheme();
      if (path === "uiStyle") applyStyle();
    });
  });
  root.querySelectorAll("[data-range]").forEach((input) => {
    input.addEventListener("input", () => {
      const path = input.dataset.range;
      let v = parseFloat(input.value);
      if (path === "volume") v = v / 100;
      setPath(S.settings, path, v);
      const valEl = root.querySelector(`[data-val="${path}"]`);
      if (valEl) valEl.textContent = path === "subtitles.fontSize" ? Math.round(v) + "px" : path === "overlayOpacity" ? Math.round(v) + "%" : "";
      applySettingSideEffects(path, v);
      saveSettingsDebounced();
    });
  });
  root.querySelectorAll("[data-lang]").forEach((el) => {
    el.addEventListener("click", () => {
      const chosen = el.dataset.lang;
      S.settings.language = chosen;
      S.lang = chosen || S.systemLang || "en";
      setLanguage(S.lang);
      player.setLang(S.lang);
      applyTheme();
      updateStaticI18n();
      renderNav();
      rerender();
      saveSettings();
      toast(t("player.languageChanged"));
      rerenderTab();
      syncVisualizer();
    });
  });
  root.querySelectorAll("[data-rm-folder]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const path = btn.dataset.rmFolder;
      const ok = await confirmDlg(t("settings.removeFolder"), t("settings.removeFolderConfirm", { path }), t("common.remove"));
      if (!ok) return;
      await api.removeFolder(path);
      await refreshLibrary();
      rerenderTab();
    });
  });
  root.querySelectorAll("[data-act]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const act = btn.dataset.act;
      if (act === "add-folder") { await addFolder(); rerenderTab(); }
      if (act === "rescan") { await api.scan(); }
      if (act === "scan-background") { await api.scanBackground(); toast(t("settings.scanStarted")); }
      if (act === "restore-hidden") {
        const r = await api.restoreExcluded();
        toast(t("settings.restored", { n: (r && r.restored) || 0 }));
        await api.scan();
      }
      if (act === "clear-recent") { await api.clearRecent(); refreshLibrary(); toast(t("player.recentCleared")); }
      if (act === "clear-cache") { await api.clearCache(); toast(t("player.cacheCleared")); }
      if (act === "locate-ffmpeg") {
        const d = await native.chooseFile(t("settings.ffmpegLocate"), [{ DisplayName: "ffmpeg", Pattern: "*.exe" }]);
        if (d) {
          const r = await api.locateFFmpeg(d);
          S.ffmpegOk = !!r.ok;
          S.boot.ffmpeg = r;
          toast(r.ok ? t("player.ffmpegLocated") : r.error, !r.ok);
          rerenderTab();
        }
      }
      if (act === "ffmpeg-download") { await startEngineReinstall(); }
      if (act === "open-data") {
        const p = S.boot?.paths?.config || "";
        if (window.runtime?.BrowserOpenURL) window.runtime.BrowserOpenURL("file:///" + p.replaceAll("\\", "/"));
      }
      if (act === "load-subtitle") {
        const f = await native.chooseFile(t("dialog.chooseSubtitle"), [{ DisplayName: "Subtitles", Pattern: "*.srt;*.ass;*.ssa;*.vtt;*.sub;*.sbv" }]);
        if (f) player.loadExternalSubtitle(f).catch((e) => toast(e.message, true));
      }
      if (act === "viz-picker") {
        openVizPicker();
      }
      if (act === "about") {
        openAbout();
      }
      if (act === "eq-reset") {
        S.settings.eq.bands = new Array(10).fill(0);
        S.settings.eq.preamp = 0;
        S.settings.eq.balance = 0;
        S.settings.eq.preset = "flat";
        player.applyEQ(S.settings.eq);
        saveSettings();
        rerenderTab();
      }
      if (act === "eq-del-preset") {
        const cur = S.settings.eq.preset || "";
        if (cur.startsWith("custom:")) {
          const name = cur.slice(7);
          if (S.settings.eq.custom) delete S.settings.eq.custom[name];
          S.settings.eq.preset = "flat";
          saveSettings();
          rerenderTab();
          toast(t("eq.presetDeleted"));
        }
      }
      if (act === "eq-save") {
        const suggested = t("eq.custom") + " " + (Object.keys(S.settings.eq.custom || {}).length + 1);
        const name = await promptDlg(t("eq.savePreset"), t("eq.presetName"), suggested);
        if (!name || !name.trim()) return;
        saveCustomEqPreset(name.trim());
        rerenderTab();
      }
    });
  });

  // EQ controls (custom vertical sliders)
  bindEqSliders(root);
  root.querySelector("[data-eq-preamp]")?.addEventListener("input", (e) => {
    S.settings.eq.preamp = parseFloat(e.target.value);
    const v = root.querySelector("[data-preamp-val]");
    if (v) v.textContent = S.settings.eq.preamp.toFixed(1);
    player.applyEQ(S.settings.eq);
    saveSettingsDebounced();
  });
  root.querySelector("[data-eq-balance]")?.addEventListener("input", (e) => {
    S.settings.eq.balance = parseFloat(e.target.value);
    const v = root.querySelector("[data-balance-val]");
    if (v) v.textContent = S.settings.eq.balance.toFixed(2);
    player.applyEQ(S.settings.eq);
    saveSettingsDebounced();
  });
  root.querySelector("[data-eq-limiter]")?.addEventListener("change", (e) => {
    S.settings.eq.limiter = e.target.checked;
    player.applyEQ(S.settings.eq);
    saveSettings();
  });
  root.querySelector("#eqPreset")?.addEventListener("change", (e) => {
    selectEqPreset(e.target.value);
    applyEQAndRefresh(root);
  });
}

function selectEqPreset(val) {
  const eq = S.settings.eq;
  if (val.startsWith("custom:")) {
    const name = val.slice(7);
    const preset = normalizeEqPreset(eq.custom?.[name]);
    eq.bands = [...preset.bands];
    eq.preamp = preset.preamp;
    eq.balance = preset.balance;
    eq.mono = preset.mono;
    eq.limiter = preset.limiter;
    eq.preset = val;
  } else {
    eq.bands = [...(PRESETS[val] || PRESETS.flat)];
    eq.preset = val;
  }
  eq.enabled = true;
}

function saveCustomEqPreset(rawName) {
  const name = String(rawName || "").trim().slice(0, 60);
  if (!name) return "";
  const eq = S.settings.eq;
  eq.custom = normalizeCustomPresets(eq.custom);
  eq.custom[name] = normalizeEqPreset({
    bands: eq.bands,
    preamp: eq.preamp,
    balance: eq.balance,
    mono: eq.mono,
    limiter: eq.limiter,
  });
  eq.preset = "custom:" + name;
  eq.enabled = true;
  player.applyEQ(eq);
  saveSettings();
  return name;
}

function applySoundEffect(id, root) {
  const key = SOUND_PRESETS[id] ? id : "off";
  const preset = SOUND_PRESETS[key];
  S.settings.soundEffect = key;
  if (preset && preset.eq) {
    S.settings.eq.bands = [...preset.eq];
    S.settings.eq.enabled = true;
    S.settings.eq.preset = "custom";
  }
  player.applyEQ(S.settings.eq);
  player.applySpace(key);
  if (root) applyEQAndRefresh(root);
  else saveSettings();
}

function syncEqControls(root) {
  if (!root) return;
  const eq = S.settings.eq;
  const bands = eq.bands || [];
  root.querySelectorAll("[data-eq-track]").forEach((track) => {
    const i = parseInt(track.dataset.eqTrack, 10);
    const knob = track.querySelector(".eq-knob");
    if (knob) knob.style.bottom = (((bands[i] || 0) + 12) / 24) * 100 + "%";
    const db = root.querySelector(`[data-db="${i}"]`);
    if (db) db.textContent = (bands[i] || 0).toFixed(0);
  });
  const pre = root.querySelector("[data-eq-preamp]");
  if (pre) { pre.value = eq.preamp || 0; const v = root.querySelector("[data-preamp-val]"); if (v) v.textContent = (eq.preamp || 0).toFixed(1); }
  const bal = root.querySelector("[data-eq-balance]");
  if (bal) { bal.value = eq.balance || 0; const v = root.querySelector("[data-balance-val]"); if (v) v.textContent = (eq.balance || 0).toFixed(2); }
  const lim = root.querySelector("[data-eq-limiter]");
  if (lim) lim.checked = eq.limiter !== false;
  const sel = root.querySelector("#eqPreset");
  if (sel) { sel.innerHTML = eqPresetOptionsHTML(eq); sel.value = eq.preset || "flat"; }
  const sw = root.querySelector('[data-toggle="eq.enabled"]');
  if (sw) sw.classList.toggle("on", !!eq.enabled);
  const title = root.querySelector(".eq-title");
  if (title) title.classList.toggle("on", !!eq.enabled);
}

function applyEQAndRefresh(root) {
  player.applyEQ(S.settings.eq);
  saveSettings();
  syncEqControls(root);
  updateEqUI();
}

function bindEqSliders(root) {
  root.querySelectorAll("[data-eq-track]").forEach((track) => {
    const i = parseInt(track.dataset.eqTrack, 10);
    let dragging = false;
    const apply = (clientY, commit) => {
      const r = track.getBoundingClientRect();
      const p = clamp(1 - (clientY - r.top) / r.height, 0, 1);
      const v = Math.round((p * 24 - 12) * 2) / 2;
      setEqBand(root, i, v, commit);
    };
    track.addEventListener("pointerdown", (e) => {
      dragging = true;
      try { track.setPointerCapture(e.pointerId); } catch {}
      apply(e.clientY, false);
    });
    track.addEventListener("pointermove", (e) => { if (dragging) apply(e.clientY, false); });
    track.addEventListener("pointerup", (e) => { if (dragging) { dragging = false; apply(e.clientY, true); } });
    track.addEventListener("pointercancel", () => { dragging = false; });
    track.addEventListener("dblclick", () => setEqBand(root, i, 0, true));
    track.addEventListener("wheel", (e) => {
      e.preventDefault();
      const next = clamp((S.settings.eq.bands[i] || 0) - Math.sign(e.deltaY), -12, 12);
      setEqBand(root, i, next, true);
    }, { passive: false });
  });
}

function setEqBand(root, i, v, commit) {
  S.settings.eq.bands[i] = v;
  S.settings.eq.preset = "custom";
  const track = root.querySelector(`[data-eq-track="${i}"]`);
  if (track) {
    const knob = track.querySelector(".eq-knob");
    if (knob) knob.style.bottom = ((v + 12) / 24) * 100 + "%";
  }
  const db = root.querySelector(`[data-db="${i}"]`);
  if (db) db.textContent = v.toFixed(0);
  player.applyEQ(S.settings.eq);
  if (commit) saveSettings(); else saveSettingsDebounced();
}

function getPath(obj, path) {
  return path.split(".").reduce((o, k) => (o ? o[k] : undefined), obj);
}

function setPath(obj, path, v) {
  const parts = path.split(".");
  let o = obj;
  for (let i = 0; i < parts.length - 1; i++) {
    if (o[parts[i]] == null) o[parts[i]] = {};
    o = o[parts[i]];
  }
  o[parts[parts.length - 1]] = v;
}

function applySettingSideEffects(path, v) {
  if (path === "volume") { player.setVolume(v); saveSettingsDebounced(); }
  if (path === "visualizer") { visualizer.setEnabled(v); syncVisualizer(); }
  if (path === "visualizerStyle") visualizer.setStyle(v);
  if (path === "speed") { player.setRate(v); saveSettingsDebounced(); }
  if (path === "subtitles.fontSize" || path === "subtitles.color" || path === "subtitles.position" || path === "subtitles.background") renderSubtitleTick();
  if (path === "subtitles.delayMs") {
    S.settings.subtitles.delayMs = parseFloat(v) || 0;
    player.subs.delay = 0;
  }
}

// ---------- EQ panel ----------
function renderEqPanel() {
  const panel = document.getElementById("eqPanel");
  if (!panel) return;
  panel.innerHTML = eqBodyHTML(true) + `<div class="eq-foot"><div class="left">
      <button class="text-btn" data-p-act="eq-reset">${esc(t("eq.reset"))}</button>
      <button class="text-btn" data-p-act="eq-save">${esc(t("eq.savePreset"))}</button>
    </div><div class="muted" style="font-size:11px">${esc(t("eq.title"))}</div></div>`;
  bindTab("audio", panel, () => renderEqPanel());
  panel.querySelectorAll("[data-p-act]").forEach((b) => b.addEventListener("click", async () => {
    if (b.dataset.pAct === "eq-reset") {
      S.settings.eq.bands = new Array(10).fill(0);
      S.settings.eq.preamp = 0;
      S.settings.eq.balance = 0;
      S.settings.eq.preset = "flat";
      player.applyEQ(S.settings.eq);
      saveSettings();
      renderEqPanel();
    } else {
      const suggested = t("eq.custom") + " " + (Object.keys(S.settings.eq.custom || {}).length + 1);
      const name = await promptDlg(t("eq.savePreset"), t("eq.presetName"), suggested);
      if (!name || !name.trim()) return;
      saveCustomEqPreset(name.trim());
      renderEqPanel();
      toast(t("toast.saved"));
    }
  }));
}

function closeEqPanel() {
  const panel = document.getElementById("eqPanel");
  if (panel) panel.classList.add("hidden");
}

function toggleEqPanel() {
  const panel = document.getElementById("eqPanel");
  if (!panel) return;
  if (!panel.classList.contains("hidden")) { panel.classList.add("hidden"); return; }
  renderEqPanel();
  panel.classList.remove("hidden");
  setTimeout(() => {
    const close = (e) => {
      if (e.target.closest(".backdrop")) return;
      if (!panel.contains(e.target) && !e.target.closest("#btnEq") && !e.target.closest("#vsEq")) {
        panel.classList.add("hidden");
        document.removeEventListener("mousedown", close);
      }
    };
    document.addEventListener("mousedown", close);
  }, 0);
}

function updateEqUI() {
  const panel = document.getElementById("eqPanel");
  if (panel && !panel.classList.contains("hidden")) {
    const bands = S.settings.eq.bands || [];
    panel.querySelectorAll("[data-eq-track]").forEach((track) => {
      const i = parseInt(track.dataset.eqTrack, 10);
      const knob = track.querySelector(".eq-knob");
      if (knob) knob.style.bottom = (((bands[i] || 0) + 12) / 24) * 100 + "%";
      const db = panel.querySelector(`[data-db="${i}"]`);
      if (db) db.textContent = (bands[i] || 0).toFixed(0);
    });
  }
}

// ---------- dialogs ----------
async function newPlaylist() {
  const name = await promptDlg(t("view.newPlaylist"), t("view.newPlaylistPrompt"), t("view.newPlaylist"));
  if (!name) return;
  try {
    const pl = await api.createPlaylist(name);
    S.playlists.push(pl);
    renderNav();
    navigate({ name: "playlist", id: pl.id });
  } catch (err) { toast(err.message, true); }
}

function openAddSongsFor(id) {
  navigate({ name: "playlist", id });
}

async function addFolder() {
  const dir = await native.chooseDirectory(t("dialog.chooseFolder"));
  if (!dir) return;
  await addFolderPath(dir);
}

async function openMediaFile() {
  const f = await native.chooseFile(t("dialog.chooseFile"), [
    { DisplayName: "Media & Photos", Pattern: "*.mp3;*.flac;*.wav;*.m4a;*.aac;*.ogg;*.opus;*.wma;*.ape;*.aiff;*.dsf;*.mp4;*.m4v;*.mkv;*.avi;*.mov;*.wmv;*.flv;*.webm;*.ts;*.mpg;*.mpeg;*.rmvb;*.3gp;*.ogv;*.jpg;*.jpeg;*.png;*.webp;*.gif;*.bmp;*.tif;*.tiff;*.svg;*.avif;*.heic;*.heif;*.psd;*.psb;*.dng;*.cr2;*.cr3;*.nef;*.arw;*.orf;*.rw2;*.pef;*.raf;*.srw" },
  ]);
  if (!f) return;
  const ext = (f.split(".").pop() || "").toLowerCase();
  if (PHOTO_EXTS.includes(ext)) {
    await openLoosePhoto(f);
    return;
  }
  const kind = VIDEO_EXTS.includes(ext) ? "video" : "audio";
  const entry = entryForFile(f, f.split(/[\\/]/).pop(), kind);
  await player.setQueue([entry], 0, true);
}

async function addFolderPath(dir) {
  try {
    await api.addFolder(dir);
    toast(t("player.folderAdded"));
    await refreshLibrary();
    await api.scan();
  } catch (err) {
    toast(err.message, true);
  }
}

function openUrlDialog() {
  const m = modal({
    title: t("dialog.urlTitle"),
    body: `<div class="field"><label>${esc(t("common.openUrl"))}</label>
      <input class="input" id="urlInput" placeholder="${esc(t("dialog.urlPlaceholder"))}" spellcheck="false" />
      <div class="hint" id="urlHint">${esc(t("player.urlInvalid"))}</div></div>`,
    foot: `<button class="btn" data-probe>${esc(t("dialog.urlProbe"))}</button>
           <button class="btn primary" data-play>${esc(t("dialog.urlPlay"))}</button>`,
  });
  const input = m.body.querySelector("#urlInput");
  const hint = m.body.querySelector("#urlHint");
  let info = null;
  setTimeout(() => input.focus(), 50);
  const probe = async () => {
    const u = input.value.trim();
    if (!/^[a-z]+:\/\//i.test(u)) { hint.textContent = t("player.urlInvalid"); return; }
    hint.textContent = t("player.urlChecking");
    try {
      info = await api.probeURL(u);
      hint.textContent = `${info.title || u} · ${info.live ? t("player.liveStream") : fmtTime(info.duration)} · ${info.videoCodec || info.audioCodec || ""}`;
    } catch (err) {
      info = null;
      hint.textContent = err.message;
    }
  };
  m.root.querySelector("[data-probe]").onclick = probe;
  const play = async () => {
    const u = input.value.trim();
    if (!/^[a-z]+:\/\//i.test(u)) { hint.textContent = t("player.urlInvalid"); return; }
    m.close();
    let meta = info;
    if (!meta) {
      try { meta = await api.probeURL(u); } catch (err) { toast(err.message, true); return; }
    }
    const entry = { id: "url:" + u, source: "url", url: u, kind: meta?.kind || "audio", title: meta?.title || u, artist: meta?.artist || "", album: "", duration: meta?.duration || 0, art: "", live: !!meta?.live };
    player.setQueue([entry], 0, true);
  };
  m.root.querySelector("[data-play]").onclick = play;
  input.addEventListener("keydown", (e) => { if (e.key === "Enter") play(); });
}

// ---------- import media ----------
let importOpen = false;

function openImportDialog() {
  if (importOpen) return;
  importOpen = true;
  const state = { step: S.scan && S.scan.running ? "progress" : "picker", result: null };
  const m = modal({
    title: t("import.title"),
    body: "",
    className: "import-modal",
    onClose: () => { importOpen = false; scanWatchers.delete(watcher); },
  });
  const body = m.body;
  const watcher = (st) => {
    if (!st) return;
    if (state.step !== "progress") return;
    if (st.phase === "done") {
      state.result = st;
      refreshLibrary().then(() => { state.step = "done"; render(); });
    } else if (st.phase === "cancelled" || st.phase === "error") {
      state.result = st;
      state.step = "done";
      render();
    } else {
      updateProgress(st);
    }
  };
  scanWatchers.add(watcher);

  function render() {
    if (state.step === "picker") {
      body.innerHTML = pickerHTML();
      bindPicker();
      loadSuggestions();
    } else if (state.step === "progress") {
      body.innerHTML = progressHTML();
      bindProgress();
      updateProgress(S.scan || {});
    } else {
      body.innerHTML = doneHTML(state.result || {});
      bindDone();
    }
  }

  function pickerHTML() {
    return `
      <div class="import-subtitle">${esc(t("import.subtitle"))}</div>
      <div class="import-drop" id="importDrop">
        <div class="import-drop-icon">${icon("folderPlus", 36)}</div>
        <div class="import-drop-title">${esc(t("import.dropTitle"))}</div>
        <div class="import-drop-hint">${esc(t("import.dropHint"))}</div>
        <button class="btn primary import-choose" data-choose>${esc(t("import.chooseFolder"))}</button>
      </div>
      <div class="import-secondary">
        <button class="btn" data-open-file>${icon("file", 15)} ${esc(t("import.openFile"))}</button>
        <button class="btn" data-add-url>${icon("link", 15)} ${esc(t("import.addUrl"))}</button>
      </div>
      <div class="import-section">
        <div class="import-section-title">${esc(t("import.suggestions"))}</div>
        <div class="import-chips" id="importChips"><span class="muted">${esc(t("common.loading"))}</span></div>
      </div>
      <div class="import-footnote">
        <div>${esc(t("import.supported"))}</div>
        <div>${esc(t("import.privacy"))}</div>
      </div>`;
  }

  function bindPicker() {
    body.querySelector("[data-choose]")?.addEventListener("click", () => chooseFolder());
    body.querySelector("#importDrop")?.addEventListener("click", (e) => {
      if (e.target.closest("[data-choose]")) return;
      chooseFolder();
    });
    body.querySelector("[data-open-file]")?.addEventListener("click", () => { m.close(); openMediaFile(); });
    body.querySelector("[data-add-url]")?.addEventListener("click", () => { m.close(); openUrlDialog(); });
  }

  async function chooseFolder() {
    const dir = await native.chooseDirectory(t("dialog.chooseFolder"));
    if (!dir) return;
    await startImport(dir);
  }

  async function startImport(dir) {
    const exists = (S.folders || []).some((f) => f.toLowerCase() === dir.toLowerCase());
    if (exists) {
      toast(t("import.folderExists"), true);
      return;
    }
    try {
      await api.addFolder(dir);
      await refreshLibrary();
      toast(t("import.folderAdded"));
      state.step = "progress";
      render();
      await api.scan();
    } catch (err) {
      toast(t("import.scanFailed", { err: err.message }), true);
    }
  }

  async function loadSuggestions() {
    const holder = body.querySelector("#importChips");
    if (!holder) return;
    try {
      const res = await api.suggestions();
      const list = (res && res.suggestions) || [];
      if (!list.length) {
        holder.innerHTML = `<span class="muted">${esc(t("import.noSuggestions") || "")}</span>`;
        return;
      }
      holder.innerHTML = list.map((sg) => {
        const label = sg.key === "music" ? t("import.music") : sg.key === "pictures" ? t("import.pictures") : sg.key === "videos" ? t("import.videos") : t("import.downloads");
        const focusIcon = sg.key === "videos" ? "film" : sg.key === "pictures" ? "image" : "folder";
        return `<button class="import-chip ${sg.added ? "added" : ""}" ${sg.added ? "disabled" : ""} data-suggest="${esc(sg.path)}">
          ${icon(focusIcon, 16)}
          <span class="chip-text"><b>${esc(label)}</b><small>${esc(sg.path)}</small></span>
          ${sg.added ? `<span class="chip-added">${esc(t("import.added"))}</span>` : ""}
        </button>`;
      }).join("");
      holder.querySelectorAll("[data-suggest]").forEach((btn) => {
        btn.addEventListener("click", () => startImport(btn.dataset.suggest));
      });
    } catch (err) {
      holder.innerHTML = `<span class="muted">${esc(err.message)}</span>`;
    }
  }

  function progressHTML() {
    return `
      <div class="import-progress">
        <div class="import-progress-pct" id="ipPct">0%</div>
        <div class="import-progress-title">${esc(t("import.scanning"))}</div>
        <div class="import-bar"><div class="import-bar-fill" id="ipBar"></div></div>
        <div class="import-count" id="ipCount"></div>
        <div class="import-current" id="ipCurrent"></div>
        <div class="import-actions">
          <button class="btn" data-cancel-scan>${esc(t("import.cancel"))}</button>
        </div>
      </div>`;
  }

  function bindProgress() {
    body.querySelector("[data-cancel-scan]")?.addEventListener("click", () => api.scanCancel());
  }

  function updateProgress(st) {
    const pct = st.total ? Math.min(100, Math.round((st.done / st.total) * 100)) : 0;
    const pctEl = body.querySelector("#ipPct");
    const bar = body.querySelector("#ipBar");
    const count = body.querySelector("#ipCount");
    const current = body.querySelector("#ipCurrent");
    if (pctEl) pctEl.textContent = pct + "%";
    if (bar) bar.style.width = pct + "%";
    if (count) count.textContent = t("import.scanCount", { done: st.done || 0, total: st.total || 0 });
    if (current) {
      const file = st.current ? String(st.current).split(/[\\/]/).pop() : "";
      current.textContent = file ? t("import.current", { file }) : "";
    }
  }

  function doneHTML(st) {
    const failed = st.phase === "error" || st.phase === "cancelled";
    const audio = (S.counts && S.counts.audio) || 0;
    const video = (S.counts && S.counts.video) || 0;
    const photo = (S.counts && S.counts.photo) || 0;
    return `
      <div class="import-done">
        <div class="import-done-icon ${failed ? "failed" : ""}">${icon(failed ? "close" : "check", 30)}</div>
        <div class="import-done-title">${esc(failed ? t("import.scanFailed", { err: st.error || t("player.scanCancelled") }) : t("import.doneTitle"))}</div>
        ${failed ? "" : `<div class="import-done-text">${esc(t("import.doneText", { total: st.total || 0, audio, video, photo }))}</div>`}
        <div class="import-done-actions">
          <button class="btn primary" data-browse>${esc(t("import.openLibrary"))}</button>
          <button class="btn" data-another>${esc(t("import.addAnother"))}</button>
        </div>
      </div>`;
  }

  function bindDone() {
    body.querySelector("[data-browse]")?.addEventListener("click", () => {
      m.close();
      navigate({ name: S.items.some((i) => i.kind === "video") ? "videos" : "songs" });
    });
    body.querySelector("[data-another]")?.addEventListener("click", () => {
      state.step = "picker";
      state.result = null;
      render();
    });
  }

  render();
}

function initDropOverlay() {
  const overlay = document.getElementById("dropOverlay");
  const text = document.getElementById("dropText");
  if (text) text.textContent = t("import.dropRelease");
  let depth = 0;
  const show = () => overlay?.classList.remove("hidden");
  const hide = () => overlay?.classList.add("hidden");
  window.addEventListener("dragenter", (e) => {
    if (!e.dataTransfer || ![...e.dataTransfer.types].includes("Files")) return;
    depth++;
    show();
  });
  window.addEventListener("dragover", (e) => {
    if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
    e.preventDefault();
  });
  window.addEventListener("dragleave", (e) => {
    if (!e.dataTransfer || ![...e.dataTransfer.types].includes("Files")) return;
    depth = Math.max(0, depth - 1);
    if (!depth) hide();
  });
  window.addEventListener("drop", (e) => {
    e.preventDefault();
    depth = 0;
    hide();
  });
}

// ---------- settings persistence ----------
let saveTimer = null;
const scanWatchers = new Set();
function saveSettings() {
  clearTimeout(saveTimer);
  saveTimer = null;
  const st = S.settings;
  st.volume = player.volume;
  st.muted = player.muted;
  st.repeat = player.repeat;
  st.shuffle = player.shuffle;
  api.saveSettings(st).catch((err) => toast(err.message, true));
  document.getElementById("btnVisual")?.classList.toggle("active", !!st.visualizer);
}

function saveSettingsDebounced() {
  clearTimeout(saveTimer);
  saveTimer = setTimeout(saveSettings, 500);
}

// ---------- keyboard ----------
function attachKeyboard() {
  document.addEventListener("keydown", (e) => {
    const tag = (e.target.tagName || "").toLowerCase();
    if (tag === "input" || tag === "textarea" || e.target.isContentEditable) return;
    if (document.querySelector("#modalRoot .backdrop")) return;
    if (document.getElementById("ctxMenu")) {
      if (e.key === "Escape") closeMenus();
      return;
    }
    if (isPhotoViewerOpen()) return;
    if (selectMode && e.key === "Escape") { exitSelection(); return; }
    if (fullscreen) showFsControls();
    if (e.key === " ") { e.preventDefault(); player.toggle(); return; }
    if (e.key === "ArrowLeft") { player.seekRelative(e.ctrlKey ? -30 : -5); return; }
    if (e.key === "ArrowRight") { player.seekRelative(e.ctrlKey ? 30 : 5); return; }
    if (e.key === "ArrowUp") { player.setVolume(clamp(player.volume + 0.05, 0, 1)); saveSettingsDebounced(); updatePlayerUI(); e.preventDefault(); return; }
    if (e.key === "ArrowDown") { player.setVolume(clamp(player.volume - 0.05, 0, 1)); saveSettingsDebounced(); updatePlayerUI(); e.preventDefault(); return; }
    if (e.key.toLowerCase() === "m") { player.setMuted(!player.muted); saveSettingsDebounced(); return; }
    if (e.key.toLowerCase() === "f") { toggleFullscreen(); return; }
    if (e.key.toLowerCase() === "s") { const on = player.toggleShuffle(); S.settings.shuffle = on; saveSettingsDebounced(); updatePlayerUI(); return; }
    if (e.key.toLowerCase() === "r") { const r = player.cycleRepeat(); S.settings.repeat = r; saveSettingsDebounced(); updatePlayerUI(); return; }
    if (e.key === "Escape") {
      if (fullscreen) { exitFullscreen(); return; }
      closeMenus();
      document.getElementById("eqPanel")?.classList.add("hidden");
      setNowPlayingOpen(false);
      const stage = document.getElementById("videoStage");
      if (stage && !stage.classList.contains("hidden")) closeVideoStage();
    }
    if (e.key === "MediaTrackNext") player.next(false);
    if (e.key === "MediaTrackPrevious") player.prev();
    if (e.key === "MediaPlayPause") player.toggle();
    if (e.altKey && ["1", "2", "3", "4", "5"].includes(e.key)) {
      e.preventDefault();
      const routes = { "1": "home", "2": "songs", "3": "albums", "4": "artists", "5": "videos" };
      navigate({ name: routes[e.key] });
      return;
    }
    if (e.ctrlKey && e.key.toLowerCase() === "o") { e.preventDefault(); openMediaFile(); return; }
    if (e.altKey && e.key.toLowerCase() === "p") {
      e.preventDefault();
      const list = sortItems(audioItems(), "title", false);
      if (list.length) playList(list, 0);
      return;
    }
  });
}

// ---------- init ----------
function initUI() {
  document.getElementById("btnVisual")?.classList.toggle("active", S.settings.visualizer !== false);
  document.querySelectorAll("[data-icon]").forEach((el) => {
    const map = { "folder-plus": "folderPlus" };
    el.innerHTML = icon(map[el.dataset.icon] || el.dataset.icon, 17);
  });
  applyStaticDark();
  npAura.attach(document.getElementById("npAura"), document.getElementById("npArtWrap"));
}

function applyStaticDark() {
  document.documentElement.dataset.theme = resolveTheme(S.settings.theme || "dark");
}

document.addEventListener("DOMContentLoaded", boot);
window.__player = player;
window.__vis = visualizer;

window.__prism = {
  addFolder: () => openImportDialog(),
  openImport: () => openImportDialog(),
  openUrlDialog,
  refreshLibrary,
  toast,
  settings: () => S.settings,
  shareMenu: openShareMenu,
  photoBgm: photoBgmState,
  openPath: handleOpenPath,
};



























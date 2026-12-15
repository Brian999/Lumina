// Photo viewer: capability-aware preview/tiling, canvas pan/zoom, smooth
// transitions without black flashes, slideshow with 15 effects, EXIF panel.
import { icon, esc, fmtBytes, toast, contextMenu } from "./ui.js";
import { t } from "./i18n.js";
import { api, native, bgmUrl } from "./api.js";
import { S, itemById } from "./store.js";

export const EFFECTS = ["fade", "push", "cover", "zoomIn", "zoomOut", "flip", "blur", "wipe", "wipeUp", "iris", "curtain", "rotate", "blinds", "parallax", "kenburns"];
const EFFECT_FALLBACK = {
  fade: "Fade", push: "Push", cover: "Cover", zoomIn: "Zoom in", zoomOut: "Zoom out", flip: "Flip",
  blur: "Blur dissolve", wipe: "Wipe", wipeUp: "Wipe up", iris: "Iris", curtain: "Curtain",
  rotate: "Rotate", blinds: "Blinds", parallax: "Parallax", kenburns: "Ken Burns",
};

let state = null;
let bound = false;
let imgClock = 0;
const imgCache = new Map(); // "id:w" -> {img,w,h,modTime,at}
const tileMem = new Map(); // key -> {img, order, failed}
let tileQueue = [];
let tileLoading = 0;
let tileClock = 0;

const BGM_FALLBACK = ["serene", "leisure", "brisk", "joyful", "tense", "festive"];
const bgm = {
  audio: null,
  fadeTimer: null,
  saveTimer: null,
  vol: 0,
  activeId: "",
  queue: [],
  wantPlaying: false,
};

function el(id) { return document.getElementById(id); }

export function isPhotoViewerOpen() {
  const v = el("photoViewer");
  return !!v && !v.classList.contains("hidden");
}

function fxLabel(id) {
  const key = "photo.fx." + id;
  const val = t(key);
  return val && val !== key ? val : (EFFECT_FALLBACK[id] || id);
}

// ---------- capability-aware decoding strategy ----------
function capability() {
  const s = S.system || {};
  const total = s.ramTotal || 8192;
  const avail = s.ramAvail || Math.round(total * 0.45);
  return { avail: Math.max(avail, 512), total, cores: s.cpuCores || 4 };
}

// On machines with enough free memory a single preview is opened and no tiling
// happens at all. Tiling is reserved for constrained machines or huge images.
function strategyFor(it) {
  const pm = it.photo || {};
  const w = pm.width || it.width || 0;
  const h = pm.height || it.height || 0;
  const cap = capability();
  if (!w || !h) return { tile: false, previewW: 2560, mp: 0, estMB: 0 };
  const mp = (w * h) / 1e6;
  const estMB = mp * 4 * 2.4;
  const huge = mp > 120;
  const enough = cap.avail > Math.max(1400, estMB * 2.5) && cap.cores >= 2;
  const tile = huge || !enough;
  const previewW = (!tile && mp > 18 && cap.avail > 2500) ? 3840 : 2560;
  return { tile, previewW, mp, estMB };
}

function previewUrl(it, w) {
  return `/api/photo/preview/${encodeURIComponent(it.id)}?w=${w}&v=${it.modTime || 0}`;
}

function cacheKey(it, w) { return `${it.id}:${w}:${it.modTime || 0}`; }

function getCached(it, w) {
  const rec = imgCache.get(cacheKey(it, w));
  if (rec && rec.img && rec.img.complete && rec.img.naturalWidth > 0) {
    rec.at = ++imgClock;
    return rec;
  }
  return null;
}

function loadImageFor(it, w) {
  return new Promise((resolve, reject) => {
    const key = cacheKey(it, w);
    const img = new Image();
    img.decoding = "async";
    img.onload = () => {
      const rec = { img, w: img.naturalWidth, h: img.naturalHeight, modTime: it.modTime || 0, at: ++imgClock };
      imgCache.set(key, rec);
      pruneCache();
      resolve(rec);
    };
    img.onerror = () => reject(new Error("load failed"));
    img.src = previewUrl(it, w);
  });
}

function pruneCache() {
  const MAX = 5;
  if (imgCache.size <= MAX) return;
  const entries = [...imgCache.entries()].sort((a, b) => a[1].at - b[1].at);
  for (let i = 0; i < entries.length - MAX; i++) imgCache.delete(entries[i][0]);
}

function preloadAround(idx) {
  if (!state) return;
  // Low-memory machines decode on demand only.
  if (capability().avail < 1200) return;
  for (const off of [1, -1]) {
    const it = state.items[idx + off];
    if (!it) continue;
    const strat = strategyFor(it);
    if (getCached(it, strat.previewW)) continue;
    loadImageFor(it, strat.previewW).then(() => {
      if (state && state.anim && state.anim.b) scheduleDraw();
    }).catch(() => {});
  }
}

// ---------- open / close ----------
export function closePhotoViewer() {
  if (!state) return;
  const wasFullscreen = !!state.fullscreen;
  stopSlideshow();
  clearTimeout(state.pendingTimer);
  clearTimeout(state.uiTimer);
  state = null;
  const v = el("photoViewer");
  if (v) { v.classList.add("hidden"); v.classList.remove("pv-ui-hidden"); }
  el("pvBgmPop")?.classList.add("hidden");
  el("pvBgmBtn")?.classList.remove("is-open");
  el("pvFullscreen")?.classList.remove("active");
  document.body.classList.remove("pv-open");
  // Release decoded previews/tiles; on low-memory machines clear everything.
  tileMem.clear();
  tileQueue = [];
  if (capability().avail < 2500) imgCache.clear();
  if (wasFullscreen) { try { api.setFullscreen(false).catch(() => {}); } catch { /* ignore */ } }
}

// ---------- photo viewer fullscreen ----------
async function enterPhotoFullscreen() {
  if (!state || state.fullscreen) return;
  state.fullscreen = true;
  updateFullscreenButton();
  try { await api.setFullscreen(true); } catch { /* dev */ }
}

async function exitPhotoFullscreen() {
  if (!state || !state.fullscreen) return;
  state.fullscreen = false;
  updateFullscreenButton();
  try { await api.setFullscreen(false); } catch { /* dev */ }
}

function togglePhotoFullscreen() {
  if (!state) return;
  if (state.fullscreen) exitPhotoFullscreen();
  else enterPhotoFullscreen();
}

function updateFullscreenButton() {
  const b = el("pvFullscreen");
  if (!b || !state) return;
  b.classList.toggle("active", !!state.fullscreen);
  b.title = t(state.fullscreen ? "player.exitFullscreen" : "player.fullscreen");
}

// ---------- auto-hiding controls during slideshow ----------
function showViewerControls() {
  if (!state) return;
  state.uiHidden = false;
  el("photoViewer")?.classList.remove("pv-ui-hidden");
  clearTimeout(state.uiTimer);
  state.uiTimer = null;
  if (state.slide.playing && !state.bgmOpen) {
    state.uiTimer = setTimeout(() => {
      if (!state || !state.slide.playing || state.bgmOpen) return;
      state.uiHidden = true;
      el("photoViewer")?.classList.add("pv-ui-hidden");
    }, 3000);
  }
}

// ---------- slideshow background music ----------
function bgmIds() {
  const list = (S.bgmTracks || []).map((x) => (typeof x === "string" ? x : x && x.id)).filter(Boolean);
  return list.length ? list : BGM_FALLBACK.slice();
}

function bgmConfig() {
  const st = S.settings || {};
  const ids = bgmIds();
  let mode = st.photoBgmMode;
  if (mode !== "off" && mode !== "single" && mode !== "list") mode = "list";
  let single = st.photoBgmTrack;
  if (!ids.includes(single)) single = ids[0] || "serene";
  const list = Array.isArray(st.photoBgmTracks) ? st.photoBgmTracks.filter((id) => ids.includes(id)) : [];
  let volume = Number(st.photoBgmVolume);
  if (!Number.isFinite(volume)) volume = 55;
  volume = Math.max(0, Math.min(100, Math.round(volume)));
  return { mode, single, list, volume, ids };
}

function bgmPlaylist(cfg) {
  const selected = cfg.list.length ? cfg.list : cfg.ids;
  return cfg.ids.filter((id) => selected.includes(id));
}

function persistBgmNow() {
  clearTimeout(bgm.saveTimer);
  bgm.saveTimer = null;
  api.saveSettings(S.settings).catch(() => {});
}

function persistBgm() {
  clearTimeout(bgm.saveTimer);
  bgm.saveTimer = setTimeout(() => { bgm.saveTimer = null; api.saveSettings(S.settings).catch(() => {}); }, 200);
}

function bgmAudio() {
  if (bgm.audio) return bgm.audio;
  const a = el("pvBgmAudio") || new Audio();
  a.preload = "auto";
  a.addEventListener("ended", onBgmEnded);
  a.addEventListener("error", () => { console.warn("bgm: track failed to load"); });
  bgm.audio = a;
  return a;
}

function stopBgmFade() {
  if (bgm.fadeTimer) {
    clearInterval(bgm.fadeTimer);
    bgm.fadeTimer = null;
  }
}

function fadeBgm(target, ms, done) {
  const a = bgmAudio();
  target = Math.max(0, Math.min(1, target));
  stopBgmFade();
  const from = bgm.vol || 0;
  const start = performance.now();
  if (ms <= 0) {
    bgm.vol = target;
    try { a.volume = target; } catch { /* ignore */ }
    if (done) done();
    return;
  }
  const tick = () => {
    const t = Math.min(1, (performance.now() - start) / ms);
    const v = from + (target - from) * t;
    bgm.vol = v;
    try { a.volume = Math.max(0, Math.min(1, v)); } catch { /* ignore */ }
    if (t >= 1) {
      stopBgmFade();
      if (done) done();
    }
  };
  bgm.fadeTimer = setInterval(tick, 32);
  tick();
}

function updateBgmButton() {
  const b = el("pvBgmBtn");
  if (!b) return;
  const cfg = bgmConfig();
  b.classList.toggle("active", cfg.mode !== "off");
  b.title = t("photo.bgm") + (cfg.mode === "off" ? " · " + t("photo.bgmOff") : "");
}

function syncBgmPlayingRows() {
  const listEl = el("pvBgmList");
  if (!listEl) {
    updateBgmButton();
    return;
  }
  listEl.querySelectorAll("[data-bgm-id]").forEach((row) => {
    row.classList.toggle("playing", bgm.wantPlaying && row.dataset.bgmId === bgm.activeId && bgm.queue.length > 0);
  });
  updateBgmButton();
}

function startBgm() {
  if (!state) return;
  const cfg = bgmConfig();
  if (cfg.mode === "off") {
    resetBgm();
    return;
  }
  const queue = cfg.mode === "single" ? [cfg.single] : bgmPlaylist(cfg);
  if (!queue.length) return;
  const a = bgmAudio();
  bgm.queue = queue;
  let idx = queue.indexOf(bgm.activeId);
  if (idx < 0) idx = 0;
  const id = queue[idx];
  a.loop = cfg.mode === "single" || queue.length === 1;
  if (bgm.activeId !== id) {
    bgm.activeId = id;
    a.src = bgmUrl(id);
    a.load();
  } else if (a.ended) {
    try { a.currentTime = 0; } catch { /* ignore */ }
  }
  bgm.wantPlaying = true;
  a.muted = false;
  try { a.volume = bgm.vol || 0; } catch { /* ignore */ }
  const p = a.play();
  if (p && p.catch) p.catch(() => {});
  fadeBgm(cfg.volume / 100, 700);
  syncBgmPlayingRows();
}

function pauseBgm() {
  bgm.wantPlaying = false;
  const a = bgm.audio;
  if (!a) {
    updateBgmButton();
    return;
  }
  stopBgmFade();
  fadeBgm(0, 260, () => { try { a.pause(); } catch { /* ignore */ } });
  syncBgmPlayingRows();
}

function resetBgm() {
  bgm.wantPlaying = false;
  stopBgmFade();
  const a = bgm.audio;
  if (a) {
    try { a.pause(); a.currentTime = 0; a.loop = false; } catch { /* ignore */ }
  }
  bgm.vol = 0;
  syncBgmPlayingRows();
}

function onBgmEnded() {
  if (!state || !state.slide.playing || !bgm.wantPlaying) return;
  const cfg = bgmConfig();
  if (cfg.mode !== "list") return;
  const queue = bgmPlaylist(cfg);
  if (!queue.length) return;
  bgm.queue = queue;
  const a = bgmAudio();
  if (queue.length === 1) {
    a.loop = true;
    try { a.currentTime = 0; } catch { /* ignore */ }
    const p = a.play();
    if (p && p.catch) p.catch(() => {});
    return;
  }
  let idx = queue.indexOf(bgm.activeId);
  idx = (idx + 1) % queue.length;
  const id = queue[idx];
  bgm.activeId = id;
  a.loop = false;
  a.src = bgmUrl(id);
  a.load();
  a.volume = 0;
  bgm.vol = 0;
  const p = a.play();
  if (p && p.catch) p.catch(() => {});
  fadeBgm(cfg.volume / 100, 500);
  syncBgmPlayingRows();
}

function applyBgmChange() {
  updateBgmButton();
  if (!state || !state.slide.playing) {
    if (bgm.wantPlaying) resetBgm();
    return;
  }
  const cfg = bgmConfig();
  if (cfg.mode === "off") {
    resetBgm();
    return;
  }
  const queue = cfg.mode === "single" ? [cfg.single] : bgmPlaylist(cfg);
  if (!queue.length) {
    resetBgm();
    return;
  }
  bgm.queue = queue;
  if (!queue.includes(bgm.activeId)) bgm.activeId = "";
  const a = bgmAudio();
  a.loop = cfg.mode === "single" || queue.length === 1;
  startBgm();
}

function renderBgmPanel() {
  if (!state) return;
  const cfg = bgmConfig();
  document.querySelectorAll("#pvBgmModes [data-bgm-mode]").forEach((btn) => {
    const m = btn.dataset.bgmMode;
    btn.classList.toggle("active", m === cfg.mode);
    btn.textContent = t(m === "off" ? "photo.bgmOff" : m === "single" ? "photo.bgmSingle" : "photo.bgmLoop");
  });
  const selected = bgmPlaylist(cfg);
  const listEl = el("pvBgmList");
  if (listEl) {
    listEl.innerHTML = cfg.ids.map((id) => {
      const on = cfg.mode === "single" ? id === cfg.single : (cfg.mode === "list" ? selected.includes(id) : id === cfg.single);
      return `<button type="button" class="pv-bgm-track${on ? " active" : ""}" data-bgm-id="${esc(id)}">
        <span class="pv-bgm-check"></span>
        <span class="pv-bgm-info"><span class="pv-bgm-name">${esc(t("bgm." + id + ".title"))}</span><span class="pv-bgm-sub">${esc(t("bgm." + id + ".sub"))}</span></span>
        <span class="pv-bgm-now"></span>
      </button>`;
    }).join("");
  }
  const vol = el("pvBgmVol");
  if (vol) vol.value = String(cfg.volume);
  const vv = el("pvBgmVolVal");
  if (vv) vv.textContent = cfg.volume + "%";
  syncBgmPlayingRows();
}

function toggleBgmPanel(force) {
  const pop = el("pvBgmPop");
  if (!pop || !state) return;
  const open = typeof force === "boolean" ? force : pop.classList.contains("hidden");
  pop.classList.toggle("hidden", !open);
  el("pvBgmBtn")?.classList.toggle("is-open", open);
  state.bgmOpen = open;
  if (open) {
    clearTimeout(state.uiTimer);
    state.uiTimer = null;
    renderBgmPanel();
  }
  if (state.slide.playing) showViewerControls();
}

export function photoBgmState() {
  const cfg = bgmConfig();
  const a = bgm.audio;
  return {
    mode: cfg.mode,
    single: cfg.single,
    tracks: bgmPlaylist(cfg),
    volume: cfg.volume,
    activeId: bgm.activeId,
    wantPlaying: bgm.wantPlaying,
    paused: a ? a.paused : true,
    time: a ? a.currentTime : 0,
    duration: a ? (Number.isFinite(a.duration) ? a.duration : 0) : 0,
    actualVolume: a ? a.volume : 0,
    loop: a ? a.loop : false,
    src: a ? a.src : "",
  };
}

export function openPhotoViewer(items, index) {
  const list = (items || []).filter((i) => i && i.kind === "photo");
  if (!list.length) return;
  const v = el("photoViewer");
  if (!v) return;
  if (!bound) bindOnce();
  v.classList.remove("hidden");
  v.classList.remove("pv-ui-hidden");
  document.body.classList.add("pv-open");
  const st = S.settings || {};
  let savedEffect = st.photoEffect || localStorage.getItem("lumina.fx") || "auto";
  if (savedEffect !== "auto" && !EFFECTS.includes(savedEffect)) savedEffect = "auto";
  const savedInterval = parseInt(st.photoSlideInterval || localStorage.getItem("lumina.interval") || "4000", 10) || 4000;
  state = {
    items: list,
    idx: Math.max(0, Math.min(index || 0, list.length - 1)),
    rec: null,
    origW: 0,
    origH: 0,
    strategy: { tile: false, previewW: 2560 },
    fitScale: 1,
    scale: 1,
    tx: 0,
    ty: 0,
    minScale: 0.02,
    maxScale: 5,
    pointers: new Map(),
    pinchDist: 0,
    dragging: false,
    lastX: 0,
    lastY: 0,
    drawQueued: false,
    tileTimer: null,
    pending: null,
    anim: null,
    meta: null,
    panelOpen: false,
    kb: { scale: 1, x: 0, y: 0 },
    fullscreen: false,
    uiHidden: false,
    uiTimer: null,
    bgmOpen: false,
    slide: { playing: false, timer: null, interval: savedInterval, effect: savedEffect, autoIdx: 0, start: 0, kbTarget: 1.06, kbDriftX: 0, kbDriftY: 0 },
  };
  el("pvBgmPop")?.classList.add("hidden");
  el("pvBgmBtn")?.classList.remove("is-open");
  initControls();
  const it = currentItem();
  updateChrome(it);
  renderPanel();
  const strat = strategyFor(it);
  const cached = getCached(it, strat.previewW);
  if (cached) {
    setCurrentRec(cached, strat);
    preloadAround(state.idx);
  } else {
    loadImageFor(it, strat.previewW).then((rec) => {
      if (!state || currentItem() !== it) return;
      setCurrentRec(rec, strat);
      preloadAround(state.idx);
    }).catch(() => {
      if (state) el("pvPanelBody").innerHTML = `<div class="hint">${esc(t("photo.loadFailed"))}</div>`;
    });
  }
}

function setCurrentRec(rec, strat) {
  const it = currentItem();
  state.rec = rec;
  state.strategy = strat;
  const pm = it.photo || {};
  state.origW = pm.width || it.width || rec.w;
  state.origH = pm.height || it.height || rec.h;
  state.meta = null;
  fitToScreen(false);
  scheduleDraw();
}

function currentItem() { return state ? state.items[state.idx] : null; }

function updateChrome(it) {
  if (!state || !it) return;
  el("pvTitle").textContent = it.title || "";
  el("pvCounter").textContent = `${state.idx + 1} / ${state.items.length}`;
}

function initControls() {
  const fx = el("pvEffect");
  if (fx) {
    const auto = t("photo.fx.auto");
    fx.innerHTML = `<option value="auto">${esc(auto && auto !== "photo.fx.auto" ? auto : "Auto mix")}</option>` +
      EFFECTS.map((id) => `<option value="${id}">${esc(fxLabel(id))}</option>`).join("");
    fx.value = state.slide.effect || "auto";
  }
  const iv = el("pvInterval");
  if (iv) iv.value = String(state.slide.interval);
  updateSlideButton();
  updateFullscreenButton();
  updateBgmButton();
}

function updateSlideButton() {
  const btn = el("pvSlide");
  if (!btn || !state) return;
  btn.classList.toggle("playing", state.slide.playing);
  btn.title = t(state.slide.playing ? "photo.slideshowStop" : "photo.slideshow");
}

let controlsBound = false;
function bindOnce() {
  if (bound) return;
  bound = true;
  const v = el("photoViewer");
  const stage = el("pvStage");
  el("pvBack").addEventListener("click", closePhotoViewer);
  el("pvPrev").addEventListener("click", () => step(-1));
  el("pvNext").addEventListener("click", () => step(1));
  el("pvZoomIn").addEventListener("click", () => zoomBy(1.25));
  el("pvZoomOut").addEventListener("click", () => zoomBy(0.8));
  el("pvFit").addEventListener("click", () => fitToScreen(true));
  el("pvOne").addEventListener("click", () => setZoom(1));
  el("pvSlide").addEventListener("click", () => {
    if (!state) return;
    if (state.slide.playing) {
      stopSlideshow();
      exitPhotoFullscreen();
    } else {
      startSlideshow();
    }
  });
  el("pvFullscreen").addEventListener("click", togglePhotoFullscreen);
  el("pvWinMin").addEventListener("click", () => {
    if (S.settings && S.settings.minimizeToTray !== false) api.hideWindow();
    else native.minimise();
  });
  el("pvWinMax").addEventListener("click", () => native.toggleMaximise());
  el("pvWinClose").addEventListener("click", () => native.quit());
  el("pvEffect").addEventListener("change", (e) => {
    if (!state) return;
    state.slide.effect = e.target.value || "auto";
    localStorage.setItem("lumina.fx", state.slide.effect);
    S.settings.photoEffect = state.slide.effect;
    api.saveSettings(S.settings).catch(() => {});
  });
  el("pvInterval").addEventListener("change", (e) => {
    if (!state) return;
    state.slide.interval = parseInt(e.target.value, 10) || 4000;
    localStorage.setItem("lumina.interval", String(state.slide.interval));
    S.settings.photoSlideInterval = state.slide.interval;
    api.saveSettings(S.settings).catch(() => {});
    if (state.slide.playing) { state.slide.start = performance.now(); scheduleNext(); }
  });
  el("pvShare").addEventListener("click", (e) => {
    const it = currentItem();
    if (!it) return;
    const r = e.currentTarget.getBoundingClientRect();
    if (window.__prism && window.__prism.shareMenu) window.__prism.shareMenu(r.left, r.bottom + 6, { path: it.path });
  });
  el("pvBgmBtn").addEventListener("click", (e) => {
    e.stopPropagation();
    toggleBgmPanel();
  });
  document.querySelectorAll("#pvBgmModes [data-bgm-mode]").forEach((btn) => {
    btn.addEventListener("click", () => {
      if (!state) return;
      S.settings.photoBgmMode = btn.dataset.bgmMode;
      persistBgmNow();
      renderBgmPanel();
      applyBgmChange();
    });
  });
  el("pvBgmList").addEventListener("click", (e) => {
    if (!state) return;
    const row = e.target.closest("[data-bgm-id]");
    if (!row) return;
    const id = row.dataset.bgmId;
    const cfg = bgmConfig();
    if (cfg.mode === "list") {
      const sel = bgmPlaylist(cfg).slice();
      const i = sel.indexOf(id);
      if (i >= 0) {
        if (sel.length <= 1) return;
        sel.splice(i, 1);
      } else {
        sel.push(id);
      }
      S.settings.photoBgmMode = "list";
      S.settings.photoBgmTracks = cfg.ids.filter((x) => sel.includes(x));
    } else {
      S.settings.photoBgmTrack = id;
      if (cfg.mode === "off") S.settings.photoBgmMode = "single";
    }
    persistBgmNow();
    renderBgmPanel();
    applyBgmChange();
  });
  el("pvBgmVol").addEventListener("input", (e) => {
    const v = Math.max(0, Math.min(100, parseInt(e.target.value, 10) || 0));
    S.settings.photoBgmVolume = v;
    const vv = el("pvBgmVolVal");
    if (vv) vv.textContent = v + "%";
    if (bgm.wantPlaying) fadeBgm(v / 100, 140);
    persistBgm();
  });
  document.addEventListener("pointerdown", (e) => {
    if (!state || !state.bgmOpen) return;
    if (e.target && e.target.closest && e.target.closest(".pv-bgm-wrap")) return;
    toggleBgmPanel(false);
  }, true);
  el("pvInfoBtn").addEventListener("click", () => togglePanel());
  el("pvPanelClose").addEventListener("click", () => togglePanel(false));

  stage.addEventListener("wheel", (e) => {
    if (!state || state.anim) return;
    e.preventDefault();
    if (state.slide.playing && state.uiHidden) { showViewerControls(); return; }
    const rect = stage.getBoundingClientRect();
    const mx = e.clientX - rect.left;
    const my = e.clientY - rect.top;
    if (state.slide.playing) pausePlaybackOnly();
    const pinch = e.ctrlKey || e.metaKey;
    const factor = Math.exp(-e.deltaY * (pinch ? 0.012 : 0.0015));
    zoomAt(factor, mx, my);
  }, { passive: false });

  stage.addEventListener("pointerdown", (e) => {
    if (!state || state.anim) return;
    if (state.slide.playing && state.uiHidden) { showViewerControls(); return; }
    if (state.slide.playing) pausePlaybackOnly();
    stage.setPointerCapture?.(e.pointerId);
    state.pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (state.pointers.size === 1) {
      state.dragging = true;
      state.lastX = e.clientX;
      state.lastY = e.clientY;
    } else if (state.pointers.size === 2) {
      const [a, b] = [...state.pointers.values()];
      state.pinchDist = Math.hypot(a.x - b.x, a.y - b.y);
    }
  });
  stage.addEventListener("pointermove", (e) => {
    if (!state || !state.pointers.has(e.pointerId)) return;
    state.pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (state.pointers.size === 2) {
      const [a, b] = [...state.pointers.values()];
      const d = Math.hypot(a.x - b.x, a.y - b.y);
      if (state.pinchDist > 0) {
        const rect = stage.getBoundingClientRect();
        zoomAt(d / state.pinchDist, (a.x + b.x) / 2 - rect.left, (a.y + b.y) / 2 - rect.top);
      }
      state.pinchDist = d;
      return;
    }
    if (state.dragging) {
      const dx = e.clientX - state.lastX;
      const dy = e.clientY - state.lastY;
      state.lastX = e.clientX;
      state.lastY = e.clientY;
      state.tx += dx;
      state.ty += dy;
      clampPan();
      scheduleDraw();
      scheduleTiles();
    }
  });
  const up = (e) => {
    if (!state) return;
    state.pointers.delete(e.pointerId);
    if (state.pointers.size === 0) state.dragging = false;
    state.pinchDist = 0;
    scheduleTiles();
  };
  stage.addEventListener("pointerup", up);
  stage.addEventListener("pointercancel", up);
  stage.addEventListener("dblclick", () => {
    if (!state || state.anim) return;
    if (state.scale > state.fitScale * 1.15) fitToScreen(true);
    else setZoom(state.fitScale * 2);
  });
  document.addEventListener("keydown", (e) => {
    if (!isPhotoViewerOpen()) return;
    if (state && state.slide.playing) showViewerControls();
    const key = e.key;
    if (key === "Escape") {
      e.preventDefault(); e.stopImmediatePropagation();
      if (state && state.bgmOpen) toggleBgmPanel(false);
      else if (state && state.fullscreen) exitPhotoFullscreen();
      else closePhotoViewer();
      return;
    }
    if (key === "f" || key === "F") { e.preventDefault(); e.stopImmediatePropagation(); togglePhotoFullscreen(); return; }
    if (key === "ArrowLeft") { e.preventDefault(); e.stopImmediatePropagation(); step(-1); return; }
    if (key === "ArrowRight") { e.preventDefault(); e.stopImmediatePropagation(); step(1); return; }
    if (key === " " || key === "p" || key === "P") {
      e.preventDefault(); e.stopImmediatePropagation();
      if (state) {
        if (state.slide.playing) { stopSlideshow(); exitPhotoFullscreen(); }
        else startSlideshow();
      }
      return;
    }
    if (key === "+" || key === "=") { zoomBy(1.25); return; }
    if (key === "-") { zoomBy(0.8); return; }
    if (key === "0") { fitToScreen(true); return; }
    if (key === "1") { setZoom(1); return; }
    if (key === "i" || key === "I") { togglePanel(); }
  }, true);
  window.addEventListener("resize", () => {
    if (!state || !isPhotoViewerOpen()) return;
    if (state.rec) fitToScreen(false);
  });
  // Any pointer/touch movement during a slideshow reveals the controls again.
  document.addEventListener("mousemove", () => {
    if (isPhotoViewerOpen() && state && state.slide.playing) showViewerControls();
  }, { passive: true });
  document.addEventListener("touchstart", () => {
    if (isPhotoViewerOpen() && state && state.slide.playing) showViewerControls();
  }, { passive: true });
  document.addEventListener("visibilitychange", () => {
    if (document.hidden && state && state.slide.playing) pausePlaybackOnly();
  });
}

// ---------- geometry / transforms ----------
function stageSize() {
  const s = el("pvStage");
  return { w: s.clientWidth, h: s.clientHeight };
}

function fitRectFor(w, h) {
  const { w: sw, h: sh } = stageSize();
  const s = Math.min(sw / w, sh / h) * 0.96;
  return { s, x: (sw - w * s) / 2, y: (sh - h * s) / 2, w: w * s, h: h * s };
}

function currentRect() {
  return { x: state.tx, y: state.ty, w: state.origW * state.scale, h: state.origH * state.scale };
}

function fitToScreen(resetKb) {
  if (!state || !state.origW) return;
  if (resetKb) state.kb = { scale: 1, x: 0, y: 0 };
  const fr = fitRectFor(state.origW, state.origH);
  state.fitScale = fr.s;
  state.scale = fr.s;
  state.minScale = Math.min(0.02, fr.s * 0.5);
  state.maxScale = 5;
  state.tx = fr.x;
  state.ty = fr.y;
  updateZoomLabel();
  scheduleDraw();
  scheduleTiles();
}

function clampPan() {
  if (!state || !state.origW) return;
  const { w, h } = stageSize();
  const iw = state.origW * state.scale;
  const ih = state.origH * state.scale;
  const margin = 80;
  if (iw <= w) state.tx = (w - iw) / 2;
  else state.tx = Math.min(margin, Math.max(w - iw - margin, state.tx));
  if (ih <= h) state.ty = (h - ih) / 2;
  else state.ty = Math.min(margin, Math.max(h - ih - margin, state.ty));
}

function resetKb() { if (state) state.kb = { scale: 1, x: 0, y: 0 }; }

function zoomAt(factor, mx, my) {
  if (!state) return;
  resetKb();
  const old = state.scale;
  const next = Math.max(state.minScale, Math.min(state.maxScale, old * factor));
  if (next === old) return;
  state.tx = mx - (mx - state.tx) * (next / old);
  state.ty = my - (my - state.ty) * (next / old);
  state.scale = next;
  clampPan();
  updateZoomLabel();
  scheduleDraw();
  scheduleTiles();
}

function zoomBy(f) {
  if (!state) return;
  const { w, h } = stageSize();
  zoomAt(f, w / 2, h / 2);
}

function setZoom(target) {
  if (!state) return;
  resetKb();
  const { w, h } = stageSize();
  zoomAt(target / state.scale, w / 2, h / 2);
}

function updateZoomLabel() {
  if (state) el("pvZoomLabel").textContent = Math.round(state.scale * 100) + "%";
}

// ---------- navigation / transitions ----------
function pickEffect() {
  if (!state) return "fade";
  if (state.slide.effect && state.slide.effect !== "auto") return state.slide.effect;
  const id = EFFECTS[state.slide.autoIdx % EFFECTS.length];
  state.slide.autoIdx++;
  return id;
}

function step(delta) {
  if (!state) return;
  if (state.slide.playing) {
    // restart the slide timer on manual navigation
    state.slide.start = performance.now();
    resetKb();
  }
  const next = state.idx + delta;
  if (next < 0 || next >= state.items.length) return;
  goTo(next, delta, pickEffect());
}

function goTo(idx, dir, effect, done) {
  if (!state) return;
  const it = state.items[idx];
  if (!it) return;
  const token = (state.pending && state.pending.token || 0) + 1;
  state.pending = { idx, token };
  const strat = strategyFor(it);
  const cached = getCached(it, strat.previewW);
  if (cached) {
    state.pending = null;
    startTransition(idx, cached, strat, dir, effect, done);
    return;
  }
  // Keep the current image on screen while the next one decodes.
  loadImageFor(it, strat.previewW).then((rec) => {
    if (!state || !state.pending || state.pending.token !== token) return;
    state.pending = null;
    startTransition(idx, rec, strat, dir, effect, done);
  }).catch(() => {
    if (state && state.pending && state.pending.token === token) state.pending = null;
  });
}

function startTransition(idx, rec, strat, dir, effect, done) {
  const it = state.items[idx];
  const prevRec = state.rec;
  const prevOrigW = state.origW, prevOrigH = state.origH;
  const prevRect = currentRect();
  const pm = it.photo || {};
  const newW = pm.width || it.width || rec.w;
  const newH = pm.height || it.height || rec.h;
  const fr = fitRectFor(newW, newH);
  const newRect = { x: fr.x, y: fr.y, w: newW * fr.s, h: newH * fr.s };
  state.idx = idx;
  updateChrome(it);
  state.meta = null;
  state.strategy = strat;
  if (state.panelOpen) loadMeta();
  renderPanel();
  if (!prevRec) {
    // first image: no transition needed
    state.rec = rec;
    state.origW = newW;
    state.origH = newH;
    fitToScreen(false);
    preloadAround(idx);
    if (done) done();
    return;
  }
  state.origW = newW;
  state.origH = newH;
  state.fitScale = fr.s;
  state.kb = { scale: 1, x: 0, y: 0 };
  const dur = state.slide.playing ? 950 : 560;
  state.anim = {
    a: prevRec, b: rec, aRect: prevRect, bRect: newRect, aw: prevOrigW, ah: prevOrigH, bw: newW, bh: newH,
    effect: effect || "fade", dir: dir >= 0 ? 1 : -1, start: performance.now(), dur,
    onDone: () => {
      state.rec = rec;
      fitToScreen(false);
      preloadAround(state.idx);
      if (done) done();
    },
  };
  scheduleDraw();
}

// ---------- drawing ----------
function scheduleDraw() {
  if (!state || state.drawQueued) return;
  state.drawQueued = true;
  requestAnimationFrame(frame);
}

function frame(now) {
  if (!state) return;
  state.drawQueued = false;
  draw(now);
  if (state.anim) { scheduleDraw(); return; }
  if (state.slide.playing) {
    // Ken Burns motion + animation loop while slideshow is running
    updateKenBurns(now);
    scheduleDraw();
  }
}

function easeInOutCubic(p) { return p < 0.5 ? 4 * p * p * p : 1 - Math.pow(-2 * p + 2, 3) / 2; }
function easeOutCubic(p) { return 1 - Math.pow(1 - p, 3); }

function updateKenBurns(now) {
  const sl = state.slide;
  const t = Math.min(1, Math.max(0, (now - sl.start) / Math.max(1, sl.interval)));
  const e = easeOutCubic(t);
  state.kb = {
    scale: 1 + (sl.kbTarget - 1) * e,
    x: sl.kbDriftX * e,
    y: sl.kbDriftY * e,
  };
}

function canvasCtx() {
  const canvas = el("pvCanvas");
  const { w, h } = stageSize();
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  if (canvas.width !== Math.floor(w * dpr) || canvas.height !== Math.floor(h * dpr)) {
    canvas.width = Math.floor(w * dpr);
    canvas.height = Math.floor(h * dpr);
  }
  const ctx = canvas.getContext("2d");
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  return { ctx, w, h, dpr };
}

function draw(now) {
  if (!state) return;
  const canvas = el("pvCanvas");
  if (!canvas) return;
  const { ctx, w, h } = canvasCtx();
  ctx.clearRect(0, 0, w, h);
  ctx.fillStyle = "#0b0b0c";
  ctx.fillRect(0, 0, w, h);
  if (state.anim) {
    const a = state.anim;
    const raw = Math.min(1, Math.max(0, (now - a.start) / a.dur));
    const p = easeInOutCubic(raw);
    drawEffect(ctx, a, p, raw, w, h);
    if (raw >= 1) {
      const done = a.onDone;
      state.anim = null;
      if (done) done();
    }
    return;
  }
  if (!state.rec) return;
  const kb = state.kb;
  ctx.save();
  ctx.translate(w / 2 + kb.x, h / 2 + kb.y);
  ctx.scale(kb.scale, kb.scale);
  ctx.translate(-w / 2, -h / 2);
  ctx.imageSmoothingEnabled = state.scale < 1.5;
  ctx.imageSmoothingQuality = "high";
  ctx.drawImage(state.rec.img, state.tx, state.ty, state.origW * state.scale, state.origH * state.scale);
  drawTiles(ctx);
  ctx.restore();
}

function drawRec(ctx, rec, rect, opts = {}) {
  if (!rec || !rec.img) return;
  ctx.save();
  ctx.globalAlpha = opts.alpha == null ? 1 : Math.max(0, Math.min(1, opts.alpha));
  if (opts.filter) ctx.filter = opts.filter;
  const cx = rect.x + rect.w / 2 + (opts.dx || 0);
  const cy = rect.y + rect.h / 2 + (opts.dy || 0);
  ctx.translate(cx, cy);
  if (opts.rotate) ctx.rotate(opts.rotate);
  const sc = opts.scale == null ? 1 : opts.scale;
  const sx = (opts.scaleX == null ? 1 : opts.scaleX) * sc;
  const sy = (opts.scaleY == null ? 1 : opts.scaleY) * sc;
  if (sx < 0.001 || sy < 0.001) { ctx.restore(); return; }
  ctx.scale(sx, sy);
  ctx.imageSmoothingEnabled = true;
  ctx.imageSmoothingQuality = "high";
  ctx.drawImage(rec.img, -rect.w / 2, -rect.h / 2, rect.w, rect.h);
  ctx.restore();
}

function drawEffect(ctx, a, p, raw, W, H) {
  const A = a.aRect, B = a.bRect, dir = a.dir;
  const effect = a.effect;
  switch (effect) {
    case "push":
      drawRec(ctx, a.a, A, { dx: -dir * p * W, alpha: 1 - 0.15 * p });
      drawRec(ctx, a.b, B, { dx: dir * (1 - p) * W, alpha: 1 });
      break;
    case "cover":
      drawRec(ctx, a.a, A, { dx: -dir * p * W * 0.14, scale: 1 - 0.06 * p, alpha: 1 - 0.25 * p });
      drawRec(ctx, a.b, B, { dx: dir * (1 - p) * W, alpha: 1 });
      break;
    case "zoomIn":
      drawRec(ctx, a.a, A, { scale: 1 + 0.12 * p, alpha: 1 - p });
      drawRec(ctx, a.b, B, { scale: 1.16 - 0.16 * p, alpha: p });
      break;
    case "zoomOut":
      drawRec(ctx, a.a, A, { scale: 1 - 0.14 * p, alpha: 1 - p });
      drawRec(ctx, a.b, B, { scale: 0.86 + 0.14 * p, alpha: p });
      break;
    case "flip": {
      const half = Math.cos(p * Math.PI / 2);
      const half2 = Math.sin(p * Math.PI / 2);
      if (p < 0.5) drawRec(ctx, a.a, A, { scaleX: Math.max(0.001, half), alpha: 1 });
      else drawRec(ctx, a.b, B, { scaleX: Math.max(0.001, half2), alpha: 1 });
      break;
    }
    case "blur":
      drawRec(ctx, a.a, A, { alpha: 1 - p, filter: `blur(${(p * 14).toFixed(1)}px)` });
      drawRec(ctx, a.b, B, { alpha: p, filter: `blur(${((1 - p) * 14).toFixed(1)}px)` });
      break;
    case "wipe": {
      drawRec(ctx, a.a, A, { alpha: 1 });
      ctx.save();
      if (dir >= 0) ctx.beginPath(), ctx.rect(0, 0, W * p, H), ctx.clip();
      else ctx.beginPath(), ctx.rect(W * (1 - p), 0, W * p, H), ctx.clip();
      drawRec(ctx, a.b, B, { alpha: 1 });
      ctx.restore();
      break;
    }
    case "wipeUp":
      drawRec(ctx, a.a, A, { alpha: 1 });
      ctx.save();
      ctx.beginPath(); ctx.rect(0, H * (1 - p), W, H * p); ctx.clip();
      drawRec(ctx, a.b, B, { alpha: 1 });
      ctx.restore();
      break;
    case "iris": {
      drawRec(ctx, a.a, A, { alpha: 1 - 0.2 * p });
      ctx.save();
      const r = p * Math.hypot(W, H) * 0.62;
      ctx.beginPath(); ctx.arc(W / 2, H / 2, r, 0, Math.PI * 2); ctx.clip();
      drawRec(ctx, a.b, B, { alpha: 1 });
      ctx.restore();
      break;
    }
    case "curtain": {
      drawRec(ctx, a.a, A, { alpha: 1 });
      const half = W * p / 2;
      ctx.save();
      ctx.beginPath(); ctx.rect(W / 2 - half, 0, half * 2, H); ctx.clip();
      drawRec(ctx, a.b, B, { alpha: 1 });
      ctx.restore();
      break;
    }
    case "rotate":
      drawRec(ctx, a.a, A, { rotate: -dir * 0.09 * p, scale: 1 - 0.08 * p, alpha: 1 - p });
      drawRec(ctx, a.b, B, { rotate: dir * 0.09 * (1 - p), scale: 0.92 + 0.08 * p, alpha: p });
      break;
    case "blinds": {
      drawRec(ctx, a.a, A, { alpha: 1 });
      const strips = 8;
      const sh = H / strips;
      ctx.save();
      for (let i = 0; i < strips; i++) {
        const local = Math.min(1, Math.max(0, raw * 2 - (i % 4) * 0.18));
        if (local <= 0) continue;
        ctx.save();
        ctx.beginPath(); ctx.rect(0, i * sh, W, sh * local); ctx.clip();
        drawRec(ctx, a.b, B, { alpha: 1 });
        ctx.restore();
      }
      ctx.restore();
      break;
    }
    case "parallax":
      drawRec(ctx, a.a, A, { dx: -dir * p * W * 0.35, scale: 1 + 0.04 * p, alpha: 1 - 0.35 * p });
      drawRec(ctx, a.b, B, { dx: dir * (1 - p) * W * 0.62, alpha: 1 });
      break;
    case "kenburns":
      drawRec(ctx, a.a, A, { scale: 1.02 + 0.04 * p, alpha: 1 - p });
      drawRec(ctx, a.b, B, { scale: 0.94 + 0.06 * p, alpha: p });
      break;
    default: // fade
      drawRec(ctx, a.a, A, { alpha: 1 - p });
      drawRec(ctx, a.b, B, { alpha: p });
  }
}

// ---------- seamless tiled decoding ----------
function tilesActive() {
  if (!state || !state.rec || !state.strategy.tile || !state.origW) return false;
  if (state.anim) return false;
  const previewRes = state.rec.w / state.origW;
  return state.scale > Math.max(previewRes * 1.6, 0.25);
}

function scheduleTiles() {
  if (!state) return;
  clearTimeout(state.tileTimer);
  state.tileTimer = setTimeout(() => { if (state) scheduleDraw(); }, 120);
}

function tileCells() {
  const it = currentItem();
  if (!it) return [];
  const { w, h, dpr } = { w: stageSize().w, h: stageSize().h, dpr: Math.min(window.devicePixelRatio || 1, 2) };
  const W = state.origW, Hh = state.origH, sc = state.scale, tx = state.tx, ty = state.ty;
  const step = 512;
  const cells = [];
  for (let sy = 0; sy < h && cells.length < 20; sy += step) {
    for (let sx = 0; sx < w && cells.length < 20; sx += step) {
      let rx = Math.floor((sx - tx) / sc), ry = Math.floor((sy - ty) / sc);
      let rx2 = Math.ceil((sx + step - tx) / sc), ry2 = Math.ceil((sy + step - ty) / sc);
      if (rx2 <= 0 || ry2 <= 0 || rx >= W || ry >= Hh) continue;
      // 2px overlap in source coordinates hides any rounding seam.
      const px0 = Math.max(0, rx - 2), py0 = Math.max(0, ry - 2);
      const px1 = Math.min(W, rx2 + 2), py1 = Math.min(Hh, ry2 + 2);
      const rw = px1 - px0, rh = py1 - py0;
      if (rw <= 0 || rh <= 0) continue;
      const dw = rw * sc, dh = rh * sc;
      const tw = Math.max(1, Math.min(1024, Math.ceil(dw * dpr)));
      const th = Math.max(1, Math.min(1024, Math.ceil(dh * dpr)));
      const key = `${it.id}:${it.modTime || 0}:${px0},${py0},${rw},${rh}:${tw}x${th}`;
      const url = `/api/photo/tile/${encodeURIComponent(it.id)}?x=${px0}&y=${py0}&w=${rw}&h=${rh}&tw=${tw}&th=${th}&v=${it.modTime || 0}`;
      cells.push({ key, url, x: tx + px0 * sc, y: ty + py0 * sc, w: dw, h: dh });
    }
  }
  return cells;
}

function getTile(key) {
  const e = tileMem.get(key);
  if (e && e.img) { e.order = ++tileClock; return e.img; }
  return null;
}

function requestTile(cell) {
  if (tileMem.has(cell.key)) return;
  tileMem.set(cell.key, { img: null, order: ++tileClock, failed: false });
  tileQueue.push(cell);
  pumpTiles();
}

function pumpTiles() {
  while (tileLoading < 3 && tileQueue.length) {
    const j = tileQueue.shift();
    tileLoading++;
    const img = new Image();
    img.decoding = "async";
    img.onload = () => {
      const e = tileMem.get(j.key);
      if (e) { e.img = img; e.order = ++tileClock; }
      tileLoading--;
      pumpTiles();
      scheduleDraw();
    };
    img.onerror = () => {
      const e = tileMem.get(j.key);
      if (e) e.failed = true;
      tileLoading--;
      pumpTiles();
    };
    img.src = j.url;
  }
  if (tileMem.size > 80) {
    const sorted = [...tileMem.entries()].sort((a, b) => a[1].order - b[1].order);
    for (let i = 0; i < sorted.length - 60; i++) tileMem.delete(sorted[i][0]);
  }
}

function drawTiles(ctx) {
  if (!tilesActive()) return;
  const cells = tileCells();
  ctx.imageSmoothingEnabled = true;
  ctx.imageSmoothingQuality = "high";
  for (const c of cells) {
    const img = getTile(c.key);
    if (img) {
      // Slight overlap on the right/bottom edge covers sub-pixel seams.
      ctx.drawImage(img, c.x, c.y, c.w + 0.75, c.h + 0.75);
    } else {
      requestTile(c);
    }
  }
}

// ---------- slideshow ----------
function startSlideshow() {
  if (!state) return;
  const sl = state.slide;
  if (sl.playing) return;
  enterPhotoFullscreen();
  sl.playing = true;
  sl.start = performance.now();
  sl.autoIdx = Math.floor(Math.random() * EFFECTS.length);
  // Gentle Ken Burns drift for the current slide.
  const kt = 1.05 + Math.random() * 0.045;
  const ang = Math.random() * Math.PI * 2;
  const dist = 14 + Math.random() * 22;
  sl.kbTarget = kt;
  sl.kbDriftX = Math.cos(ang) * dist;
  sl.kbDriftY = Math.sin(ang) * dist;
  resetKb();
  updateSlideButton();
  startBgm();
  showViewerControls();
  scheduleNext();
  scheduleDraw();
}

function pausePlaybackOnly() {
  const sl = state.slide;
  sl.playing = false;
  clearTimeout(sl.timer);
  sl.timer = null;
  clearTimeout(state.uiTimer);
  state.uiTimer = null;
  state.uiHidden = false;
  el("photoViewer")?.classList.remove("pv-ui-hidden");
  pauseBgm();
  updateSlideButton();
}

function stopSlideshow() {
  if (!state) return;
  pausePlaybackOnly();
  resetBgm();
  resetKb();
  scheduleDraw();
}

function scheduleNext() {
  const sl = state.slide;
  clearTimeout(sl.timer);
  sl.timer = setTimeout(() => {
    if (!state || !state.slide.playing) return;
    const next = (state.idx + 1) % state.items.length;
    const effect = pickEffect();
    sl.start = performance.now();
    const kt = 1.05 + Math.random() * 0.045;
    const ang = Math.random() * Math.PI * 2;
    const dist = 14 + Math.random() * 22;
    sl.kbTarget = kt;
    sl.kbDriftX = Math.cos(ang) * dist;
    sl.kbDriftY = Math.sin(ang) * dist;
    goTo(next, 1, effect, () => {
      if (state && state.slide.playing) {
        state.slide.start = performance.now();
        scheduleNext();
      }
    });
  }, sl.interval);
}

// ---------- info / EXIF panel ----------
function togglePanel(force) {
  if (!state) return;
  state.panelOpen = typeof force === "boolean" ? force : !state.panelOpen;
  el("pvPanel").classList.toggle("hidden", !state.panelOpen);
  el("pvInfoBtn").classList.toggle("active", state.panelOpen);
  if (state.panelOpen && !state.meta) loadMeta();
}

async function loadMeta() {
  const it = currentItem();
  if (!it) return;
  try {
    const data = await api.photoMeta(it.id);
    if (state) state.meta = data;
    renderPanel();
  } catch (err) {
    el("pvPanelBody").innerHTML = `<div class="hint">${esc(err.message || String(err))}</div>`;
  }
}

function row(label, value) {
  if (!value) return "";
  return `<div class="pv-row"><span class="pv-k">${esc(label)}</span><span class="pv-v">${esc(String(value))}</span></div>`;
}

function renderPanel() {
  const it = currentItem();
  const body = el("pvPanelBody");
  if (!it || !body) return;
  const d = state && state.meta ? state.meta : { title: it.title, path: it.path, size: it.size, photo: it.photo || {} };
  const p = d.photo || {};
  const gps = p.gpsLat && p.gpsLon ? `${p.gpsLat}, ${p.gpsLon}` : "";
  const strat = state ? state.strategy : { tile: false };
  body.innerHTML = `
    <div class="pv-section">${esc(t("photo.exif"))}</div>
    ${row(t("photo.format"), p.format || "")}
    ${row(t("photo.dimensions"), p.width && p.height ? `${p.width} × ${p.height}` : "")}
    ${row(t("photo.fileSize"), fmtBytes(d.size || it.size || 0))}
    ${row(t("photo.camera"), p.camera)}
    ${row(t("photo.lens"), p.lens)}
    ${row(t("photo.dateTaken"), p.dateTaken)}
    ${row(t("photo.exposure"), p.exposure)}
    ${row(t("photo.aperture"), p.aperture)}
    ${row(t("photo.iso"), p.iso)}
    ${row(t("photo.focalLength"), p.focalLength)}
    ${row("GPS", gps)}
    ${row(t("photo.path"), d.path || it.path)}
    ${row(t("photo.decodeMode"), strat.tile ? t("photo.tiled") : t("photo.direct"))}
    <div class="pv-section">${esc(t("photo.edit"))}</div>
    <label class="pv-field"><span>${esc(t("photo.title"))}</span><input id="pvE_title" maxlength="200" value="${esc(d.title || it.title || "")}"></label>
    <label class="pv-field"><span>${esc(t("photo.description"))}</span><textarea id="pvE_desc" rows="3" maxlength="2000">${esc(p.description || "")}</textarea></label>
    <label class="pv-field"><span>${esc(t("photo.artist"))}</span><input id="pvE_artist" maxlength="200" value="${esc(p.artist || "")}"></label>
    <label class="pv-field"><span>${esc(t("photo.copyright"))}</span><input id="pvE_copy" maxlength="300" value="${esc(p.copyright || "")}"></label>
    <label class="pv-field"><span>${esc(t("photo.keywords"))}</span><input id="pvE_kw" maxlength="500" value="${esc(p.keywords || "")}"></label>
    <label class="pv-field"><span>${esc(t("photo.rating"))}</span>
      <select id="pvE_rating">${[0,1,2,3,4,5].map((n) => `<option value="${n}" ${(p.rating || 0) === n ? "selected" : ""}>${n ? "★".repeat(n) : "—"}</option>`).join("")}</select>
    </label>
    <button class="btn primary pv-save" id="pvSave">${esc(t("photo.save"))}</button>
    <div class="hint" style="margin-top:8px">${esc(t("photo.nonDestructive"))}</div>`;
  const save = body.querySelector("#pvSave");
  if (save) save.addEventListener("click", saveMeta);
}

async function saveMeta() {
  const it = currentItem();
  if (!it) return;
  const payload = {
    title: el("pvE_title").value,
    description: el("pvE_desc").value,
    artist: el("pvE_artist").value,
    copyright: el("pvE_copy").value,
    keywords: el("pvE_kw").value,
    rating: parseInt(el("pvE_rating").value, 10) || 0,
  };
  try {
    const data = await api.savePhotoMeta(it.id, payload);
    if (!state) return;
    state.meta = data;
    it.title = data.title;
    if (it.photo) Object.assign(it.photo, data.photo || {});
    const live = itemById(it.id);
    if (live) { live.title = it.title; if (live.photo) Object.assign(live.photo, data.photo || {}); }
    updateChrome(it);
    renderPanel();
    toast(t("photo.saved"));
  } catch (err) {
    toast(err.message || String(err), true);
  }
}

export function photosFromList() {
  return S.items.filter((i) => i.kind === "photo");
}

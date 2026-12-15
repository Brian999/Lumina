// HTTP API client + native (Wails) helpers.
const enc = encodeURIComponent;

let MEDIA_BASE = "";
let MEDIA_TOKEN = "";

export function mediaInfo() { return { base: MEDIA_BASE, token: MEDIA_TOKEN }; }

export function setMediaBase(base, token) {
  MEDIA_BASE = (base || "").replace(/\/$/, "");
  MEDIA_TOKEN = token || "";
}

async function req(path, { method = "GET", body, timeout = 60000 } = {}) {
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), timeout);
  try {
    const res = await fetch(path, {
      method,
      signal: ctrl.signal,
      headers: body !== undefined ? { "Content-Type": "application/json" } : undefined,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    const text = await res.text();
    let data = null;
    if (text) {
      try { data = JSON.parse(text); } catch { data = text; }
    }
    if (!res.ok) {
      const msg = (data && data.error) || `${res.status} ${res.statusText}`;
      throw new Error(msg);
    }
    return data;
  } finally {
    clearTimeout(timer);
  }
}

export const api = {
  bootstrap: () => req("/api/bootstrap"),
  library: () => req("/api/library", { timeout: 120000 }),
  saveSettings: (settings) => req("/api/settings", { method: "POST", body: settings }),
  scan: () => req("/api/scan", { method: "POST" }),
  scanCancel: () => req("/api/scan/cancel", { method: "POST" }),
  scanStatus: () => req("/api/scan/status"),
  addFolder: (path) => req("/api/folders", { method: "POST", body: { path } }),
  removeFolder: (path) => req("/api/folders?path=" + enc(path), { method: "DELETE" }),
  removeItems: (ids) => req("/api/library/remove", { method: "POST", body: { ids } }),
  restoreExcluded: () => req("/api/library/restore", { method: "POST" }),
  photoMeta: (id) => req("/api/photo/meta/" + enc(id)),
  savePhotoMeta: (id, data) => req("/api/photo/meta/" + enc(id), { method: "POST", body: data }),
  openPhotoFile: (path) => req("/api/photo/file?path=" + enc(path)),
  clientLog: (message, source, stack) => fetch("/api/client-log", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ message, source, stack }) }).catch(() => {}),
  associations: () => req("/api/associations"),
  system: () => req("/api/system").catch(() => null),
  saveAssociations: (enable, disable) => req("/api/associations", { method: "POST", body: { enable, disable } }),
  shareFiles: (paths) => req("/api/share/files", { method: "POST", body: { paths } }),
  copyText: (text) => req("/api/share/text", { method: "POST", body: { text } }),
  createPlaylist: (name) => req("/api/playlists", { method: "POST", body: { name } }),
  updatePlaylist: (id, name, items) => req("/api/playlists/" + enc(id), { method: "PUT", body: { name, items } }),
  deletePlaylist: (id) => req("/api/playlists/" + enc(id), { method: "DELETE" }),
  playItem: (id) => req("/api/play/item/" + enc(id), { timeout: 120000 }),
  playFile: (path) => req("/api/play/file?path=" + enc(path), { timeout: 120000 }),
  playURL: (url) => req("/api/play/url?u=" + enc(url), { timeout: 120000 }),
  probeURL: (url) => req("/api/url/probe?u=" + enc(url), { timeout: 120000 }),
  played: (id, position) => req("/api/played/" + enc(id), { method: "POST", body: { position } }).catch(() => {}),
  position: (id, position) => req("/api/position/" + enc(id), { method: "POST", body: { position } }).catch(() => {}),
  clearRecent: () => req("/api/recent/clear", { method: "POST" }),
  capabilities: (caps) => req("/api/capabilities", { method: "POST", body: caps }).catch(() => {}),
  locateFFmpeg: (path) => req("/api/ffmpeg/locate", { method: "POST", body: { path } }),
  engine: () => req("/api/engine"),
  downloadEngine: (force = true) => req("/api/engine/download", { method: "POST", body: { force } }),
  clearCache: () => req("/api/cache/clear", { method: "POST" }),
  chooseFolder: (title) => req("/api/dialog/folder", { method: "POST", body: { title }, timeout: 3600000 }),
  chooseFile: (title, filters) => req("/api/dialog/file", { method: "POST", body: { title, filters }, timeout: 3600000 }),
  ready: () => req("/api/ready", { method: "POST", timeout: 5000 }),
  overlayState: (state) => req("/api/overlay/state", { method: "POST", body: state }).catch(() => {}),
  hideWindow: () => req("/api/window/hide", { method: "POST" }).catch(() => {}),
  setFullscreen: (on) => req("/api/window/fullscreen", { method: "POST", body: { on } }),
  scanBackground: () => req("/api/scan/background", { method: "POST" }),
  open: (path) => req("/api/open", { method: "POST", body: { path } }),
  suggestions: () => req("/api/suggestions"),
  hardware: () => req("/api/hardware"),
};

export function bgmUrl(id) {
  let u = `/api/bgm/${enc(id)}`;
  if (MEDIA_BASE) u = `${MEDIA_BASE}${u}?k=${enc(MEDIA_TOKEN)}`;
  return u;
}

export function subsURL({ path, url }, track) {
  const q = path ? "path=" + enc(path) : "url=" + enc(url || "");
  let u = `/api/subs?${q}&track=${enc(track)}`;
  if (MEDIA_BASE) u = `${MEDIA_BASE}${u}&k=${enc(MEDIA_TOKEN)}`;
  return u;
}

export function connectEvents(handler) {
  let es;
  let retry = 0;
  const url = MEDIA_BASE ? `${MEDIA_BASE}/api/events?k=${enc(MEDIA_TOKEN)}` : "/api/events";
  const connect = () => {
    es = new EventSource(url);
    es.onmessage = (e) => {
      retry = 0;
      try { handler(JSON.parse(e.data)); } catch (err) { /* ignore malformed events */ }
    };
    es.onerror = () => {
      es.close();
      retry = Math.min(retry + 1, 6);
      setTimeout(connect, 500 * retry);
    };
  };
  connect();
  return { close: () => es && es.close() };
}

export const native = {
  get available() { return !!(window.runtime && window.runtime.WindowMinimise); },
  quit() {
    if (window.runtime && window.runtime.Quit) window.runtime.Quit();
  },
  minimise() {
    if (window.runtime && window.runtime.WindowMinimise) window.runtime.WindowMinimise();
  },
  toggleMaximise() {
    if (window.runtime && window.runtime.WindowToggleMaximise) window.runtime.WindowToggleMaximise();
  },
  async chooseDirectory(title) {
    // The Go side shows the real Windows folder picker.
    try {
      const res = await api.chooseFolder(title || "Choose folder");
      if (res && typeof res.path === "string") return res.path || null;
    } catch { /* no native dialogs (dev server) */ }
    return null;
  },
  async chooseFile(title, filters) {
    try {
      const res = await api.chooseFile(title || "Choose file", filters || []);
      if (res && typeof res.path === "string") return res.path || null;
    } catch { /* no native dialogs (dev server) */ }
    return null;
  },
  onFileDrop(cb) {
    if (window.runtime && window.runtime.EventsOn) {
      window.runtime.EventsOn("wails:file-drop", (x, y, paths) => {
        if (Array.isArray(paths) && paths.length) cb(paths);
      });
    }
  },
  onSecondInstance(cb) {
    if (window.runtime && window.runtime.EventsOn) {
      window.runtime.EventsOn("open", (data) => data && cb(data));
    }
  },
};

export function detectCapabilities() {
  const v = document.createElement("video");
  const can = (type) => {
    try { return v.canPlayType(type) !== ""; } catch { return false; }
  };
  const video = [];
  if (can('video/mp4; codecs="avc1.42E01E"')) video.push("h264");
  if (can('video/mp4; codecs="hvc1.1.6.L93.B0"')) video.push("hevc");
  if (can('video/webm; codecs="vp9"')) video.push("vp9");
  if (can('video/webm; codecs="vp8"')) video.push("vp8");
  if (can('video/mp4; codecs="av01.0.05M.08"')) video.push("av1");
  const audio = [];
  if (can('audio/mp4; codecs="mp4a.40.2"')) audio.push("aac");
  if (can("audio/mpeg")) audio.push("mp3");
  if (can("audio/flac")) audio.push("flac");
  if (can("audio/ogg; codecs=opus")) audio.push("opus");
  if (can("audio/ogg; codecs=vorbis")) audio.push("vorbis");
  if (can("audio/wav")) { audio.push("pcm_s16le", "pcm_s24le", "pcm_f32le"); }
  return { video, audio, containers: [] };
}





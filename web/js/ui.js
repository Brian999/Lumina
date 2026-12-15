// DOM helpers, icons, dialogs, menus, toasts.
import { t } from "./i18n.js";
export const $ = (sel, root = document) => root.querySelector(sel);
export const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

export function esc(s) {
  return String(s == null ? "" : s)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

const ICONS = {
  home: '<path d="M4 10.8L12 4l8 6.8V20a1 1 0 0 1-1 1h-4.5v-6h-5v6H5a1 1 0 0 1-1-1z"/>',
  note: '<path d="M9 18V6l10-2v11"/><circle cx="6.5" cy="18" r="2.5"/><circle cx="16.5" cy="15" r="2.5"/>',
  disc: '<circle cx="12" cy="12" r="8.5"/><circle cx="12" cy="12" r="2.2"/>',
  mic: '<rect x="9" y="4" width="6" height="10" rx="3"/><path d="M6 11a6 6 0 0 0 12 0M12 19v2"/>',
  film: '<rect x="3" y="5" width="18" height="14" rx="2.5"/><path d="M7 5v14M17 5v14M3 12h18"/>',
  image: '<rect x="3" y="5" width="18" height="14" rx="2.5"/><circle cx="8.5" cy="10" r="1.6"/><path d="M4 17l5.5-5 4 3.5 3-2.5L20 17"/>',
  share: '<path d="M12 15V4M8 7.5L12 3.5l4 4"/><path d="M5 12v7a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-7"/>',
  playlist: '<path d="M4 7h11M4 12h11M4 17h7"/><path d="M17 12v7l5-3.5z"/>',
  folder: '<path d="M4 7.5A1.5 1.5 0 0 1 5.5 6h4l2 2.5h7A1.5 1.5 0 0 1 20 10v8a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 18z"/>',
  folderPlus: '<path d="M4 7.5A1.5 1.5 0 0 1 5.5 6h4l2 2.5h7A1.5 1.5 0 0 1 20 10v8a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 18z"/><path d="M12 11v5M9.5 13.5h5"/>',
  settings: '<circle cx="12" cy="12" r="3.1"/><path d="M19.2 14.8a1.7 1.7 0 0 0 .34 1.87l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.7 1.7 0 0 0-1.87-.34 1.7 1.7 0 0 0-1 1.55V21a2 2 0 1 1-4 0v-.09a1.7 1.7 0 0 0-1.11-1.55 1.7 1.7 0 0 0-1.87.34l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.7 1.7 0 0 0 4.6 15a1.7 1.7 0 0 0-1.55-1H3a2 2 0 1 1 0-4h.09A1.7 1.7 0 0 0 4.6 8.9a1.7 1.7 0 0 0-.34-1.87l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.7 1.7 0 0 0 9 4.5a1.7 1.7 0 0 0 1-1.55V3a2 2 0 1 1 4 0v.09a1.7 1.7 0 0 0 1 1.55 1.7 1.7 0 0 0 1.87-.34l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.7 1.7 0 0 0-.34 1.87V9a1.7 1.7 0 0 0 1.55 1H21a2 2 0 1 1 0 4h-.09a1.7 1.7 0 0 0-1.71 1z"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  search: '<circle cx="11" cy="11" r="6.5"/><path d="M16 16l4 4"/>',
  play: '<path d="M8 5.5l11 6.5-11 6.5z" fill="currentColor" stroke="none"/>',
  pause: '<path d="M8 5.5v13M16 5.5v13" stroke-width="2.4"/>',
  prev: '<path d="M6 5v14"/><path d="M19 5.5L9 12l10 6.5z" fill="currentColor" stroke="none"/>',
  next: '<path d="M18 5v14"/><path d="M5 5.5L15 12 5 18.5z" fill="currentColor" stroke="none"/>',
  shuffle: '<path d="M16 4h4v4"/><path d="M4 20l16-16"/><path d="M16 20h4v-4"/><path d="M4 4l5 5"/><path d="M14 15l6 5"/>',
  repeat: '<path d="M17 3l3 3-3 3"/><path d="M4 11V9a3 3 0 0 1 3-3h13"/><path d="M7 21l-3-3 3-3"/><path d="M20 13v2a3 3 0 0 1-3 3H4"/>',
  volume: '<path d="M4 9.5h3l5-4v13l-5-4H4z"/><path d="M16 8.5a5 5 0 0 1 0 7"/><path d="M18.5 6a8.5 8.5 0 0 1 0 12"/>',
  mute: '<path d="M4 9.5h3l5-4v13l-5-4H4z"/><path d="M16 9l5 6M21 9l-5 6"/>',
  eq: '<path d="M5 5v6M5 17v2M12 5v2M12 13v6M19 5v10"/><circle cx="5" cy="14" r="2"/><circle cx="12" cy="10.5" r="2"/><circle cx="19" cy="17.5" r="2"/>',
  subs: '<rect x="3" y="5" width="18" height="14" rx="3"/><path d="M7 14h4M13 14h4"/>',
  queue: '<path d="M4 7h11M4 12h11M4 17h7"/><path d="M17 12v7l5-3.5z" fill="currentColor" stroke="none"/>',
  fullscreen: '<path d="M9 4H4v5M15 4h5v5M9 20H4v-5M15 20h5v-5"/>',
  close: '<path d="M6 6l12 12M18 6L6 18"/>',
  more: '<circle cx="5" cy="12" r="1.4" fill="currentColor" stroke="none"/><circle cx="12" cy="12" r="1.4" fill="currentColor" stroke="none"/><circle cx="19" cy="12" r="1.4" fill="currentColor" stroke="none"/>',
  trash: '<path d="M4 7h16M9 7V5h6v2M6 7l1 13h10l1-13M10 11v6M14 11v6"/>',
  link: '<path d="M10 13a5 5 0 0 0 7.07 0l2.12-2.12a5 5 0 0 0-7.07-7.07L10.7 5.23"/><path d="M14 11a5 5 0 0 0-7.07 0L4.81 13.12a5 5 0 0 0 7.07 7.07l1.42-1.42"/>',
  check: '<path d="M5 12.5l4.5 4.5L19 7"/>',
  chevronLeft: '<path d="M15 5l-7 7 7 7"/>',
  chevronRight: '<path d="M9 5l7 7-7 7"/>',
  chevronDown: '<path d="M6 9l6 6 6-6"/>',
  clock: '<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/>',
  info: '<circle cx="12" cy="12" r="8.5"/><path d="M12 11v5M12 8h.01"/>',
  download: '<path d="M12 4v11M7.5 10.5L12 15l4.5-4.5M4 19h16"/>',
  refresh: '<path d="M20 11a8 8 0 1 0-2.3 5.7"/><path d="M20 4v7h-7"/>',
  edit: '<path d="M4 20h4L20 8l-4-4L4 16z"/>',
  file: '<path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4"/>',
  grid: '<rect x="4" y="4" width="6.5" height="6.5" rx="1.5"/><rect x="13.5" y="4" width="6.5" height="6.5" rx="1.5"/><rect x="4" y="13.5" width="6.5" height="6.5" rx="1.5"/><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.5"/>',
  list: '<path d="M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01"/>',
  sort: '<path d="M4 7h16M6 12h12M9 17h6"/>',
  heart: '<path d="M12 20s-7-4.3-7-9.3A4.2 4.2 0 0 1 12 7a4.2 4.2 0 0 1 7 3.7c0 5-7 9.3-7 9.3z"/>',
  sparkles: '<path d="M12 3v4M12 17v4M3 12h4M17 12h4M5.6 5.6l2.8 2.8M15.6 15.6l2.8 2.8M18.4 5.6l-2.8 2.8M8.4 15.6l-2.8 2.8"/><circle cx="12" cy="12" r="2.6"/>',
  speaker: '<path d="M4 9.5h3l5-4v13l-5-4H4z"/>',
};

export function icon(name, size = 18, extra = "") {
  const body = ICONS[name] || "";
  return `<svg viewBox="0 0 24 24" width="${size}" height="${size}" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" ${extra}>${body}</svg>`;
}

export function fmtTime(sec, withHoursIfNeeded = true) {
  if (!isFinite(sec) || sec < 0) sec = 0;
  sec = Math.floor(sec);
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  if (h > 0) return `${h}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
  return `${m}:${String(s).padStart(2, "0")}`;
}

export function fmtDuration(sec) {
  if (!sec) return "";
  const h = Math.floor(sec / 3600);
  const m = Math.round((sec % 3600) / 60);
  if (h > 0) return `${h} hr ${m} min`;
  return `${m} min`;
}

export function fmtBytes(n) {
  if (!n) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let i = 0, v = n;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return `${v.toFixed(v >= 10 || i === 0 ? 0 : 1)} ${units[i]}`;
}

export function fmtDate(ts) {
  if (!ts) return "";
  try {
    return new Date(ts).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" });
  } catch { return ""; }
}

export function hashHue(id) {
  let h = 0;
  const s = String(id || "");
  for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0;
  return h % 360;
}

export function gradient(id) {
  const h = hashHue(id);
  return `linear-gradient(135deg, hsl(${h} 55% 46%), hsl(${(h + 48) % 360} 60% 32%))`;
}

export function phIcon(kind) {
  return icon(kind === "video" ? "film" : "note", 40);
}

export function artHTML(item, cls = "", phKind) {
  const kind = phKind || item.kind || "audio";
  const g = gradient(item.id || item.path || item.title || "");
  const src = item.art || (item.hasArt && item.id ? "/api/art/" + item.id : "");
  const img = src ? `<img src="${esc(src)}" alt="" loading="lazy" onerror="window.__artFail&&window.__artFail(this)">` : "";
  return `<div class="cover ${cls}" style="background:${g}"><div class="ph">${phIcon(kind)}</div>${img}</div>`;
}

export function artRowHTML(item, cls = "r-cover") {
  const g = gradient(item.id || item.path || item.title || "");
  const src = item.art || (item.hasArt && item.id ? "/api/art/" + item.id : "");
  return `<div class="${cls}" style="background:${g}">${src ? `<img src="${esc(src)}" alt="" loading="lazy" onerror="window.__artFail&&window.__artFail(this)">` : ""}</div>`;
}

let toastTimer = null;
export function toast(msg, isError = false) {
  const root = document.getElementById("toastRoot");
  if (!root) return;
  const el = document.createElement("div");
  el.className = "toast" + (isError ? " err" : "");
  el.textContent = msg;
  root.appendChild(el);
  setTimeout(() => {
    el.style.transition = "opacity .25s, transform .25s";
    el.style.opacity = "0";
    el.style.transform = "translateY(6px)";
    setTimeout(() => el.remove(), 260);
  }, isError ? 4200 : 2400);
  while (root.children.length > 3) root.firstChild.remove();
}

const modalStack = [];

export function modal({ title = "", body = "", foot = "", onClose, wide = false, className = "" } = {}) {
  const backdrop = document.createElement("div");
  backdrop.className = "backdrop";
  backdrop.innerHTML = `
    <div class="modal ${className}${wide ? " modal-wide" : ""}">
      <div class="modal-head">
        <h2>${esc(title)}</h2>
        <button class="icon-btn small" data-close>${icon("close", 15)}</button>
      </div>
      <div class="modal-body">${body}</div>
      ${foot ? `<div class="modal-foot">${foot}</div>` : ""}
    </div>`;
  document.getElementById("modalRoot").appendChild(backdrop);
  const entry = { backdrop, close: null };
  modalStack.push(entry);
  const close = () => {
    const idx = modalStack.indexOf(entry);
    if (idx >= 0) modalStack.splice(idx, 1);
    backdrop.remove();
    document.removeEventListener("keydown", onKey, true);
    if (onClose) onClose();
  };
  entry.close = close;
  const onKey = (e) => {
    if (e.key !== "Escape") return;
    if (modalStack[modalStack.length - 1] !== entry) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    close();
  };
  document.addEventListener("keydown", onKey, true);
  backdrop.addEventListener("mousedown", (e) => { if (e.target === backdrop) close(); });
  backdrop.querySelector("[data-close]").addEventListener("click", close);
  return { root: backdrop, close, body: backdrop.querySelector(".modal-body") };
}

export function confirmDlg(title, text, okLabel = "", danger = true) {
  return new Promise((resolve) => {
    const m = modal({
      title,
      body: `<div style="font-size:13.5px;line-height:1.65;color:var(--text-2)">${esc(text)}</div>`,
      foot: `<button class="btn" data-no>${esc(t("common.cancel"))}</button>
             <button class="btn primary" data-yes>${esc(okLabel || t("dialog.ok"))}</button>`,
      onClose: () => resolve(false),
    });
    m.root.querySelector("[data-yes]").onclick = () => { resolve(true); m.close(); };
    m.root.querySelector("[data-no]").onclick = () => { resolve(false); m.close(); };
  });
}

export function promptDlg(title, label, value = "", placeholder = "") {
  return new Promise((resolve) => {
    const m = modal({
      title,
      body: `<div class="field"><label>${esc(label)}</label><input class="input" id="pmt" value="${esc(value)}" placeholder="${esc(placeholder)}" /></div>`,
      foot: `<button class="btn" data-no>${esc(t("common.cancel"))}</button><button class="btn primary" data-yes>${esc(t("dialog.ok"))}</button>`,
      onClose: () => resolve(null),
    });
    const input = m.root.querySelector("#pmt");
    setTimeout(() => { input.focus(); input.select(); }, 40);
    const ok = () => { const v = input.value.trim(); resolve(v || null); m.close(); };
    m.root.querySelector("[data-yes]").onclick = ok;
    m.root.querySelector("[data-no]").onclick = () => { resolve(null); m.close(); };
    input.addEventListener("keydown", (e) => { if (e.key === "Enter") ok(); });
  });
}

export function contextMenu(x, y, items) {
  closeMenus();
  const el = document.createElement("div");
  el.className = "menu";
  el.id = "ctxMenu";
  for (const it of items) {
    if (it === "-") { el.insertAdjacentHTML("beforeend", '<div class="sep"></div>'); continue; }
    const b = document.createElement("button");
    b.innerHTML = `${it.icon ? `<span class="mi">${icon(it.icon, 14)}</span>` : ""}<span>${esc(it.label)}</span>${it.hint ? `<small>${esc(it.hint)}</small>` : ""}`;
    b.addEventListener("click", () => { closeMenus(); it.action && it.action(); });
    el.appendChild(b);
  }
  document.getElementById("menuRoot").appendChild(el);
  const r = el.getBoundingClientRect();
  const px = Math.min(x, window.innerWidth - r.width - 8);
  const py = Math.min(y, window.innerHeight - r.height - 8);
  el.style.left = px + "px";
  el.style.top = py + "px";
  // Only close on clicks outside the menu; closing on any mousedown would
  // remove the menu before its buttons receive the click event.
  const onDown = (ev) => {
    if (!el.contains(ev.target)) {
      document.removeEventListener("mousedown", onDown, true);
      closeMenus();
    }
  };
  setTimeout(() => document.addEventListener("mousedown", onDown, true), 0);
  return el;
}

export function closeMenus() {
  const root = document.getElementById("menuRoot");
  if (root) root.innerHTML = "";
}

export function attachTooltipI18n() {
  for (const el of $$("[data-i18n-title]")) el.title = el.dataset.i18nTitle;
}

export function debounce(fn, ms = 150) {
  let t = null;
  return (...args) => { clearTimeout(t); t = setTimeout(() => fn(...args), ms); };
}

export function clamp(v, lo, hi) { return Math.min(hi, Math.max(lo, v)); }

export function sortMenuItems() {
  return [
    { key: "title", label: "Title" },
    { key: "artist", label: "Artist" },
    { key: "album", label: "Album" },
    { key: "duration", label: "Duration" },
    { key: "year", label: "Year" },
    { key: "added", label: "Date added" },
  ];
}


// WebVTT subtitle parsing and rendering.
import { subsURL } from "./api.js";

function ts(s) {
  s = s.trim();
  const m = s.match(/^(?:(\d+):)?(\d{1,2}):(\d{1,2})(?:[.,](\d{1,3}))?$/);
  if (!m) return null;
  const h = m[1] ? parseInt(m[1], 10) : 0;
  const mi = parseInt(m[2], 10);
  const se = parseInt(m[3], 10);
  const ms = m[4] ? parseInt(m[4].padEnd(3, "0"), 10) : 0;
  return h * 3600 + mi * 60 + se + ms / 1000;
}

export function parseVTT(text) {
  const cues = [];
  const blocks = String(text || "").replace(/\r\n/g, "\n").replace(/\r/g, "\n").split(/\n{2,}/);
  for (const block of blocks) {
    const lines = block.split("\n").filter((l) => l.trim() !== "");
    if (!lines.length) continue;
    let idx = lines.findIndex((l) => l.includes("-->"));
    if (idx < 0) continue;
    const [a, b] = lines[idx].split("-->");
    const start = ts(a);
    const end = ts((b || "").trim().split(/\s+/)[0]);
    if (start == null || end == null) continue;
    const body = lines.slice(idx + 1).join("\n")
      .replace(/<[^>]+>/g, "")
      .replace(/\{\\[^}]*\}/g, "")
      .replace(/\\N/g, "\n");
    if (!body.trim()) continue;
    cues.push({ start, end, text: body });
  }
  cues.sort((x, y) => x.start - y.start);
  return cues;
}

export class Subtitles {
  constructor() {
    this.cues = [];
    this.trackId = "";
    this.label = "";
    this.delay = 0;
    this.loading = false;
  }

  clear() {
    this.cues = [];
    this.trackId = "";
    this.label = "";
    this.loading = false;
  }

  async load(source, trackId) {
    this.loading = true;
    try {
      const res = await fetch(subsURL(source, trackId));
      if (!res.ok) throw new Error(await res.text());
      const text = await res.text();
      this.cues = parseVTT(text);
      this.trackId = trackId;
      this.label = trackId;
      return this.cues.length;
    } finally {
      this.loading = false;
    }
  }

  activeAt(time) {
    const t = time - (this.delay || 0) / 1000;
    const out = [];
    for (const c of this.cues) {
      if (c.start <= t && t < c.end) out.push(c.text);
      if (c.start > t + 0.5) break;
    }
    return out;
  }
}

export function renderSubs(el, subs, time, opts) {
  if (!el) return;
  if (!subs || !opts.enabled) {
    if (el.childElementCount) el.innerHTML = "";
    return;
  }
  const lines = subs.activeAt(time);
  if (!lines.length) {
    if (el.childElementCount) el.innerHTML = "";
    return;
  }
  const html = lines
    .join("\n")
    .split("\n")
    .map((l) => `<div class="cue">${escapeHTML(l)}</div>`)
    .join("");
  if (el.dataset.html !== html) {
    el.innerHTML = html;
    el.dataset.html = html;
  }
  el.style.fontSize = (opts.fontSize || 26) + "px";
  el.style.color = opts.color || "#fff";
  el.style.fontWeight = opts.bold === false ? "400" : "600";
  el.style.bottom = (opts.position != null ? opts.position : 8) + "%";
  const bg = opts.background || "rgba(0,0,0,0.55)";
  for (const c of el.children) c.style.background = bg;
}

function escapeHTML(s) {
  return String(s).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
}

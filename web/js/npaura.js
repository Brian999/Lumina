// Full-screen, audio-reactive "aura" background for the single-track
// Now Playing view. Drawn behind the cover and controls; skips work while the
// view is hidden and caps the frame rate to stay light on low-end machines.
import { visualizer } from "./visualizer.js";

function rgba(color, alpha) {
  const c = String(color || "").trim();
  const m = c.match(/^#([0-9a-f]{3}|[0-9a-f]{6})$/i);
  if (m) {
    let h = m[1];
    if (h.length === 3) h = h.split("").map((x) => x + x).join("");
    const n = parseInt(h, 16);
    return `rgba(${(n >> 16) & 255}, ${(n >> 8) & 255}, ${n & 255}, ${alpha})`;
  }
  const rgb = c.match(/^rgba?\(([^)]+)\)$/);
  if (rgb) {
    const parts = rgb[1].split(",").map((x) => parseFloat(x));
    return `rgba(${parts[0] || 0}, ${parts[1] || 0}, ${parts[2] || 0}, ${alpha})`;
  }
  return `rgba(124, 140, 255, ${alpha})`;
}

export const npAura = {
  canvas: null,
  ctx: null,
  artEl: null,
  w: 0,
  h: 0,
  scale: 1,
  raf: 0,
  last: 0,
  freq: null,
  time: null,
  palette: { accent: "#4cc2ff", accent2: "#8b7cff", pink: "#ff8bd0" },

  attach(canvas, artEl) {
    this.canvas = canvas || null;
    this.artEl = artEl || null;
    this.ctx = canvas ? canvas.getContext("2d") : null;
    this.refreshPalette();
    const onResize = () => this.resize();
    window.addEventListener("resize", onResize);
    if (window.ResizeObserver && canvas) new ResizeObserver(onResize).observe(canvas);
    this.resize();
    if (!this.raf) this.loop(0);
  },

  refreshPalette() {
    try {
      const cs = getComputedStyle(document.documentElement);
      const a = cs.getPropertyValue("--accent").trim();
      const b = cs.getPropertyValue("--accent-2").trim();
      const p = cs.getPropertyValue("--pink").trim();
      this.palette = { accent: a || "#4cc2ff", accent2: b || "#8b7cff", pink: p || "#ff8bd0" };
    } catch { /* ignore */ }
  },

  resize() {
    const c = this.canvas;
    if (!c) return;
    const rect = c.getBoundingClientRect();
    if (rect.width < 2 || rect.height < 2) return;
    const dpr = Math.min(window.devicePixelRatio || 1, 1.5);
    this.w = rect.width;
    this.h = rect.height;
    this.scale = dpr;
    const bw = Math.max(2, Math.floor(rect.width * dpr));
    const bh = Math.max(2, Math.floor(rect.height * dpr));
    if (c.width !== bw || c.height !== bh) {
      c.width = bw;
      c.height = bh;
    }
  },

  loop(ts) {
    this.raf = requestAnimationFrame((t) => this.loop(t));
    const c = this.canvas, g = this.ctx;
    if (!c || !g || !c.isConnected || c.offsetParent === null || document.hidden) return;
    if (ts - this.last < 30) return; // ~30fps cap
    this.last = ts;
    this.draw(ts / 1000);
  },

  energy(f) {
    const n = f.length;
    if (!n) return { bass: 0, mid: 0, treb: 0 };
    let b = 0, bn = 0, m = 0, mn = 0, t = 0, tn = 0;
    const nB = Math.max(3, Math.floor(n * 0.07));
    const nM = Math.max(3, Math.floor(n * 0.28));
    const nT = Math.max(3, Math.floor(n * 0.62));
    for (let i = 0; i < n; i++) {
      const v = f[i] / 255;
      if (i < nB) { b += v; bn++; }
      else if (i < nM) { m += v; mn++; }
      else if (i < nT) { t += v; tn++; }
    }
    return {
      bass: bn ? b / bn : 0,
      mid: mn ? m / mn : 0,
      treb: tn ? t / tn : 0,
    };
  },

  draw(now) {
    const c = this.canvas, g = this.ctx;
    if (!c || !g || this.w < 4 || this.h < 4) return;
    const W = this.w, H = this.h;
    g.setTransform(this.scale, 0, 0, this.scale, 0, 0);
    g.clearRect(0, 0, W, H);

    const a = visualizer.analyser;
    const playing = !!visualizer.playing;
    let bass = 0, mid = 0, treb = 0;
    if (a) {
      if (!this.freq || this.freq.length !== a.frequencyBinCount) this.freq = new Uint8Array(a.frequencyBinCount);
      if (!this.time || this.time.length !== a.fftSize) this.time = new Uint8Array(a.fftSize);
      try {
        a.getByteFrequencyData(this.freq);
        a.getByteTimeDomainData(this.time);
        const e = this.energy(this.freq);
        bass = e.bass; mid = e.mid; treb = e.treb;
      } catch { /* ignore */ }
    }
    const idle = 0.22 + 0.07 * Math.sin(now * 1.3);
    if (!playing) { bass = idle * 0.55; mid = idle * 0.7; treb = idle * 0.45; }
    if (bass + mid + treb < 0.02) { bass = Math.max(bass, idle * 0.4); mid = Math.max(mid, idle * 0.5); }

    let cx = W / 2, cy = H * 0.43, baseR = Math.min(W, H) * 0.18;
    if (this.artEl && this.artEl.getBoundingClientRect) {
      const ar = this.artEl.getBoundingClientRect();
      const cr = c.getBoundingClientRect();
      if (ar.width > 4 && cr.width > 4) {
        cx = ar.left - cr.left + ar.width / 2;
        cy = ar.top - cr.top + ar.height / 2;
        baseR = Math.max(48, ar.width / 2);
      }
    }
    const accent = this.palette.accent;
    const accent2 = this.palette.accent2;
    const pink = this.palette.pink;

    g.save();

    // Ambient light pools that breathe with the music.
    g.globalCompositeOperation = "lighter";
    const pools = [
      { x: cx - baseR * 1.35, y: cy + baseR * 0.55, r: Math.max(W, H) * 0.52, col: accent, a: 0.22 + bass * 0.36 },
      { x: cx + baseR * 1.45, y: cy - baseR * 0.35, r: Math.max(W, H) * 0.48, col: accent2, a: 0.18 + mid * 0.34 },
      { x: cx, y: cy + baseR * 1.9, r: Math.max(W, H) * 0.55, col: pink, a: 0.10 + treb * 0.22 },
    ];
    for (const p of pools) {
      const rad = p.r * (0.92 + bass * 0.14);
      const grad = g.createRadialGradient(p.x, p.y, 0, p.x, p.y, rad);
      grad.addColorStop(0, rgba(p.col, Math.min(0.55, p.a)));
      grad.addColorStop(0.55, rgba(p.col, Math.min(0.2, p.a * 0.45)));
      grad.addColorStop(1, rgba(p.col, 0));
      g.fillStyle = grad;
      g.fillRect(p.x - rad, p.y - rad, rad * 2, rad * 2);
    }

    // Concentric pulses radiating around the artwork.
    g.globalCompositeOperation = "source-over";
    const ringCount = 4;
    for (let i = 0; i < ringCount; i++) {
      const wobble = Math.sin(now * 1.4 + i * 0.8) * baseR * 0.018;
      const rad = baseR * (1.08 + i * 0.14) + bass * baseR * (0.07 + i * 0.015) + wobble;
      g.beginPath();
      g.arc(cx, cy, rad, 0, Math.PI * 2);
      g.strokeStyle = i % 2 ? accent2 : accent;
      g.globalAlpha = (0.24 - i * 0.045) * (0.55 + bass * 1.35);
      g.lineWidth = Math.max(1, 2.1 - i * 0.35);
      g.stroke();
    }

    // Radial equalizer ticks that vibrate with frequency bands.
    if (playing && this.freq && this.freq.length) {
      const n = 56;
      const usable = Math.floor(this.freq.length * 0.58);
      g.lineCap = "round";
      for (let i = 0; i < n; i++) {
        const t = i / n;
        const idx = Math.min(usable - 1, Math.floor(Math.pow(t, 1.55) * usable));
        const v = this.freq[idx] / 255;
        const ang = -Math.PI / 2 + t * Math.PI * 2;
        const r0 = baseR * 1.26 + bass * baseR * 0.05;
        const len = baseR * (0.025 + v * 0.2);
        const cs = Math.cos(ang), sn = Math.sin(ang);
        g.beginPath();
        g.moveTo(cx + cs * r0, cy + sn * r0);
        g.lineTo(cx + cs * (r0 + len), cy + sn * (r0 + len));
        g.strokeStyle = i % 2 ? accent2 : accent;
        g.globalAlpha = 0.16 + v * 0.36;
        g.lineWidth = 2.2;
        g.stroke();
      }
    }

    // Bottom waveform ribbon.
    g.globalCompositeOperation = "lighter";
    const waveY = H * 0.86;
    const amp = H * 0.055 * (0.35 + mid * 1.8);
    const grad = g.createLinearGradient(0, 0, W, 0);
    grad.addColorStop(0, accent);
    grad.addColorStop(0.5, accent2);
    grad.addColorStop(1, pink);
    g.strokeStyle = grad;
    g.lineJoin = "round";
    for (let pass = 0; pass < 2; pass++) {
      g.beginPath();
      const pts = 90;
      const len = this.time ? this.time.length : 0;
      for (let j = 0; j <= pts; j++) {
        const t = j / pts;
        let s;
        if (playing && len) s = (this.time[Math.floor(t * (len - 1))] - 128) / 128;
        else s = Math.sin(now * 1.6 + t * 10) * 0.16;
        const x = t * W;
        const y = waveY + s * amp + Math.sin(now * 1.2 + t * 14 + pass * 1.7) * (4 + pass * 2);
        if (j === 0) g.moveTo(x, y); else g.lineTo(x, y);
      }
      g.globalAlpha = pass ? 0.18 : 0.42 + mid * 0.25;
      g.lineWidth = pass ? 1.2 : 2;
      g.stroke();
    }
    g.restore();
  },
};

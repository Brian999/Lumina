// Spectrum visualizations: classic bars, LED meters, neon waves, orbit rings,
// aurora ribbons and an oscilloscope. All driven by the Web Audio analyser.
export const STYLES = [
  { id: "classic", name: "viz.classic", desc: "viz.desc.classic" },
  { id: "led", name: "viz.led", desc: "viz.desc.led" },
  { id: "neon", name: "viz.neon", desc: "viz.desc.neon" },
  { id: "orbit", name: "viz.orbit", desc: "viz.desc.orbit" },
  { id: "ribbon", name: "viz.ribbon", desc: "viz.desc.ribbon" },
  { id: "scope", name: "viz.scope", desc: "viz.desc.scope" },
];

const LEGACY = { mirror: "classic", bars: "led", wave: "neon" };

const PALETTE = {
  cyan: "#38bdf8",
  blue: "#5b8cff",
  violet: "#a78bfa",
  pink: "#f472b6",
  teal: "#2dd4bf",
  amber: "#fbbf24",
  white: "#ffffff",
};

function makeStars(n, w, h) {
  const stars = [];
  let seed = 1337;
  const rnd = () => {
    seed = (seed * 1664525 + 1013904223) >>> 0;
    return seed / 4294967296;
  };
  for (let i = 0; i < n; i++) {
    stars.push({ x: rnd(), y: rnd(), r: rnd() * 1.8 + 0.4, p: rnd() * Math.PI * 2, s: rnd() * 0.8 + 0.3 });
  }
  return stars;
}

export const visualizer = {
  canvas: null,
  ctx: null,
  analyser: null,
  artEl: null,
  style: "classic",
  enabled: true,
  playing: false,
  freq: null,
  time: null,
  peaks: [],
  stars: [],
  ribbons: [],
  raf: 0,
  lastW: 0,
  lastH: 0,
  scale: 1,
  smoothed: null,
  palette: { accent: "#0a84ff", accent2: "#bf5af2" },

  attach(canvas, artEl) {
    this.canvas = canvas;
    this.artEl = artEl || null;
    this.ctx = canvas ? canvas.getContext("2d") : null;
    this.stars = makeStars(90, 1, 1);
    this.lastW = 0;
    this.lastH = 0;
    this.refreshPalette();
    const resize = () => this.resize();
    window.addEventListener("resize", resize);
    if (window.ResizeObserver && canvas) new ResizeObserver(resize).observe(canvas);
    this.resize();
    if (!this.raf) this.loop();
    if (this.enabled) this.draw();
  },

  setAnchorEl(el) { this.artEl = el; },

  refreshPalette() {
    try {
      const cs = getComputedStyle(document.documentElement);
      const a = cs.getPropertyValue("--accent").trim();
      const b = cs.getPropertyValue("--accent-2").trim();
      if (a) this.palette.accent = a;
      if (b) this.palette.accent2 = b;
    } catch { /* keep defaults */ }
  },

  resize() {
    const c = this.canvas;
    if (!c) return;
    const rect = c.getBoundingClientRect();
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const w = Math.max(1, Math.floor(rect.width * dpr));
    const h = Math.max(1, Math.floor(rect.height * dpr));
    this.scale = dpr;
    if (w === this.lastW && h === this.lastH) return;
    this.lastW = w;
    this.lastH = h;
    c.width = w;
    c.height = h;
    this.peaks = new Array(96).fill(0);
    this.smoothed = new Array(64).fill(0);
  },

  setAnalyser(a) {
    this.analyser = a;
    if (a) {
      this.freq = new Uint8Array(a.frequencyBinCount);
      this.time = new Uint8Array(a.fftSize);
    }
  },

  setStyle(s) {
    const id = LEGACY[s] || s || "classic";
    this.style = STYLES.some((x) => x.id === id) ? id : "classic";
    this.peaks = new Array(96).fill(0);
    return this.style;
  },

  setEnabled(v) {
    this.enabled = !!v;
    if (this.enabled && this.canvas && this.canvas.isConnected && this.canvas.offsetParent !== null) this.draw();
  },
  setPlaying(v) { this.playing = !!v; },
  loop() {
    this.raf = requestAnimationFrame(() => this.loop());
    if (!this.enabled || !this.canvas || !this.ctx) return;
    if (document.hidden) return;
    if (!this.canvas.isConnected || this.canvas.offsetParent === null) return;
    this.draw();
  },

  readAudio() {
    if (this.analyser && this.freq) {
      this.analyser.getByteFrequencyData(this.freq);
      this.analyser.getByteTimeDomainData(this.time);
    }
  },

  draw() {
    const c = this.canvas, g = this.ctx;
    if (!c || !g) return;
    const W = c.width, H = c.height;
    const cssW = W / this.scale, cssH = H / this.scale;
    g.setTransform(this.scale, 0, 0, this.scale, 0, 0);
    g.clearRect(0, 0, cssW, cssH);
    if (cssW < 4 || cssH < 4) return;
    this.readAudio();
    const idle = !this.playing;
    const now = performance.now() / 1000;
    const anchor = this.anchor(cssW, cssH);
    const frame = {
      g, W: cssW, H: cssH, idle, now, anchor,
      freq: this.freq, time: this.time,
      peaks: this.peaks, smoothed: this.smoothed,
      stars: this.stars, colors: this.palette,
    };
    switch (this.style) {
      case "led": this.drawLED(frame); break;
      case "neon": this.drawNeon(frame); break;
      case "orbit": this.drawOrbit(frame); break;
      case "ribbon": this.drawRibbon(frame); break;
      case "scope": this.drawScope(frame); break;
      default: this.drawClassic(frame); break;
    }
  },

  anchor(cssW, cssH) {
    const c = this.canvas;
    let x = cssW / 2, y = cssH * 0.36, r = Math.min(cssW, cssH) * 0.2;
    if (this.artEl && c) {
      const cr = c.getBoundingClientRect();
      const ar = this.artEl.getBoundingClientRect();
      if (ar.width > 0) {
        x = ar.left - cr.left + ar.width / 2;
        y = ar.top - cr.top + ar.height / 2;
        r = ar.width / 2;
      }
    }
    return { x, y, r };
  },

  // Logarithmic band values 0..1 from the analyser.
  bands(count, usable = 0.78) {
    const out = new Array(count).fill(0);
    const f = this.freq;
    if (!f) return out;
    const bins = Math.floor(f.length * usable);
    for (let i = 0; i < count; i++) {
      const t0 = Math.pow(i / count, 1.65);
      const t1 = Math.pow((i + 1) / count, 1.65);
      const lo = Math.floor(t0 * bins);
      const hi = Math.max(lo + 1, Math.floor(t1 * bins));
      let sum = 0, n = 0;
      for (let j = lo; j < hi && j < f.length; j++) { sum += f[j]; n++; }
      let v = n ? sum / n / 255 : 0;
      v *= 0.62 + 0.6 * (i / count);
      out[i] = Math.max(0, Math.min(1, Math.pow(v, 1.12)));
    }
    return out;
  },

  timeSlice(count) {
    const out = new Array(count).fill(0.5);
    if (!this.time || this.time.length === 0) return out;
    const step = this.time.length / count;
    for (let i = 0; i < count; i++) out[i] = (this.time[Math.floor(i * step)] - 128) / 128;
    return out;
  },

  roundRect(g, x, y, w, h, r) {
    r = Math.max(0, Math.min(r, w / 2, h / 2));
    g.beginPath();
    g.moveTo(x + r, y);
    g.arcTo(x + w, y, x + w, y + h, r);
    g.arcTo(x + w, y + h, x, y + h, r);
    g.arcTo(x, y + h, x, y, r);
    g.arcTo(x, y, x + w, y, r);
    g.closePath();
  },

  // -------- classic mirrored bars --------
  drawClassic(f) {
    const { g, H, colors, idle } = f;
    const W = f.W;
    const count = Math.max(28, Math.min(84, Math.floor(W / 13)));
    const values = idle ? new Array(count).fill(0) : this.bands(count);
    const pad = W * 0.035;
    const inner = W - pad * 2;
    const gap = Math.max(1, inner / count * 0.2);
    const bw = (inner - gap * (count - 1)) / count;
    const base = H * 0.64;
    const maxH = Math.min(H * 0.26, 190);
    const grad = g.createLinearGradient(0, base - maxH, 0, base + maxH);
    grad.addColorStop(0, colors.accent2);
    grad.addColorStop(0.5, colors.accent);
    grad.addColorStop(1, colors.accent2);
    for (let i = 0; i < count; i++) {
      const v = values[i];
      if (v < 0.012) { this.peaks[i] = Math.max(0, (this.peaks[i] || 0) - 4); continue; }
      const h = Math.max(2, v * maxH);
      const x = pad + i * (bw + gap);
      g.globalAlpha = 0.92;
      g.fillStyle = grad;
      this.roundRect(g, x, base - h, bw, h * 2, Math.min(bw / 2, 4));
      g.fill();
      const peak = Math.max(h, (this.peaks[i] || 0) - 3);
      this.peaks[i] = peak;
      if (peak > 4 && !idle) {
        g.globalAlpha = 0.5;
        g.fillStyle = "#fff";
        g.fillRect(x, base - peak - 2, bw, 1.5);
        g.fillRect(x, base + peak + 1, bw, 1.5);
      }
    }
    g.globalAlpha = 1;
    if (idle) {
      const line = g.createLinearGradient(0, 0, W, 0);
      line.addColorStop(0, colors.accent2); line.addColorStop(0.5, colors.accent); line.addColorStop(1, colors.accent2);
      g.globalAlpha = 0.25; g.fillStyle = line;
      g.fillRect(pad, base - 1, inner, 2); g.globalAlpha = 1;
    }
  },

  // -------- segmented LED meters with starfield --------
  drawLED(f) {
    const { g, H, idle, colors } = f;
    const W = f.W;
    const count = Math.max(24, Math.min(56, Math.floor(W / 17)));
    const values = idle ? new Array(count).fill(0) : this.bands(count);
    const pad = W * 0.04;
    const inner = W - pad * 2;
    const gap = Math.max(2, inner / count * 0.34);
    const bw = (inner - gap * (count - 1)) / count;
    const base = H * 0.72;
    const maxH = Math.min(H * 0.42, 260);
    const seg = Math.max(3, bw * 0.34);
    const segGap = Math.max(2, seg * 0.7);
    const now = f.now;
    // starfield
    for (const s of f.stars) {
      const tw = 0.35 + 0.65 * (0.5 + 0.5 * Math.sin(now * 1.7 + s.p));
      g.globalAlpha = idle ? 0.18 * tw : 0.34 * tw;
      g.fillStyle = "#bfdbfe";
      g.beginPath();
      g.arc(s.x * W, s.y * H * 0.72, s.r * (H / 700), 0, Math.PI * 2);
      g.fill();
    }
    g.globalAlpha = 1;
    for (let i = 0; i < count; i++) {
      const v = values[i];
      const h = Math.max(seg, v * maxH);
      const x = pad + i * (bw + gap);
      const nSeg = Math.max(1, Math.floor(h / (seg + segGap)));
      for (let s = 0; s < nSeg; s++) {
        const y = base - s * (seg + segGap) - seg;
        const t = s / Math.max(1, nSeg - 1);
        g.fillStyle = t > 0.82 ? PALETTE.amber : t > 0.55 ? PALETTE.pink : t > 0.3 ? PALETTE.cyan : PALETTE.blue;
        g.globalAlpha = 0.28 + 0.72 * Math.min(1, v * 1.5);
        this.roundRect(g, x, y, bw, seg, Math.min(2.5, bw / 2));
        g.fill();
      }
      // faint reflection
      g.globalAlpha = 0.07;
      g.fillStyle = colors.accent;
      g.fillRect(x, base + 6, bw, Math.max(2, v * maxH * 0.25));
    }
    g.globalAlpha = 1;
  },

  // -------- glowing neon waveform + particles --------
  drawNeon(f) {
    const { g, W, H, idle, now } = f;
    const n = 220;
    const wave = this.timeSlice(n);
    const baseY = H * 0.56;
    const amp = Math.min(H * 0.24, 170);
    const layers = [
      { color: PALETTE.cyan, alpha: 0.95, width: 2.6, off: 0, gain: 1 },
      { color: PALETTE.pink, alpha: 0.65, width: 1.8, off: 0.55, gain: 0.8 },
      { color: PALETTE.violet, alpha: 0.5, width: 1.4, off: 1.15, gain: 0.62 },
    ];
    g.lineJoin = "round";
    g.lineCap = "round";
    for (const L of layers) {
      g.beginPath();
      for (let i = 0; i < n; i++) {
        const t = i / (n - 1);
        const x = t * W;
        let v = wave[i] * L.gain;
        if (idle) v = 0.18 * Math.sin(t * 10 + now * 1.3 + L.off) + 0.06 * Math.sin(t * 27 + now * 2.2);
        else v += 0.05 * Math.sin(t * 9 + now * 1.7 + L.off);
        const y = baseY + v * amp * 1.9 + (L.off - 0.85) * 22;
        if (i === 0) g.moveTo(x, y); else g.lineTo(x, y);
      }
      g.strokeStyle = L.color;
      g.globalAlpha = L.alpha;
      g.lineWidth = L.width;
      g.shadowBlur = 14;
      g.shadowColor = L.color;
      g.stroke();
      g.shadowBlur = 0;
      g.globalAlpha = 1;
    }
    // particles at strong peaks
    if (!idle) {
      const values = this.bands(48);
      for (let k = 0; k < values.length; k += 3) {
        const v = values[k];
        if (v < 0.35) continue;
        const t = k / values.length;
        const x = t * W + Math.sin(now * 1.7 + k) * 8;
        const y = baseY - v * amp * 2 * (0.9 + 0.2 * Math.sin(now * 2 + k));
        g.globalAlpha = 0.35 + v * 0.5;
        g.fillStyle = k % 2 ? PALETTE.cyan : PALETTE.pink;
        g.beginPath();
        g.arc(x, y, 1.2 + v * 2.2, 0, Math.PI * 2);
        g.fill();
      }
      g.globalAlpha = 1;
    }
  },

  // -------- circular rings around the artwork --------
  drawOrbit(f) {
    const { g, anchor, idle, now, colors } = f;
    const cx = anchor.x, cy = anchor.y;
    const baseR = Math.max(60, anchor.r * 1.22);
    const values = this.bands(96);
    const rot = now * 0.12;
    g.save();
    g.translate(cx, cy);
    // rings
    for (let ring = 0; ring < 3; ring++) {
      const r = baseR + ring * 14;
      g.beginPath();
      g.arc(0, 0, r, 0, Math.PI * 2);
      g.strokeStyle = ring === 0 ? colors.accent : ring === 1 ? PALETTE.cyan : PALETTE.pink;
      g.globalAlpha = ring === 0 ? 0.5 : 0.18;
      g.lineWidth = ring === 0 ? 2 : 1;
      g.shadowBlur = ring === 0 ? 16 : 8;
      g.shadowColor = g.strokeStyle;
      g.stroke();
    }
    g.shadowBlur = 0;
    // radial bars
    const count = 72;
    for (let i = 0; i < count; i++) {
      const a = (i / count) * Math.PI * 2 + rot;
      const v = idle ? 0.06 : values[Math.floor((i / count) * values.length)];
      const len = 6 + v * (baseR * 0.55);
      const x1 = Math.cos(a) * baseR;
      const y1 = Math.sin(a) * baseR;
      const x2 = Math.cos(a) * (baseR + len);
      const y2 = Math.sin(a) * (baseR + len);
      g.strokeStyle = i % 3 === 0 ? PALETTE.pink : PALETTE.cyan;
      g.globalAlpha = 0.35 + v * 0.6;
      g.lineWidth = 2.2;
      g.beginPath();
      g.moveTo(x1, y1);
      g.lineTo(x2, y2);
      g.stroke();
    }
    // dotted outer ring
    g.rotate(rot * 1.6);
    for (let i = 0; i < 48; i++) {
      const a = (i / 48) * Math.PI * 2;
      const v = idle ? 0.3 : values[Math.floor((i / 48) * values.length)];
      const rr = baseR + baseR * 0.42 + v * 10;
      g.globalAlpha = 0.2 + v * 0.6;
      g.fillStyle = i % 2 ? PALETTE.violet : PALETTE.cyan;
      g.beginPath();
      g.arc(Math.cos(a) * rr, Math.sin(a) * rr, 1.6, 0, Math.PI * 2);
      g.fill();
    }
    g.restore();
    g.globalAlpha = 1;
  },

  // -------- flowing aurora ribbons --------
  drawRibbon(f) {
    const { g, W, H, idle, now } = f;
    const values = this.bands(40);
    const center = H * 0.5;
    const colors = [PALETTE.teal, PALETTE.cyan, PALETTE.violet, PALETTE.pink];
    for (let layer = 0; layer < colors.length; layer++) {
      const off = (layer - 1.5) * H * 0.055;
      const amp = H * (0.09 + layer * 0.012);
      g.beginPath();
      for (let i = 0; i <= 80; i++) {
        const t = i / 80;
        const v = idle ? 0 : values[Math.min(values.length - 1, Math.floor(t * values.length))];
        const x = t * W;
        const y = center + off
          + Math.sin(t * 7 + now * (0.6 + layer * 0.13) + layer * 1.7) * amp * (0.5 + v)
          + v * amp * 1.5 * Math.sin(t * 13 + now * 1.1);
        if (i === 0) g.moveTo(x, y); else g.lineTo(x, y);
      }
      g.strokeStyle = colors[layer];
      g.globalAlpha = idle ? 0.12 : 0.55;
      g.lineWidth = 2.2;
      g.shadowBlur = 16;
      g.shadowColor = colors[layer];
      g.stroke();
      g.shadowBlur = 0;
      // translucent body below the curve
      g.lineTo(W, H);
      g.lineTo(0, H);
      g.closePath();
      const grad = g.createLinearGradient(0, center - H * 0.2, 0, H);
      grad.addColorStop(0, colors[layer]);
      grad.addColorStop(1, "rgba(0,0,0,0)");
      g.fillStyle = grad;
      g.globalAlpha = idle ? 0.03 : 0.07;
      g.fill();
      g.globalAlpha = 1;
    }
  },

  // -------- scrolling oscilloscope --------
  drawScope(f) {
    const { g, W, H, idle, now } = f;
    const values = this.timeSlice(160);
    const base = H * 0.56;
    // grid
    g.globalAlpha = 0.1;
    g.strokeStyle = "#7dd3fc";
    g.lineWidth = 1;
    for (let x = 0; x < W; x += W / 16) {
      g.beginPath(); g.moveTo(x, H * 0.28); g.lineTo(x, H * 0.8); g.stroke();
    }
    for (let y = H * 0.28; y <= H * 0.8; y += H * 0.08) {
      g.beginPath(); g.moveTo(0, y); g.lineTo(W, y); g.stroke();
    }
    g.globalAlpha = 0.25;
    g.beginPath(); g.moveTo(0, base); g.lineTo(W, base); g.stroke();
    g.globalAlpha = 1;
    // waveform
    g.beginPath();
    for (let i = 0; i < values.length; i++) {
      const t = i / (values.length - 1);
      const v = idle ? 0.02 * Math.sin(t * 20 + now * 2) : values[i];
      const x = t * W;
      const y = base + v * H * 0.22;
      if (i === 0) g.moveTo(x, y); else g.lineTo(x, y);
    }
    g.strokeStyle = PALETTE.teal;
    g.lineWidth = 2;
    g.shadowBlur = 12;
    g.shadowColor = PALETTE.teal;
    g.stroke();
    g.shadowBlur = 0;
    // faint spectrum above
    const bars = 64;
    const vals = this.bands(bars);
    for (let i = 0; i < bars; i++) {
      const x = (i / bars) * W;
      const h = vals[i] * H * 0.2;
      g.globalAlpha = 0.18 + vals[i] * 0.35;
      g.strokeStyle = PALETTE.cyan;
      g.lineWidth = 1;
      g.beginPath(); g.moveTo(x, H * 0.28); g.lineTo(x, H * 0.28 + h); g.stroke();
    }
    g.globalAlpha = 1;
  },

  // Static preview used by the style picker.
  // Static preview used by the style picker.
  drawPreview(cv, styleId) {
    if (!cv) return;
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const rect = cv.getBoundingClientRect();
    cv.width = Math.max(1, Math.floor(rect.width * dpr));
    cv.height = Math.max(1, Math.floor(rect.height * dpr));
    const g = cv.getContext("2d");
    const W = cv.width / dpr, H = cv.height / dpr;
    g.setTransform(dpr, 0, 0, dpr, 0, 0);
    g.clearRect(0, 0, W, H);
    const freq = new Uint8Array(512);
    for (let i = 0; i < 512; i++) {
      const t = i / 512;
      const g1 = Math.exp(-Math.pow((t - 0.12) / 0.07, 2));
      const g2 = Math.exp(-Math.pow((t - 0.32) / 0.1, 2)) * 0.8;
      const g3 = Math.exp(-Math.pow((t - 0.6) / 0.08, 2)) * 0.55;
      freq[i] = Math.min(255, 30 + 190 * (g1 + g2 + g3) + 18 * Math.sin(i * 0.7));
    }
    const time = new Uint8Array(1024);
    for (let i = 0; i < 1024; i++) {
      time[i] = 128 + 60 * Math.sin(i / 18) * Math.sin(i / 97) + 18 * Math.sin(i / 4.3);
    }
    const prev = {
      canvas: this.canvas, freq: this.freq, time: this.time, peaks: this.peaks,
      smoothed: this.smoothed, stars: this.stars, artEl: this.artEl,
    };
    this.canvas = cv;
    this.freq = freq;
    this.time = time;
    this.peaks = new Array(96).fill(0);
    this.smoothed = new Array(64).fill(0);
    this.stars = makeStars(90, 1, 1);
    this.artEl = null;
    const frame = {
      g, W, H, idle: false, now: 1.7,
      anchor: { x: W / 2, y: H * 0.42, r: Math.min(W, H) * 0.24 },
      freq, time, peaks: this.peaks, smoothed: this.smoothed, stars: this.stars,
      colors: this.palette,
    };
    switch (styleId) {
      case "led": this.drawLED(frame); break;
      case "neon": this.drawNeon(frame); break;
      case "orbit": this.drawOrbit(frame); break;
      case "ribbon": this.drawRibbon(frame); break;
      case "scope": this.drawScope(frame); break;
      default: this.drawClassic(frame); break;
    }
    this.canvas = prev.canvas;
    this.freq = prev.freq;
    this.time = prev.time;
    this.peaks = prev.peaks;
    this.smoothed = prev.smoothed;
    this.stars = prev.stars;
    this.artEl = prev.artEl;
  },

  bandsWith(freq, count, usable = 0.78) {
    const out = new Array(count).fill(0);
    const bins = Math.floor(freq.length * usable);
    for (let i = 0; i < count; i++) {
      const t0 = Math.pow(i / count, 1.65);
      const t1 = Math.pow((i + 1) / count, 1.65);
      const lo = Math.floor(t0 * bins);
      const hi = Math.max(lo + 1, Math.floor(t1 * bins));
      let sum = 0, n = 0;
      for (let j = lo; j < hi && j < freq.length; j++) { sum += freq[j]; n++; }
      let v = n ? sum / n / 255 : 0;
      v *= 0.62 + 0.6 * (i / count);
      out[i] = Math.max(0, Math.min(1, Math.pow(v, 1.12)));
    }
    return out;
  },

  timeSliceWith(time, count) {
    const out = new Array(count).fill(0.5);
    if (!time || time.length === 0) return out;
    const step = time.length / count;
    for (let i = 0; i < count; i++) out[i] = (time[Math.floor(i * step)] - 128) / 128;
    return out;
  },
};


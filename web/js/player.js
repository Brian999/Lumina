// Playback engine: queue, Web Audio equalizer, subtitles, media session.
import { api } from "./api.js";
import { Subtitles } from "./subtitles.js";

const FREQS = [31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000];

// Tone + room presets shared by music and video. Each preset carries a 10-band
// curve and the parameters of a procedurally generated stereo impulse.
export const SOUND_PRESETS = {
  off:      { eq: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0], space: { wet: 0 } },
  hall:     { eq: [2, 1, 0, 0, -1, 0, 1, 2, 3, 2], space: { decay: 2.6, wet: 0.30, pre: 22, damp: 0.45 } },
  hifi:     { eq: [1, 1, 1, 0, 0, 0, 1, 1, 2, 2], space: { wet: 0 } },
  cinema:   { eq: [4, 3, 1, 0, 0, 1, 2, 3, 4, 3], space: { decay: 1.4, wet: 0.24, pre: 15, damp: 0.55 } },
  church:   { eq: [2, 1, 0, 0, -1, 0, 1, 2, 3, 2], space: { decay: 4.2, wet: 0.42, pre: 45, damp: 0.50 } },
  living:   { eq: [2, 2, 1, 0, 0, 0, 1, 1, 2, 2], space: { decay: 0.7, wet: 0.14, pre: 8, damp: 0.50 } },
  concert:  { eq: [3, 2, 0, -1, 0, 1, 2, 3, 4, 3], space: { decay: 2.0, wet: 0.30, pre: 18, damp: 0.35 } },
  vocal:    { eq: [-3, -2, 0, 3, 4, 3, 2, 0, -1, -2], space: { decay: 0.35, wet: 0.06, pre: 3, damp: 0.60 } },
  rock:     { eq: [5, 3, -1, -2, 0, 1, 2, 3, 4, 5], space: { decay: 0.45, wet: 0.10, pre: 4, damp: 0.40 } },
  country:  { eq: [2, 2, 1, 1, 0, 1, 2, 3, 3, 2], space: { decay: 0.40, wet: 0.08, pre: 3, damp: 0.45 } },
  metal:    { eq: [6, 4, -2, -3, 0, 1, 3, 4, 5, 4], space: { decay: 0.50, wet: 0.09, pre: 4, damp: 0.35 } },
  rap:      { eq: [7, 5, 1, 2, -1, -1, 1, 2, 3, 4], space: { decay: 0.50, wet: 0.10, pre: 4, damp: 0.40 } },
  bathroom: { eq: [-2, -1, 1, 2, 3, 3, 2, 3, 3, 2], space: { decay: 1.1, wet: 0.34, pre: 4, damp: 0.15 } },
  car:      { eq: [6, 5, 3, 1, 0, 0, 0, 1, 2, 3], space: { decay: 0.22, wet: 0.16, pre: 2, damp: 0.40 } },
  basement: { eq: [4, 3, 0, -1, -2, -1, 0, 1, 1, 0], space: { decay: 1.8, wet: 0.26, pre: 10, damp: 0.75 } },
  club:     { eq: [5, 6, 3, 1, 0, 0, -1, 1, 3, 4], space: { decay: 1.2, wet: 0.22, pre: 6, damp: 0.30 } },
};

export const SOUND_IDS = ["off", "hall", "hifi", "cinema", "church", "living", "concert", "vocal", "rock", "country", "metal", "rap", "bathroom", "car", "basement", "club"];

const impulseCache = new Map();

// makeImpulse synthesises a stereo room response so no audio assets are needed.
function makeImpulse(ac, id, p) {
  const key = id + "|" + ac.sampleRate;
  if (impulseCache.has(key)) return impulseCache.get(key);
  const rate = ac.sampleRate;
  const pre = Math.max(1, Math.floor(rate * (p.pre / 1000)));
  const tail = Math.max(1, Math.floor(rate * Math.max(0.1, p.decay)));
  const len = pre + tail;
  const buf = ac.createBuffer(2, len, rate);
  let seed = 2166136261;
  const rnd = () => {
    seed ^= seed << 13; seed >>>= 0;
    seed ^= seed >> 17;
    seed ^= seed << 5; seed >>>= 0;
    return (seed % 20001) / 10000 - 1;
  };
  for (let ch = 0; ch < 2; ch++) {
    const d = buf.getChannelData(ch);
    let lp = 0;
    const alpha = 0.05 + 0.5 * (1 - Math.min(0.9, p.damp));
    for (let i = pre; i < len; i++) {
      const t = (i - pre) / tail;
      const env = Math.pow(1 - t, 1.6 + p.damp * 2.2) * Math.exp(-t * 2.4);
      lp = lp * (1 - alpha) + rnd() * alpha;
      d[i] = lp * env * 0.9;
    }
    for (let k = 0; k < 5; k++) {
      const idx = pre + Math.floor((0.05 + 0.16 * (k + 1)) * rate * (ch === 0 ? 1 : 1.06));
      if (idx < len) d[idx] += (0.5 - k * 0.07) * (ch === 0 ? 1 : -0.85);
    }
  }
  impulseCache.set(key, buf);
  return buf;
}

function dbToGain(db) { return Math.pow(10, (db || 0) / 20); }

class Player {
  constructor() {
    this.audio = document.createElement("audio");
    this.audio.preload = "auto";
    this.audio.crossOrigin = "anonymous";
    this.audio.id = "audioEl";
    document.body.appendChild(this.audio);
    this.video = document.getElementById("videoEl");
    if (this.video) this.video.crossOrigin = "anonymous";

    this.queue = [];
    this.index = -1;
    this.order = [];
    this.entry = null;
    this.plan = null;
    this.playing = false;
    this.loading = false;
    this.duration = 0;
    this.currentTime = 0;
    this.buffered = 0;
    this.live = false;
    this.kind = "audio";
    this.repeat = "off";
    this.shuffle = false;
    this.volume = 0.8;
    this.muted = false;
    this.speed = 1;
    this.pending = null;
    this.preparePct = 0;
    this.subs = new Subtitles();
    this.subTrackId = "";
    this.subExternal = "";
    this.failStreak = 0;
    this._autoplayMuted = false;
    this.playedMarked = false;
    this.lastPosSave = 0;

    this.actx = null;
    this.chain = null;
    this.sources = new WeakMap();

    this.onState = null;
    this.onError = null;
    this.onPreparedChange = null;

    this.getSettings = () => ({});
    this.saveSettings = () => {};
    this.lang = "en";

    this._bindElements(this.audio);
    this._bindElements(this.video);
    this._timer = null;
  }

  _bindElements(el) {
    el.addEventListener("ended", () => {
      if (this._activeEl() !== el) return;
      if (this.pending || this.loading) return;
      this.next(true);
    });
    el.addEventListener("timeupdate", () => {
      if (this._activeEl() !== el) return;
      this.currentTime = el.currentTime || 0;
      this._updateBuffered(el);
      this.emit(true);
    });
    el.addEventListener("loadedmetadata", () => {
      if (this._activeEl() !== el) return;
      if (isFinite(el.duration)) this.duration = el.duration;
      this.loading = false;
      this.emit();
    });
    el.addEventListener("play", () => {
      if (this._activeEl() !== el) return;
      this.playing = true;
      this.failStreak = 0;
    this._autoplayMuted = false;
      this.emit();
      this._startTimer();
      this._markPlayed();
      this._setMediaSessionState();
    });
    el.addEventListener("pause", () => {
      if (this._activeEl() !== el) return;
      this.playing = false;
      this.emit();
      this._stopTimer();
      this._savePosition(true);
      this._setMediaSessionState();
    });
    el.addEventListener("waiting", () => {
      if (this._activeEl() !== el) return;
      this.loading = true;
      this.emit();
    });
    el.addEventListener("canplay", () => {
      if (this._activeEl() !== el) return;
      this.loading = false;
      this.emit();
    });
    el.addEventListener("error", () => {
      if (this._activeEl() !== el) return;
      if (this.pending || this.loading) return;
      this._onMediaError(el);
    });
    el.addEventListener("volumechange", () => this.emit());
  }

  _activeEl() {
    return this.kind === "video" ? this.video : this.audio;
  }

  _updateBuffered(el) {
    try {
      const b = el.buffered;
      if (b && b.length && this.duration > 0) this.buffered = b.end(b.length - 1) / this.duration;
    } catch { /* ignore */ }
  }

  init(opts) {
    this.getSettings = opts.getSettings || this.getSettings;
    this.saveSettings = opts.saveSettings || this.saveSettings;
    this.lang = opts.lang || this.lang;
    const st = this.getSettings() || {};
    this.repeat = st.repeat || "off";
    this.shuffle = !!st.shuffle;
    this.volume = st.volume != null ? st.volume : 0.8;
    this.muted = !!st.muted;
    this.speed = st.speed || 1;
    this.audio.volume = this.volume;
    this.audio.muted = this.muted;
    this.video.volume = this.volume;
    this.video.muted = this.muted;
    this.applyEQ(st.eq);
    this.applySpace(st.soundEffect);
    this._setMediaSessionHandlers();
    window.addEventListener("beforeunload", () => this._savePosition(true));
    setInterval(() => this._savePosition(false), 20000);
  }

  setLang(lang) { this.lang = lang; }

  emit(tick = false) {
    if (this.onState) this.onState(this, tick);
  }

  // ---------- queue ----------
  _buildOrder(start) {
    const n = this.queue.length;
    const rest = [];
    for (let i = 0; i < n; i++) if (i !== start) rest.push(i);
    if (this.shuffle) {
      for (let i = rest.length - 1; i > 0; i--) {
        const j = Math.floor(Math.random() * (i + 1));
        [rest[i], rest[j]] = [rest[j], rest[i]];
      }
      this.order = [start, ...rest];
    } else {
      this.order = [...Array(n).keys()];
    }
  }

  async setQueue(entries, startIndex = 0, autoplay = true) {
    this.queue = entries.slice();
    if (!this.queue.length) { this.stop(); return; }
    this.index = Math.max(0, Math.min(startIndex, this.queue.length - 1));
    this._buildOrder(this.index);
    await this.load(this.queue[this.index], autoplay);
  }

  async playEntries(entries) {
    if (!entries || !entries.length) return;
    await this.setQueue(entries, 0, true);
  }

  async playNow(entry) {
    const list = [...this.queue];
    list.splice(this.index + 1, 0, entry);
    this.queue = list;
    this.index = this.index + 1;
    this._buildOrder(this.index);
    await this.load(entry, true);
  }

  addToQueue(entries, playNext = false) {
    const list = Array.isArray(entries) ? entries : [entries];
    if (!this.queue.length) {
      this.setQueue(list, 0, false);
      return;
    }
    if (playNext) this.queue.splice(this.index + 1, 0, ...list);
    else this.queue.push(...list);
    this._buildOrder(this.index);
    this.emit();
  }

  removeFromQueue(i) {
    if (i < 0 || i >= this.queue.length) return;
    const isCurrent = i === this.index;
    const currentEntry = this.entry;
    this.queue.splice(i, 1);
    if (!this.queue.length) { this.stop(); return; }
    if (i < this.index) this.index--;
    if (isCurrent && this.entry) {
      const ni = this.queue.findIndex((e) => e === currentEntry);
      this.index = ni >= 0 ? ni : Math.min(this.index, this.queue.length - 1);
    }
    this._buildOrder(this.index);
    this.emit();
  }

  clearQueue() {
    this.stop();
    this.queue = [];
    this.order = [];
    this.index = -1;
    this.emit();
  }

  currentEntry() { return this.entry; }

  _entryIndexInOrder() {
    return this.order.indexOf(this.index);
  }

  async playIndex(i) {
    if (i < 0 || i >= this.queue.length) return;
    this.index = i;
    this._buildOrder(i);
    await this.load(this.queue[i], true);
  }

  async next(auto = false) {
    if (!this.queue.length) return;
    if (auto && this.repeat === "one") {
      this.seek(0);
      this.play();
      return;
    }
    const pos = this._entryIndexInOrder();
    let nextPos = pos + 1;
    if (nextPos >= this.order.length) {
      if (this.repeat === "all" || (auto && this.repeat === "all")) nextPos = 0;
      else if (this.repeat === "off") {
        this.seek(0);
        this.pause();
        this.emit();
        return;
      } else nextPos = 0;
    }
    this.index = this.order[nextPos];
    await this.load(this.queue[this.index], true);
  }

  async prev() {
    if (!this.queue.length) return;
    if (this.currentTime > 3 && !this.live) { this.seek(0); return; }
    const pos = this._entryIndexInOrder();
    let prevPos = pos - 1;
    if (prevPos < 0) prevPos = this.repeat === "all" ? this.order.length - 1 : 0;
    this.index = this.order[prevPos];
    await this.load(this.queue[this.index], true);
  }

  // ---------- loading ----------
  async fetchPlan(entry) {
    if (entry.source === "file") return api.playFile(entry.path);
    if (entry.source === "url") return api.playURL(entry.url);
    return api.playItem(entry.id);
  }

  async load(entry, autoplay = true) {
    const seq = (this._seq = (this._seq || 0) + 1);
    try { this.audio.pause(); this.video.pause(); } catch {}
    this.entry = entry;
    this.loading = true;
    this.plan = null;
    this.currentTime = 0;
    this.duration = entry.duration || 0;
    this.buffered = 0;
    this.kind = entry.kind === "video" ? "video" : (entry.kind || "audio");
    this.emit();
    let plan;
    try {
      plan = await this.fetchPlan(entry);
    } catch (err) {
      this.loading = false;
      this.emit();
      this._error(err.message || String(err));
      return;
    }
    if (seq !== this._seq) return;
    if (!plan) return;
    if (plan.state === "preparing") {
      this.kind = plan.kind || this.kind;
      this.pending = { session: plan.session, entry };
      this.preparePct = plan.progress || 0;
      this.loading = false;
      this.playing = false;
      if (this.onPreparedChange) this.onPreparedChange(plan);
      this.emit();
      this._pollPrepare(entry, plan.session);
      return;
    }
    this.pending = null;
    this.preparePct = 0;
    if (this.onPreparedChange) this.onPreparedChange(null);
    if (plan.state === "error") {
      this.loading = false;
      this.emit();
      this._error(plan.message || "playback error");
      return;
    }
    this.plan = plan;
    this.kind = plan.kind || this.kind;
    this.duration = plan.duration || 0;
    this.live = !!plan.live;
    await this._startPlan(plan, entry, autoplay);
  }

  _pollPrepare(entry, session) {
    clearTimeout(this._pollTimer);
    const seq = this._seq;
    this._pollTimer = setTimeout(async () => {
      if (!this.pending || this.pending.session !== session) return;
      if (seq !== this._seq) return;
      try {
        const plan = await this.fetchPlan(entry);
        if (!this.pending || this.pending.session !== session) return;
        if (seq !== this._seq) return;
        if (plan.state === "preparing") {
          this.preparePct = plan.progress || this.preparePct;
          if (this.onPreparedChange) this.onPreparedChange(plan);
          this.emit();
          this._pollPrepare(entry, session);
        } else if (plan.state === "ready") {
          // Claim the pending state before starting so the SSE handler cannot
          // start the same entry twice.
          this.pending = null;
          this.plan = plan;
          this.kind = plan.kind || this.kind;
          this.duration = plan.duration || this.duration;
          this.live = !!plan.live;
          if (this.onPreparedChange) this.onPreparedChange(null);
          await this._startPlan(plan, entry, true);
        } else {
          this.pending = null;
          this.onPreparedChange && this.onPreparedChange(null);
          this._error(plan.message || "preparation failed");
        }
      } catch (err) {
        this._pollPrepare(entry, session);
      }
    }, 1500);
  }

  handlePrepared(data) {
    if (!this.pending) return;
    if (data.session !== this.pending.session) return;
    if (!data.ok) {
      this.pending = null;
      if (this.onPreparedChange) this.onPreparedChange(null);
      this._error(data.error || "preparation failed");
      return;
    }
    const entry = this.pending.entry;
    this.pending = null;
    this.load(entry, true);
  }

  handlePrepare(data) {
    if (!this.pending || data.session !== this.pending.session) return;
    this.preparePct = data.pct || 0;
    if (this.onPreparedChange) this.onPreparedChange({ session: data.session, progress: data.pct, state: "preparing" });
    this.emit();
  }

  async _startPlan(plan, entry, autoplay) {
    const el = plan.kind === "video" ? this.video : this.audio;
    const other = plan.kind === "video" ? this.audio : this.video;
    try { other.pause(); } catch {}
    try { el.pause(); el.removeAttribute("src"); el.load(); } catch {}
    this.kind = plan.kind || "audio";
    this.live = !!plan.live;

    try {
      await this._ensureGraph(el);
    } catch { /* audio graph is optional */ }

    el.src = plan.streamUrl;
    el.load();
    el.playbackRate = this.speed;
    el.volume = this.volume;
    el.muted = this.muted;

    this.subTrackId = "";
    this.subExternal = "";
    this._setupSubtitles(plan, entry);

    const resume = plan.resumeAt > 0 ? plan.resumeAt : 0;
    const onMeta = () => {
      el.removeEventListener("loadedmetadata", onMeta);
      if (resume && !this.live) {
        try { el.currentTime = Math.min(resume, (el.duration || plan.duration || resume + 1) - 1); } catch {}
      }
      if (isFinite(el.duration) && el.duration > 0) this.duration = el.duration;
      this.emit();
    };
    el.addEventListener("loadedmetadata", onMeta);

    if (autoplay) {
      el.muted = this.muted || this.volume === 0;
      try {
        await el.play();
        this.playing = true;
        this._autoplayMuted = false;
      } catch (err) {
        // Browsers can block unmuted autoplay without a gesture. Retry muted
        // and restore the user's state on the next interaction.
        if (err && err.name === "NotAllowedError") {
          el.muted = true;
          try {
            await el.play();
            this.playing = true;
            this._autoplayMuted = !(this.muted || this.volume === 0);
            if (this._autoplayMuted && this.onMutedAutoplay) this.onMutedAutoplay();
          } catch {
            this.playing = false;
          }
        } else {
          this.playing = false;
        }
      }
    }
    this.loading = false;
    this.playedMarked = false;
    this._setMediaSession(plan, entry);
    this.emit();
    if (this.onState) this.onState(this, false);
  }

  // ---------- audio graph ----------
  async _ensureGraph(el) {
    if (!this.actx) {
      const AC = window.AudioContext || window.webkitAudioContext;
      if (!AC) return;
      this.actx = new AC();
      this._buildChain();
    }
    if (this.actx.state === "suspended") {
      try { await this.actx.resume(); } catch {}
    }
    if (!this.sources.has(el)) {
      try {
        const src = this.actx.createMediaElementSource(el);
        src.connect(this.chain.input);
        this.sources.set(el, src);
      } catch { /* already connected */ }
    }
    this.applyEQ(this.getSettings().eq);
    this.applySpace(this.getSettings().soundEffect);
  }

  _buildChain() {
    const ac = this.actx;
    const input = ac.createGain();
    const filters = FREQS.map((f, i) => {
      const b = ac.createBiquadFilter();
      b.type = i === 0 ? "lowshelf" : i === FREQS.length - 1 ? "highshelf" : "peaking";
      b.frequency.value = f;
      b.Q.value = 1.1;
      b.gain.value = 0;
      return b;
    });
    const mono = ac.createGain();
    mono.channelCount = 2;
    mono.channelCountMode = "explicit";
    mono.channelInterpretation = "speakers";
    const pan = ac.createStereoPanner ? ac.createStereoPanner() : ac.createGain();
    const limiter = ac.createDynamicsCompressor();
    limiter.threshold.value = -3;
    limiter.knee.value = 0;
    limiter.ratio.value = 1;
    limiter.attack.value = 0.003;
    limiter.release.value = 0.25;
    const dry = ac.createGain();
    dry.gain.value = 1;
    const convolver = ac.createConvolver();
    const wet = ac.createGain();
    wet.gain.value = 0;
    const analyser = ac.createAnalyser();
    analyser.fftSize = 2048;
    analyser.smoothingTimeConstant = 0.82;

    let node = input;
    node.connect(filters[0]);
    for (let i = 0; i < filters.length - 1; i++) filters[i].connect(filters[i + 1]);
    filters[filters.length - 1].connect(mono);
    mono.connect(pan);
    pan.connect(dry);
    dry.connect(limiter);
    pan.connect(convolver);
    convolver.connect(wet);
    wet.connect(limiter);
    limiter.connect(analyser);
    analyser.connect(ac.destination);

    this.chain = { input, filters, mono, pan, dry, convolver, wet, limiter, analyser };
    if (this.onAnalyser) this.onAnalyser(analyser);
  }

  // applySpace selects a room/tone preset and crossfades the reverb send.
  applySpace(effect) {
    if (!this.chain || !this.actx) return;
    const id = SOUND_PRESETS[effect] ? effect : "off";
    const p = SOUND_PRESETS[id];
    const ac = this.actx;
    const now = ac.currentTime;
    const { dry, wet, convolver } = this.chain;
    const room = p && p.space;
    if (!room || !room.wet) {
      wet.gain.setTargetAtTime(0, now, 0.05);
      dry.gain.setTargetAtTime(1, now, 0.05);
      convolver.buffer = null;
      this._spaceId = id;
      return;
    }
    if (this._spaceId !== id) {
      convolver.buffer = makeImpulse(ac, id, room);
      this._spaceId = id;
    }
    wet.gain.setTargetAtTime(room.wet, now, 0.08);
    dry.gain.setTargetAtTime(Math.max(0.7, 1 - room.wet * 0.6), now, 0.08);
  }

  applyEQ(eq) {
    if (!this.chain) return;
    const enabled = !!(eq && eq.enabled);
    const bands = (eq && eq.bands) || [];
    this.chain.input.gain.value = enabled ? dbToGain(eq.preamp || 0) : 1;
    this.chain.filters.forEach((f, i) => {
      f.gain.value = enabled ? (bands[i] || 0) : 0;
    });
    if (this.chain.pan.pan) this.chain.pan.pan.value = enabled ? (eq.balance || 0) : 0;
    this.chain.mono.channelCount = eq && eq.mono ? 1 : 2;
    const lim = eq ? eq.limiter : true;
    this.chain.limiter.threshold.value = lim ? -2.5 : 0;
    this.chain.limiter.ratio.value = lim ? 12 : 1;
    this.chain.limiter.knee.value = lim ? 2 : 0;
  }

  // ---------- transport ----------
  async toggle() {
    const el = this._activeEl();
    if (!this.entry) return;
    if (!el.src && this.entry) { await this.load(this.entry, true); return; }
    if (el.paused) await this.play(); else this.pause();
  }

  async play() {
    this.unlockAudio();
    const el = this._activeEl();
    try {
      await el.play();
      this.playing = true;
    } catch (err) {
      this.playing = false;
    }
    this.emit();
  }

  pause() {
    try { this._activeEl().pause(); } catch {}
    this.playing = false;
    this.emit();
  }

  stop() {
    try { this.audio.pause(); this.audio.removeAttribute("src"); this.audio.load(); } catch {}
    try { this.video.pause(); this.video.removeAttribute("src"); this.video.load(); } catch {}
    this.playing = false;
    this.loading = false;
    this.plan = null;
    this.entry = null;
    this.currentTime = 0;
    this.duration = 0;
    this.subs.clear();
    this.emit();
  }

  seek(t) {
    if (this.live) return;
    const el = this._activeEl();
    if (!el || !isFinite(el.duration)) return;
    const target = Math.max(0, Math.min(t, (el.duration || this.duration) - 0.2));
    try { el.currentTime = target; } catch {}
    this.currentTime = target;
    this.emit(true);
  }

  seekRelative(delta) {
    this.seek((this.currentTime || 0) + delta);
  }

  setVolume(v) {
    this.volume = Math.max(0, Math.min(1, v));
    if (this.volume > 0) this.muted = false;
    this.audio.volume = this.volume;
    this.video.volume = this.volume;
    this.audio.muted = this.muted;
    this.video.muted = this.muted;
    this.emit();
    return this.volume;
  }

  setMuted(m) {
    this.muted = !!m;
    this._autoplayMuted = false;
    this.audio.muted = this.muted;
    this.video.muted = this.muted;
    this.emit();
  }

  // Resume the AudioContext and restore sound after a muted autoplay fallback.
  unlockAudio() {
    if (this.actx && this.actx.state === "suspended") {
      this.actx.resume().catch(() => {});
    }
    if (this._autoplayMuted) {
      this._autoplayMuted = false;
      const el = this._activeEl();
      if (el) el.muted = this.muted || this.volume === 0;
    }
  }

  setRate(r) {
    this.speed = Math.max(0.25, Math.min(4, r || 1));
    this.audio.playbackRate = this.speed;
    this.video.playbackRate = this.speed;
    this.emit();
  }

  setRepeat(mode) {
    this.repeat = mode;
    this.emit();
  }

  cycleRepeat() {
    this.repeat = this.repeat === "off" ? "all" : this.repeat === "all" ? "one" : "off";
    return this.repeat;
  }

  setShuffle(on) {
    this.shuffle = !!on;
    this._buildOrder(this.index >= 0 ? this.index : 0);
    this.emit();
  }

  toggleShuffle() { this.setShuffle(!this.shuffle); return this.shuffle; }

  // ---------- subtitles ----------
  _setupSubtitles(plan, entry) {
    const st = this.getSettings() || {};
    this.subs.delay = (st.subtitles && st.subtitles.delayMs) || 0;
    const enabled = !(st.subtitles && st.subtitles.enabled === false);
    if (!enabled) { this.subs.clear(); return; }
    const tracks = plan.subtitles || [];
    if (!tracks.length) { this.subs.clear(); return; }
    const lang = (this.lang || "").toLowerCase();
    let pick = tracks.find((tr) => (tr.lang || "").toLowerCase().startsWith(lang.split("-")[0]) && !tr.forced)
      || tracks.find((tr) => tr.default)
      || tracks[0];
    this.setSubtitle(pick.id).catch(() => {});
  }

  async setSubtitle(trackId) {
    if (!this.plan || !this.entry) return;
    if (!trackId || trackId === "off") {
      this.subs.clear();
      this.subTrackId = "off";
      this.emit();
      return;
    }
    const src = this.entry.source === "url" ? { url: this.entry.url } : { path: this.entry.path };
    try {
      await this.subs.load(src, trackId);
      this.subTrackId = trackId;
      this.emit();
    } catch (err) {
      this.subs.clear();
      this.subTrackId = "off";
      this.emit();
      throw err;
    }
  }

  async loadExternalSubtitle(filePath) {
    if (!filePath) return;
    await this.setSubtitle("x:" + filePath);
  }

  // ---------- misc ----------
  _startTimer() {
    this._stopTimer();
    this._timer = setInterval(() => {
      if (!this.playing) return;
      this.emit(true);
    }, 250);
  }

  _stopTimer() {
    if (this._timer) { clearInterval(this._timer); this._timer = null; }
  }

  _markPlayed() {
    if (this.playedMarked || !this.entry || this.entry.source !== "item") return;
    this.playedMarked = true;
    const id = this.entry.id;
    setTimeout(() => {
      if (this.entry && this.entry.id === id && this.currentTime > 3) api.played(id, this.currentTime);
    }, 4000);
  }

  _savePosition(force) {
    if (!this.entry) return;
    if (this.entry.source !== "item") return;
    if (this.live) return;
    const now = Date.now();
    if (!force && now - this.lastPosSave < 15000) return;
    this.lastPosSave = now;
    const pos = this.currentTime || 0;
    if (pos > 3) api.position(this.entry.id, pos);
  }

  _error(msg) {
    if (this.onError) this.onError(msg);
    if (this.failStreak++ < 2) setTimeout(() => this.next(true), 1200);
  }

  _onMediaError(el) {
    const err = el.error;
    let msg = "Playback failed";
    if (err) {
      if (err.code === 1) msg = "Playback aborted";
      else if (err.code === 2) msg = "Network error while loading media";
      else if (err.code === 3) msg = "Decoding error";
      else if (err.code === 4) msg = "Unsupported media format";
    }
    this.playing = false;
    this.loading = false;
    this.emit();
    if (this.onError) this.onError(msg);
    if (this.failStreak++ < 2) setTimeout(() => this.next(true), 1000);
  }

  _setMediaSession(plan, entry) {
    if (!("mediaSession" in navigator)) return;
    const art = plan.art ? [{ src: plan.art, sizes: "512x512" }] : [];
    try {
      navigator.mediaSession.metadata = new MediaMetadata({
        title: plan.title || entry.title || "",
        artist: plan.artist || entry.artist || "",
        album: plan.album || entry.album || "",
        artwork: art,
      });
    } catch {}
    this._setMediaSessionState();
  }

  _setMediaSessionState() {
    if (!("mediaSession" in navigator)) return;
    try { navigator.mediaSession.playbackState = this.playing ? "playing" : "paused"; } catch {}
  }

  _setMediaSessionHandlers() {
    if (!("mediaSession" in navigator)) return;
    try {
      navigator.mediaSession.setActionHandler("play", () => this.play());
      navigator.mediaSession.setActionHandler("pause", () => this.pause());
      navigator.mediaSession.setActionHandler("previoustrack", () => this.prev());
      navigator.mediaSession.setActionHandler("nexttrack", () => this.next(false));
      navigator.mediaSession.setActionHandler("seekbackward", () => this.seekRelative(-10));
      navigator.mediaSession.setActionHandler("seekforward", () => this.seekRelative(10));
    } catch {}
  }
}

export const player = new Player();




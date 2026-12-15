#!/usr/bin/env python3
"""Lumina built-in slideshow BGM generator.

Synthesises six original Chinese-instrument mood pieces (guzheng, guqin, pipa,
dizi, xiao, erhu, suona and percussion) entirely from code with numpy, then
encodes them to Ogg Vorbis with ffmpeg. No samples or third-party recordings
are used.

Usage:
    python scripts/musicgen.py [--only serene,brisk] [--ffmpeg PATH]
Outputs assets/bgm/<id>.ogg
"""
import argparse
import os
import subprocess
import sys
import tempfile
import wave

import numpy as np

SR = 44100
TWO_PI = 2.0 * np.pi


def midi_freq(m):
    return 440.0 * (2.0 ** ((m - 69) / 12.0))


SCALES = {
    "D": [62, 64, 66, 69, 71],   # D E F# A B
    "G": [67, 69, 71, 74, 76],   # G A B D E
    "C": [60, 62, 64, 67, 69],   # C D E G A
    "Ayu": [57, 60, 62, 64, 67], # A C D E G
    "Dyu": [62, 65, 67, 69, 72], # D F G A C
}


def deg(scale, idx, octave=0):
    arr = SCALES[scale]
    return arr[idx % 5] + 12 * (octave + idx // 5)


def smoothstep(t):
    t = np.clip(t, 0.0, 1.0)
    return t * t * (3.0 - 2.0 * t)


def make_noise_bed(n, rng, lo=350.0, hi=5200.0):
    x = rng.standard_normal(n)
    X = np.fft.rfft(x)
    f = np.fft.rfftfreq(n, 1.0 / SR)
    hi_shape = 1.0 / (1.0 + (f / hi) ** 4)
    lo_shape = 1.0 / (1.0 + (lo / np.maximum(f, 1.0)) ** 4)
    y = np.fft.irfft(X * hi_shape * lo_shape, n)
    rms = np.sqrt(np.mean(y * y)) + 1e-9
    return (y / rms * 0.18).astype(np.float32)


def noise_slice(noise_bed, rng, n):
    if noise_bed is None or len(noise_bed) <= n:
        return np.zeros(n)
    start = int(rng.integers(0, len(noise_bed) - n))
    return noise_bed[start:start + n].astype(np.float64)


def fade_edges(out, attack=0.004, release=0.06):
    n = len(out)
    a = min(n, max(1, int(attack * SR)))
    r = min(n, max(1, int(release * SR)))
    out[:a] *= smoothstep(np.linspace(0, 1, a))
    out[-r:] *= smoothstep(np.linspace(1, 0, r))
    return out


# ---------------------------------------------------------------- instruments

def pluck(f, dur, rng, noise_bed=None, bright=1.2, sustain=2.6, bend_from=0.0,
          bend_time=0.12, vib=0.0, attack=0.0025, lowpass=0.0):
    """Additive plucked string (guzheng / pipa / guqin)."""
    n = int(dur * SR)
    if n < 32:
        return np.zeros(max(n, 1))
    t = np.arange(n) / SR
    ratio = np.ones(n)
    if bend_from:
        ratio += bend_from * np.exp(-t / bend_time)
    if vib:
        vr = 0.003 if f < 500 else 0.0024
        ratio += vib * np.sin(TWO_PI * 5.3 * t) * np.clip((t - 0.10) * 4.0, 0, 1)
    phase = TWO_PI * np.cumsum(f * ratio) / SR
    out = np.zeros(n)
    h_max = min(26, max(1, int((0.43 * SR) / f)))
    norm = 0.0
    for k in range(1, h_max + 1):
        a = 1.0 / (k ** (1.28 / bright))
        if a < 0.008 and k > 2:
            break
        tau = sustain / (1.0 + 0.62 * (k - 1))
        if k == 1:
            tau = sustain * 1.25
        decay = np.exp(-t / tau)
        out += a * decay * np.sin(k * phase * (1.0 + 0.00032 * k * k))
        norm += a
    out /= max(norm, 1e-6)
    if noise_bed is not None:
        m = min(n, int(0.035 * SR))
        nz = noise_slice(noise_bed, rng, m) * np.exp(-np.arange(m) / SR * 85.0)
        out[:m] += nz * 0.35
    env = 1.0 - np.exp(-t / max(attack, 1e-4))
    out *= env
    if lowpass > 0:
        # gentle one-pole smoothing in the frequency domain on short buffers is
        # costly; approximate with a moving average window.
        w = max(1, int(lowpass))
        if w > 1:
            kernel = np.ones(w) / w
            out = np.convolve(out, kernel, mode="same")
    return fade_edges(out, attack=0.002, release=0.05)


def wind(f, dur, rng, kind="dizi", noise_bed=None, amp_vib=0.05, vib_rate=5.4,
         vib_depth=0.006, attack=0.055, release=0.12, breath=0.05, bend_from=0.0,
         bend_time=0.08, trem=0.0, swell=0.0):
    """Bamboo flute (dizi) or xiao."""
    n = int(dur * SR)
    if n < 32:
        return np.zeros(max(n, 1))
    t = np.arange(n) / SR
    ratio = np.ones(n)
    if bend_from:
        ratio += bend_from * np.exp(-t / bend_time)
    vramp = np.clip((t - 0.14) / 0.28, 0, 1)
    ratio += vib_depth * vramp * np.sin(TWO_PI * vib_rate * t)
    phase = TWO_PI * np.cumsum(f * ratio) / SR
    if kind == "dizi":
        harms = [(1, 1.0), (2, 0.34), (3, 0.2), (4, 0.12), (5, 0.075), (6, 0.045), (7, 0.028), (8, 0.016), (9, 0.01)]
    else:
        harms = [(1, 1.0), (2, 0.22), (3, 0.11), (4, 0.06), (5, 0.032), (6, 0.018)]
    out = np.zeros(n)
    norm = 0.0
    for k, a in harms:
        fk = f * k
        if fk > 0.45 * SR:
            break
        out += a * np.sin(k * phase)
        norm += a
    out /= max(norm, 1e-6)
    env = smoothstep(t / max(attack, 1e-3))
    rel = smoothstep((dur - t) / max(release, 1e-3))
    env *= rel
    env *= 1.0 + amp_vib * vramp * np.sin(TWO_PI * (vib_rate + 0.35) * t)
    if swell:
        env *= 1.0 + swell * np.sin(np.pi * np.clip(t / dur, 0, 1))
    if trem:
        env *= 0.68 + 0.32 * np.sin(TWO_PI * 12.5 * t) ** 2
    out *= env
    if noise_bed is not None and breath > 0:
        nz = noise_slice(noise_bed, rng, n)
        out += nz * env * breath
        m = min(n, int(0.05 * SR))
        out[:m] += nz[:m] * np.exp(-np.arange(m) / SR * 60.0) * breath * 1.6
    return fade_edges(out, attack=0.003, release=0.06)


def erhu(f, dur, rng, noise_bed=None, slide_from=None, slide_time=0.11,
         vib_rate=5.8, vib_depth=0.013, attack=0.11, release=0.16, trem=0.0,
         bright=1.0, swell=0.0, bend_from=0.0):
    """Bowed erhu: saw-like harmonics with body formants and expressive vibrato."""
    n = int(dur * SR)
    if n < 32:
        return np.zeros(max(n, 1))
    t = np.arange(n) / SR
    ratio = np.ones(n)
    if bend_from:
        ratio += bend_from * np.exp(-t / 0.09)
    if slide_from:
        u = smoothstep(t / max(slide_time, 1e-3))
        ratio = (slide_from / f) * (1.0 - u) + u
    vibramp = np.clip((t - 0.16) / 0.24, 0, 1)
    ratio += vib_depth * vibramp * np.sin(TWO_PI * vib_rate * t)
    phase = TWO_PI * np.cumsum(f * ratio) / SR
    out = np.zeros(n)
    norm = 0.0
    h_max = min(18, max(1, int((0.42 * SR) / f)))
    for k in range(1, h_max + 1):
        fk = f * k
        a = 1.0 / (k ** (1.05 / bright))
        formant = 0.45 + 1.15 * np.exp(-((fk - 700.0) / 380.0) ** 2) \
                  + 0.95 * np.exp(-((fk - 1520.0) / 560.0) ** 2) \
                  + 0.35 * np.exp(-((fk - 2900.0) / 900.0) ** 2)
        a *= formant
        if a < 0.006 and k > 4:
            break
        out += a * np.sin(k * phase)
        norm += a
    out /= max(norm, 1e-6)
    env = smoothstep(t / max(attack, 1e-3)) * smoothstep((dur - t) / max(release, 1e-3))
    if swell:
        env *= 1.0 + swell * np.sin(np.pi * np.clip(t / dur, 0, 1))
    if trem:
        env *= 0.58 + 0.42 * (0.5 + 0.5 * np.sin(TWO_PI * 12.2 * t))
    out *= env
    if noise_bed is not None:
        nz = noise_slice(noise_bed, rng, n)
        out += nz * env * 0.018
    return fade_edges(out, attack=0.003, release=0.06)


def suona(f, dur, rng, noise_bed=None, vib_depth=0.0085, vib_rate=6.2,
          attack=0.03, release=0.085, bend_from=0.0, swell=0.0):
    """Bright double-reed suona with nasal formants."""
    n = int(dur * SR)
    if n < 32:
        return np.zeros(max(n, 1))
    t = np.arange(n) / SR
    ratio = np.ones(n)
    if bend_from:
        ratio += bend_from * np.exp(-t / 0.055)
    vramp = np.clip((t - 0.09) / 0.16, 0, 1)
    ratio += vib_depth * vramp * np.sin(TWO_PI * vib_rate * t)
    phase = TWO_PI * np.cumsum(f * ratio) / SR
    out = np.zeros(n)
    norm = 0.0
    h_max = min(26, max(1, int((0.43 * SR) / f)))
    for k in range(1, h_max + 1):
        fk = f * k
        a = 1.0 / (k ** 0.82)
        formant = 0.32 + 1.45 * np.exp(-((fk - 1150.0) / 520.0) ** 2) \
                  + 1.05 * np.exp(-((fk - 2450.0) / 850.0) ** 2) \
                  + 0.55 * np.exp(-((fk - 4100.0) / 1200.0) ** 2)
        a *= formant
        if a < 0.008 and k > 4:
            break
        out += a * np.sin(k * phase)
        norm += a
    out /= max(norm, 1e-6)
    env = smoothstep(t / max(attack, 1e-3)) * smoothstep((dur - t) / max(release, 1e-3))
    if swell:
        env *= 1.0 + swell * np.sin(np.pi * np.clip(t / dur, 0, 1))
    out *= env
    if noise_bed is not None:
        nz = noise_slice(noise_bed, rng, n)
        out += nz * env * 0.03
    return fade_edges(out, attack=0.002, release=0.04)


def drum(rng, dur=0.9, f0=115.0, f1=54.0, decay=11.0, tone=0.85, noise=0.22):
    n = int(dur * SR)
    t = np.arange(n) / SR
    f = f1 + (f0 - f1) * np.exp(-t * 18.0)
    phase = TWO_PI * np.cumsum(f) / SR
    body = np.sin(phase) * np.exp(-t * decay) * tone
    body += 0.35 * np.sin(phase * 1.58) * np.exp(-t * decay * 1.7)
    rng_n = rng.standard_normal(n)
    thump = rng_n * np.exp(-t * 65.0) * noise
    out = body + thump
    if decay > 18:
        out += rng_n * np.exp(-t * 22.0) * noise * 0.5
    return fade_edges(out, attack=0.002, release=0.05)


def gong(rng, dur=3.4, base=128.0, bright=0.85, amp=1.0):
    n = int(dur * SR)
    t = np.arange(n) / SR
    ratios = [1.0, 1.48, 2.07, 2.56, 3.12, 3.74, 4.39, 5.11, 6.18, 7.4]
    amps = [1.0, 0.72, 0.58, 0.46, 0.36, 0.28, 0.2, 0.14, 0.1, 0.06]
    out = np.zeros(n)
    for i, (r, a) in enumerate(zip(ratios, amps)):
        f = base * r
        if f > 0.44 * SR:
            break
        amp_i = a * (bright ** (i * 0.25))
        d1 = 0.9 + 0.28 * i
        det = 0.0014 * (i + 1)
        out += amp_i * (np.sin(TWO_PI * f * (1 - det) * t) + np.sin(TWO_PI * f * (1 + det) * t)) * 0.5 * np.exp(-t * d1)
    attack = 1.0 - np.exp(-t / 0.012)
    out *= attack
    nz = rng.standard_normal(n) * np.exp(-t * 7.5) * 0.07
    out = out + nz
    return fade_edges(out * amp, attack=0.002, release=0.12)


def woodblock(rng, f=980.0, dur=0.16, decay=55.0):
    n = int(dur * SR)
    t = np.arange(n) / SR
    out = np.sin(TWO_PI * f * t) * np.exp(-t * decay)
    out += 0.45 * np.sin(TWO_PI * f * 2.37 * t) * np.exp(-t * decay * 1.5)
    out += rng.standard_normal(n) * np.exp(-t * 180.0) * 0.22
    return fade_edges(out, attack=0.0015, release=0.03)


def bell(rng, f=1650.0, dur=2.2, decay=2.4):
    n = int(dur * SR)
    t = np.arange(n) / SR
    ratios = [1.0, 2.01, 2.78, 4.12, 5.43, 6.8]
    amps = [1.0, 0.55, 0.4, 0.28, 0.18, 0.1]
    out = np.zeros(n)
    for r, a in zip(ratios, amps):
        if f * r > 0.44 * SR:
            break
        out += a * np.sin(TWO_PI * f * r * t) * np.exp(-t * decay * (0.8 + 0.25 * r))
    return fade_edges(out * (1 - np.exp(-t / 0.002)), attack=0.001, release=0.25)


def cymbal(rng, dur=1.4, decay=6.5, bright=1.0, dur_noise=0.8):
    n = int(dur * SR)
    t = np.arange(n) / SR
    rng_n = rng.standard_normal(n)
    X = np.fft.rfft(rng_n)
    f = np.fft.rfftfreq(n, 1.0 / SR)
    shape = 1.0 / (1.0 + (900.0 / np.maximum(f, 1.0)) ** 3) / (1.0 + (f / 9000.0) ** 4)
    nz = np.fft.irfft(X * shape, n)
    nz /= np.sqrt(np.mean(nz * nz)) + 1e-9
    out = nz * np.exp(-t * decay) * dur_noise
    for i in range(8):
        fq = 1800.0 + i * 430.0 * bright
        if fq > 0.44 * SR:
            break
        out += 0.12 * np.sin(TWO_PI * fq * t + i) * np.exp(-t * (decay * 0.9 + i * 0.6))
    return fade_edges(out, attack=0.002, release=0.08)


# ---------------------------------------------------------------------- mixing

class Mix:
    def __init__(self, seconds):
        n = int(seconds * SR)
        self.n = n
        self.L = np.zeros(n, dtype=np.float64)
        self.R = np.zeros(n, dtype=np.float64)

    def add(self, sig, t, pan=0.0, gain=1.0):
        if sig is None or len(sig) == 0:
            return
        i = int(round(t * SR))
        if i >= self.n:
            return
        if i < 0:
            sig = sig[-i:]
            i = 0
        j = min(self.n, i + len(sig))
        if j <= i:
            return
        theta = (pan + 1.0) * np.pi / 4.0
        gl = np.cos(theta) * gain * 1.41421356
        gr = np.sin(theta) * gain * 1.41421356
        self.L[i:j] += sig[: j - i] * gl
        self.R[i:j] += sig[: j - i] * gr

    def mix(self):
        return np.stack([self.L, self.R], axis=1)


def make_ir(rt60, rng, pre=0.018, bright=4200.0):
    length = int((rt60 * 1.15 + pre) * SR)
    n = length
    t = np.arange(n) / SR
    ir = rng.standard_normal(n) * np.exp(-t * (6.9 / rt60))
    # frequency shaping: roll off highs for a natural hall / courtyard tail
    X = np.fft.rfft(ir)
    f = np.fft.rfftfreq(n, 1.0 / SR)
    X *= 1.0 / (1.0 + (f / bright) ** 1.5)
    X *= 1.0 / (1.0 + (180.0 / np.maximum(f, 1.0)) ** 2)
    ir = np.fft.irfft(X, n)
    ir /= np.sqrt(np.sum(ir * ir)) + 1e-9
    pre_n = int(pre * SR)
    out = np.zeros(n + pre_n)
    out[pre_n:] = ir
    # a few early reflections
    for delay, g in [(0.011, 0.18), (0.021, 0.13), (0.034, 0.1), (0.052, 0.07)]:
        idx = int((delay + pre) * SR)
        if idx < len(out):
            out[idx] += g
    return out


def fft_convolve(x, h, out_len):
    n = len(x) + len(h) - 1
    nfft = 1 << (n - 1).bit_length()
    X = np.fft.rfft(x, nfft)
    H = np.fft.rfft(h, nfft)
    y = np.fft.irfft(X * H, nfft)
    y = y[:out_len]
    if len(y) < out_len:
        y = np.pad(y, (0, out_len - len(y)))
    return y


def apply_reverb(buf, rt60=2.2, wet=0.36, seed=7, bright=4200.0):
    rng = np.random.default_rng(seed)
    irL = make_ir(rt60, rng, bright=bright)
    irR = make_ir(rt60, rng, bright=bright)
    wet_scale = np.sqrt(np.mean(buf[:, 0] ** 2)) + np.sqrt(np.mean(buf[:, 1] ** 2)) + 1e-9
    wl = fft_convolve(buf[:, 0], irL, len(buf))
    wr = fft_convolve(buf[:, 1], irR, len(buf))
    # normalise wet RMS roughly to dry level
    rms_w = np.sqrt(np.mean(wl * wl + wr * wr) / 2.0) + 1e-9
    rms_d = np.sqrt(np.mean(buf[:, 0] ** 2 + buf[:, 1] ** 2) / 2.0) + 1e-9
    wl *= rms_d / rms_w
    wr *= rms_d / rms_w
    out = np.empty_like(buf)
    out[:, 0] = buf[:, 0] * (1 - wet * 0.35) + wl * wet
    out[:, 1] = buf[:, 1] * (1 - wet * 0.35) + wr * wet
    return out


def master(x, peak=0.86, rms_db=-17.0, fade_in=0.4, fade_out=2.2):
    x = x - np.mean(x, axis=0, keepdims=True)
    rms = np.sqrt(np.mean(x * x)) + 1e-9
    x = x * ((10.0 ** (rms_db / 20.0)) / rms)
    # Soft limiter: transparent for normal levels, tames occasional peaks.
    x = peak * np.tanh(x / peak)
    n = len(x)
    a = min(n, int(fade_in * SR))
    r = min(n, int(fade_out * SR))
    if a > 0:
        x[:a] *= smoothstep(np.linspace(0, 1, a))[:, None]
    if r > 0:
        x[-r:] *= smoothstep(np.linspace(1, 0, r))[:, None]
    return x


def write_ogg(x, out_path, ffmpeg, quality=4):
    tmp_wav = out_path + ".tmp.wav"
    pcm = np.clip(x, -1.0, 1.0)
    pcm16 = (pcm * 32767.0).astype("<i2")
    with wave.open(tmp_wav, "wb") as w:
        w.setnchannels(2)
        w.setsampwidth(2)
        w.setframerate(SR)
        w.writeframes(pcm16.tobytes())
    cmd = [ffmpeg, "-y", "-hide_banner", "-loglevel", "error", "-i", tmp_wav,
           "-codec:a", "libvorbis", "-q:a", str(quality), "-ar", str(SR), "-ac", "2", out_path]
    subprocess.run(cmd, check=True)
    os.remove(tmp_wav)
    rms_db = 20 * np.log10(np.sqrt(np.mean(pcm * pcm)) + 1e-9)
    print(f"  wrote {out_path}  {len(x) / SR:.1f}s  peak={np.max(np.abs(pcm)):.2f}  rms={rms_db:.1f} dBFS")


# ---------------------------------------------------------------- compositions

def compose_serene(ffmpeg):
    """恬静 · 松风入弦 — guzheng + xiao, D gong pentatonic, 66 BPM."""
    bpm = 66.0
    spb = 60.0 / bpm
    beats = 80
    total = beats * spb + 4.2
    rng = np.random.default_rng(101)
    noise = make_noise_bed(int(total * SR), rng)
    mix = Mix(total)

    def gz(idx, octv, vel=1.0):
        f = midi_freq(deg("D", idx, octv))
        dur = min(4.2, max(2.4, 3.4 - (f - 200) / 900))
        return pluck(f, dur, rng, noise, bright=1.22, sustain=2.9, vib=0.0022)

    # Guzheng accompaniment: rolling pentatonic arpeggios.
    roots = [-5, -5, -2, -2, -1, -1, -2, -5, -5, -5, -2, -2, -1, -1, -2, -5, -5, -2, -5, -5]
    offsets = [0, 2, 4, 3, 5, 4, 2, 3]
    times = [0.0, 0.62, 1.12, 1.62, 2.12, 2.62, 3.12, 3.62]
    velbase = [1.0, 0.62, 0.52, 0.46, 0.52, 0.44, 0.48, 0.4]
    for bar in range(beats // 4):
        base = bar * 4
        root = roots[bar % len(roots)]
        for i, (off, tm, v) in enumerate(zip(offsets, times, velbase)):
            # leave a little air in the B section melody
            vel = v * (0.82 if bar >= 10 else 1.0) * (0.9 + 0.1 * rng.random())
            mix.add(gz(root + off, 0, vel), (base + tm) * spb, pan=-0.26 + 0.05 * (i % 2), gain=0.5 * vel)

    # Occasional upward glissando.
    for gb in (38.2, 63.2, 78.2):
        for j in range(7):
            f = midi_freq(deg("D", [0, 1, 3, 2, 4, 5, 4][j], 0))
            mix.add(pluck(f, 2.2, rng, noise, bright=1.15, sustain=1.9, vib=0.001),
                    (gb + j * 0.075) * spb, pan=-0.3 + 0.04 * j, gain=0.28 - j * 0.015)

    # Xiao melody.
    xiao_events = [
        # A phrase
        (8, 5, 1.5), (9.5, 6, 0.5), (10, 7, 2.0), (12, 6, 1.0), (13, 5, 2.0), (15, 3, 1.0),
        (16, 4, 1.5), (17.5, 5, 0.5), (18, 3, 2.0), (20, 2, 1.0), (21, 0, 2.0), (23, 0, 1.0),
        (24, 5, 2.0), (26, 7, 1.0), (27, 8, 1.0), (28, 6, 2.0), (30, 5, 1.0),
        (31, 4, 1.0), (32, 3, 2.0), (34, 2, 1.0), (35, 0, 3.0),
        # B phrase
        (40, 7, 1.5), (41.5, 8, 0.5), (42, 9, 2.0), (44, 8, 1.0), (45, 7, 1.0), (46, 6, 2.0),
        (48, 5, 1.0), (49, 6, 1.0), (50, 7, 1.5), (51.5, 6, 0.5), (52, 5, 2.0), (54, 3, 2.0),
        (56, 4, 1.0), (57, 5, 1.0), (58, 6, 2.0), (60, 7, 1.0), (61, 8, 1.0), (62, 7, 1.0), (63, 5, 1.0),
        # A' phrase
        (64, 5, 2.0), (66, 6, 1.0), (67, 7, 1.0), (68, 8, 2.0), (70, 7, 1.0), (71, 6, 1.0),
        (72, 5, 2.0), (74, 3, 1.5), (75.5, 2, 0.5), (76, 0, 3.6),
    ]
    for b, idx, d in xiao_events:
        f = midi_freq(deg("D", idx, -1))
        dur = max(0.75, d * spb * 0.96)
        vel = 0.42 + 0.06 * math_sin_vel(b)
        sig = wind(f, dur, rng, "xiao", noise, amp_vib=0.055, vib_rate=4.9, vib_depth=0.0065,
                   attack=0.11, release=0.2, breath=0.075)
        mix.add(sig, b * spb, pan=0.2, gain=0.78 * vel / 0.42)

    out = apply_reverb(mix.mix(), rt60=2.6, wet=0.42, seed=11, bright=3600.0)
    out = master(out, peak=0.82, rms_db=-18.2, fade_in=0.5, fade_out=2.4)
    write_ogg(out, "assets/bgm/serene.ogg", ffmpeg)


def math_sin_vel(b):
    return np.sin(b * 0.7) * 0.5 + 0.5


def compose_leisure(ffmpeg):
    """安逸 · 云水闲居 — guqin + soft dizi, G gong pentatonic, 58 BPM."""
    bpm = 58.0
    spb = 60.0 / bpm
    beats = 72
    total = beats * spb + 4.5
    rng = np.random.default_rng(202)
    noise = make_noise_bed(int(total * SR), rng)
    mix = Mix(total)

    def qin(idx, octv, vel=1.0, bend=0.0, glide=None):
        f = midi_freq(deg("G", idx, octv))
        dur = min(6.0, max(3.4, 4.8 - (f - 150) / 700))
        return pluck(f, dur, rng, noise, bright=0.62, sustain=3.8, bend_from=bend, vib=0.0032,
                     attack=0.012, lowpass=5)

    guqin_events = [
        (0, 0, 3.0, -1), (3, 1, 1.0, -1), (4, 3, 2.0, -1), (6, 2, 1.0, -1), (7, 0, 1.0, -1),
        (8, 0, 2.0, -1), (10, 2, 1.0, -1), (11, 3, 1.0, -1), (12, 4, 2.0, -1), (14, 3, 1.0, -1),
        (15, 2, 1.0, -1), (16, 0, 2.0, -1), (18, 1, 1.0, -1), (19, 2, 1.0, -1), (20, 3, 2.0, -1),
        (22, 2, 1.0, -1), (23, 0, 1.0, -1),
        (24, 0, 2.0, 0), (26, 4, 1.0, -1), (27, 3, 1.0, -1), (28, 2, 2.0, -1), (30, 3, 1.0, -1),
        (31, 4, 1.0, -1), (32, 0, 2.0, 0), (34, 1, 1.0, 0), (35, 0, 1.0, 0), (36, 3, 2.0, -1),
        (38, 2, 1.0, -1), (39, 0, 1.0, -1),
        (40, 0, 2.0, -1), (42, 2, 1.0, -1), (43, 3, 1.0, -1), (44, 0, 2.0, 0), (46, 4, 1.0, -1),
        (47, 3, 2.0, -1), (49, 2, 1.0, -1), (50, 0, 2.0, -1), (52, 1, 1.0, -1), (53, 2, 1.0, -1),
        (54, 3, 2.0, -1), (56, 0, 3.0, -1),
        (60, 0, 2.0, 0), (62, 4, 1.0, -1), (63, 3, 1.0, -1), (64, 2, 2.0, -1), (66, 0, 2.0, -1),
        (68, 1, 1.0, -1), (69, 0, 3.0, -1), (72, 0, 3.5, -2),
    ]
    for b, idx, d, octv in guqin_events:
        f = midi_freq(deg("G", idx, octv))
        bend = -0.025 if (idx in (1, 3) and rng.random() < 0.35) else 0.0
        dur = min(5.8, max(2.8, d * spb + 2.4))
        vel = 0.86 + 0.14 * rng.random()
        sig = qin(idx, octv, vel, bend=bend)
        mix.add(sig, b * spb, pan=-0.12 + 0.04 * (b % 3 - 1), gain=0.72 * vel)

    # Guqin harmonics (泛音) like distant chimes.
    for b, idx, octv in [(12, 5, 0), (28, 6, 0), (44, 7, 0), (60, 6, 0), (66, 5, 0)]:
        f = midi_freq(deg("G", idx, octv))
        sig = pluck(f, 3.2, rng, noise, bright=0.42, sustain=2.8, vib=0.0015, attack=0.006, lowpass=3)
        mix.add(sig, b * spb, pan=0.26, gain=0.2)

    # Soft dizi phrases floating above (low register, gentle).
    dizi_events = [
        (16, 5, 3.0), (19, 6, 1.0), (20, 7, 2.0), (22, 8, 2.0), (24, 7, 1.0), (25, 6, 1.0), (26, 5, 2.0), (28, 3, 2.0),
        (30, 4, 1.0), (31, 5, 1.0), (32, 6, 2.0), (34, 7, 2.0), (36, 5, 3.0),
        (52, 5, 2.0), (54, 6, 1.0), (55, 7, 1.0), (56, 8, 2.0), (58, 7, 2.0), (60, 6, 1.0), (61, 5, 3.0),
    ]
    for b, idx, d in dizi_events:
        f = midi_freq(deg("G", idx, -1))
        dur = max(0.9, d * spb * 0.97)
        sig = wind(f, dur, rng, "dizi", noise, amp_vib=0.035, vib_rate=4.8, vib_depth=0.005,
                   attack=0.12, release=0.22, breath=0.045)
        mix.add(sig, b * spb, pan=0.22, gain=0.42)

    # Very sparse woodblock / water-drop ticks.
    for b in [0, 6, 12, 18, 24, 30, 36, 42, 48, 54, 60, 66]:
        if rng.random() < 0.65:
            mix.add(woodblock(rng, f=760 + 90 * rng.random(), decay=60.0), b * spb + 0.5, pan=0.3, gain=0.08)

    out = apply_reverb(mix.mix(), rt60=2.9, wet=0.46, seed=22, bright=3200.0)
    out = master(out, peak=0.8, rms_db=-18.8, fade_in=0.6, fade_out=2.8)
    write_ogg(out, "assets/bgm/leisure.ogg", ffmpeg)


def compose_brisk(ffmpeg):
    """轻快 · 春溪跳珠 — pipa + dizi + woodblock, D gong pentatonic, 104 BPM."""
    bpm = 104.0
    spb = 60.0 / bpm
    beats = 128
    total = beats * spb + 3.2
    rng = np.random.default_rng(303)
    noise = make_noise_bed(int(total * SR), rng)
    mix = Mix(total)

    def pipa(idx, octv, vel=1.0, ring=1.2):
        f = midi_freq(deg("D", idx, octv))
        return pluck(f, ring, rng, noise, bright=1.8, sustain=0.95, vib=0.0012)

    def dizi(idx, octv, vel=1.0, dur=0.5):
        f = midi_freq(deg("D", idx, octv))
        return wind(f, dur, rng, "dizi", noise, amp_vib=0.045, vib_depth=0.0055, attack=0.035,
                    release=0.07, breath=0.045)

    # Intro: 4 bars rhythm + pipa ostinato + woodblock.
    for bar in range(4):
        base = bar * 4
        for off, idx, octv, v in [(0, 0, -1, 1.0), (1, 3, -1, 0.6), (2, 0, -1, 0.8), (2.5, 2, -1, 0.55),
                                  (3, 3, -1, 0.7), (3.5, 4, -1, 0.6)]:
            mix.add(pipa(idx, octv, v, ring=0.85), (base + off) * spb, pan=-0.18, gain=0.5 * v)
        if bar == 3:
            for j in range(8):
                mix.add(pipa((j % 5), -1, 0.5 + j * 0.06, ring=0.6), (base + 2 + j * 0.25) * spb, pan=-0.18, gain=0.36)
        for tb in [0.0, 1.0, 2.0, 2.5, 3.0, 3.5]:
            mix.add(woodblock(rng, f=1080 + 60 * rng.random(), decay=55.0),
                    (base + tb) * spb, pan=0.3 if tb != 0 else 0.1, gain=0.16)

    # Guzheng accompaniment throughout.
    roots = [0, 3, 4, 0, 1, 3, 4, 0]
    pat = [0, 2, 4, 3, 5, 4, 2, 4]
    for bar in range(4, beats // 4 - 2):
        base = bar * 4
        root = roots[(bar - 4) % len(roots)] - 5
        for j, off in enumerate(pat):
            tm = j * 0.5
            vel = 0.66 if j % 2 == 0 else 0.48
            f = midi_freq(deg("D", root + off, 0))
            mix.add(pluck(f, 1.5, rng, noise, bright=1.35, sustain=1.25, vib=0.001),
                    (base + tm) * spb, pan=-0.32 + 0.05 * (j % 2), gain=0.34 * vel)
        if bar % 2 == 0:
            mix.add(pluck(midi_freq(deg("D", root, 0)), 2.4, rng, noise, bright=1.01, sustain=2.0),
                    base * spb, pan=-0.1, gain=0.26)

    # Pipa melody A (beats 16..48).
    phrase_a = [
        (0, 5, .5), (0.5, 6, .5), (1, 7, 1.0), (2, 6, .5), (2.5, 5, .5), (3, 3, 1.0),
        (4, 4, .5), (4.5, 5, .5), (5, 6, .5), (5.5, 7, .5), (6, 6, 1.0), (7, 5, 1.0),
        (8, 7, .5), (8.5, 8, .5), (9, 9, 1.0), (10, 8, .5), (10.5, 7, .5), (11, 6, 1.0),
        (12, 5, .5), (12.5, 6, .5), (13, 5, .5), (13.5, 3, .5), (14, 2, 1.0), (15, 0, 1.0),
    ]
    phrase_a2 = [
        (0, 5, .5), (0.5, 7, .5), (1, 8, .5), (1.5, 7, .5), (2, 6, .5), (2.5, 5, .5), (3, 4, 1.0),
        (4, 5, .5), (4.5, 6, .5), (5, 7, 1.0), (6, 8, .5), (6.5, 7, .5), (7, 5, 1.0),
        (8, 6, .5), (8.5, 7, .5), (9, 8, .5), (9.5, 9, .5), (10, 8, .5), (10.5, 7, .5), (11, 6, 1.0),
        (12, 7, .5), (12.5, 6, .5), (13, 5, .5), (13.5, 3, .5), (14, 5, 1.0), (15, 0, 1.0),
    ]
    for base, phrase in [(16, phrase_a), (32, phrase_a2)]:
        for off, idx, d in phrase:
            v = 0.78 if d <= 0.5 else 0.9
            f = midi_freq(deg("D", idx, -1))
            mix.add(pluck(f, max(0.75, d * spb + 0.55), rng, noise, bright=1.85, sustain=0.9, vib=0.001),
                    (base + off) * spb, pan=-0.14, gain=0.58 * v)

    # Dizi melody B (beats 48..80), call and response.
    phrase_b = [
        (0, 5, 1.0), (1, 6, .5), (1.5, 7, .5), (2, 8, 1.5), (3.5, 7, .5),
        (4, 6, .5), (4.5, 5, .5), (5, 4, 1.0), (6, 5, .5), (6.5, 6, .5), (7, 5, 1.0),
        (8, 7, 1.0), (9, 8, .5), (9.5, 9, .5), (10, 8, 1.0), (11, 7, 1.0),
        (12, 6, .5), (12.5, 7, .5), (13, 6, .5), (13.5, 5, .5), (14, 3, 1.0), (15, 2, 1.0),
    ]
    phrase_b2 = [
        (0, 6, .5), (0.5, 7, .5), (1, 8, 1.0), (2, 7, .5), (2.5, 6, .5), (3, 5, 1.0),
        (4, 6, .5), (4.5, 5, .5), (5, 3, 1.0), (6, 4, 1.0), (7, 5, 1.0),
        (8, 7, .5), (8.5, 8, .5), (9, 9, 1.0), (10, 8, .5), (10.5, 7, .5), (11, 6, 1.0),
        (12, 5, .5), (12.5, 6, .5), (13, 5, 1.0), (14, 3, 1.0), (15, 0, 1.0),
    ]
    for base, phrase in [(48, phrase_b), (64, phrase_b2)]:
        for off, idx, d in phrase:
            v = 0.82 + 0.1 * (1 if off % 4 == 0 else 0)
            dur = max(0.18, d * spb * 0.92)
            sig = dizi(idx, 0, v, dur)
            mix.add(sig, (base + off) * spb, pan=0.2, gain=0.5 * v)
    # Pipa answers in gaps (breathy space dance): short repeated notes under dizi.
    for base in (48, 64):
        for off, idx, d in [(0.25, 3, .25), (0.5, 3, .25), (4.25, 2, .25), (4.5, 3, .25),
                            (8.25, 0, .25), (8.5, 2, .25), (12.25, 3, .25), (12.5, 4, .25)]:
            f = midi_freq(deg("D", idx, 0))
            mix.add(pluck(f, 0.55, rng, noise, bright=1.9, sustain=0.7),
                    (base + off) * spb, pan=-0.2, gain=0.32)

    # A' reprise with pipa + dizi doubling (beats 80..112).
    for base, phrase in [(80, phrase_a), (96, phrase_a2)]:
        for off, idx, d in phrase:
            f = midi_freq(deg("D", idx, -1))
            mix.add(pluck(f, max(0.7, d * spb + 0.5), rng, noise, bright=1.8, sustain=0.85),
                    (base + off) * spb, pan=-0.14, gain=0.5)
            sig = dizi(idx, 0, 0.8, max(0.18, d * spb * 0.86))
            mix.add(sig, (base + off) * spb, pan=0.22, gain=0.3)

    # Outro (beats 112..128): cadence and final chords.
    outro = [(0, 5, .5), (0.5, 3, .5), (1, 2, 1.0), (2, 0, 2.0),
             (4, 3, .5), (4.5, 4, .5), (5, 5, 1.0), (6, 3, 1.0), (7, 0, 1.0),
             (8, 5, .5), (8.5, 6, .5), (9, 7, .5), (9.5, 8, .5), (10, 5, 2.0)]
    for off, idx, d in outro:
        f = midi_freq(deg("D", idx, -1))
        mix.add(pluck(f, max(0.7, d * spb + 0.55), rng, noise, bright=1.75, sustain=0.9),
                (112 + off) * spb, pan=-0.12, gain=0.5)
        sig = dizi(idx, 0, 0.8, max(0.18, d * spb * 0.88))
        mix.add(sig, (112 + off) * spb, pan=0.2, gain=0.32)
    for off in [0, 1.5, 2.0, 3.0, 3.5]:
        mix.add(woodblock(rng, f=1100, decay=55.0), (112 + off) * spb, pan=0.3, gain=0.14)
    for j, off in enumerate([0, 2, 3, 5, 6, 7, 8, 9, 10]):
        mix.add(pluck(midi_freq(deg("D", [0, 2, 3, 4][j % 4], -1)), 1.8, rng, noise, bright=1.4, sustain=1.4),
                (112 + off) * spb + j * 0.01, pan=-0.25, gain=0.32)

    # Light woodblock groove through the body.
    for bar in range(4, beats // 4):
        base = bar * 4
        for tb in [0.0, 1.5, 2.0, 3.0, 3.5]:
            if bar >= 28 and tb in (0.0, 2.0):
                continue
            mix.add(woodblock(rng, f=1050 + 70 * rng.random(), decay=58.0),
                    (base + tb) * spb, pan=0.32 if tb != 0 else 0.16, gain=0.12 if tb != 0 else 0.15)
        if bar % 4 == 0:
            mix.add(drum(rng, dur=0.5, f0=135, f1=72, decay=22, tone=0.7, noise=0.12),
                    base * spb, pan=0.0, gain=0.16)

    out = apply_reverb(mix.mix(), rt60=1.9, wet=0.28, seed=33, bright=4600.0)
    out = master(out, peak=0.84, rms_db=-16.8, fade_in=0.35, fade_out=2.2)
    write_ogg(out, "assets/bgm/brisk.ogg", ffmpeg)


def compose_joyful(ffmpeg):
    """愉悦 · 花灯闹春 — dizi + guzheng + bells, C gong pentatonic, 96 BPM."""
    bpm = 96.0
    spb = 60.0 / bpm
    beats = 120
    total = beats * spb + 3.5
    rng = np.random.default_rng(404)
    noise = make_noise_bed(int(total * SR), rng)
    mix = Mix(total)

    def zheng(idx, octv, vel=1.0, ring=1.7):
        f = midi_freq(deg("C", idx, octv))
        return pluck(f, ring, rng, noise, bright=1.42, sustain=1.5, vib=0.0018)

    def flute(idx, octv, vel=1.0, dur=0.5):
        f = midi_freq(deg("C", idx, octv))
        return wind(f, dur, rng, "dizi", noise, amp_vib=0.05, vib_depth=0.0055,
                    attack=0.03, release=0.075, breath=0.04)

    # Intro: 2 bars guzheng flourish + bells.
    for j, (idx, octv) in enumerate([(0, -1), (2, -1), (4, -1), (5, -1), (4, -1), (2, -1)]):
        mix.add(zheng(idx, octv, 0.8, ring=2.2), j * 0.25 * spb, pan=-0.22, gain=0.4)
    for off, idx, octv in [(0, 5, 0), (1, 7, 0), (2, 8, 0), (3, 4, 0)]:
        mix.add(zheng(idx, octv, 1.0, ring=1.8), (4 + off) * spb, pan=-0.16, gain=0.42)
    for b in [0, 1, 2, 3, 4, 5]:
        mix.add(bell(rng, f=2100 if b % 2 == 0 else 2640, dur=1.4, decay=4.5),
                b * spb, pan=0.32 if b % 2 else -0.28, gain=0.12)

    # Guzheng rolling accompaniment for the main body.
    roots = [0, 0, 4, 4, 3, 3, 1, 0, 0, 0, 4, 4, 3, 3, 1, 0]
    pattern = [0, 2, 4, 3, 5, 4, 3, 2]
    for bar in range(2, beats // 4):
        base = bar * 4
        root = roots[(bar - 2) % len(roots)] - 5
        for j, off in enumerate(pattern):
            tm = j * 0.5
            v = 0.62 if j % 2 == 0 else 0.46
            f = midi_freq(deg("C", root + off, 0))
            mix.add(pluck(f, 1.35, rng, noise, bright=1.35, sustain=1.25),
                    (base + tm) * spb, pan=-0.3 + 0.05 * (j % 2), gain=0.34 * v)
        if bar % 2 == 0:
            mix.add(pluck(midi_freq(deg("C", root, -1)), 2.0, rng, noise, bright=1.0, sustain=1.8),
                    base * spb, pan=-0.1, gain=0.26)
        # bell accents
        if bar % 2 == 1:
            mix.add(bell(rng, f=2190, dur=1.2, decay=5.0), (base + 2.5) * spb, pan=0.28, gain=0.09)

    # Dizi melody A (beats 8..40) and A' (beats 72..104).
    phrase_a = [
        (0, 5, .5), (0.5, 6, .5), (1, 7, 1.0), (2, 8, .5), (2.5, 8, .5), (3, 7, 1.0),
        (4, 6, .5), (4.5, 7, .5), (5, 6, .5), (5.5, 5, .5), (6, 3, 1.0), (7, 4, 1.0),
        (8, 5, .5), (8.5, 7, .5), (9, 8, 1.0), (10, 9, .5), (10.5, 8, .5), (11, 7, 1.0),
        (12, 6, .5), (12.5, 5, .5), (13, 6, .5), (13.5, 7, .5), (14, 5, 2.0),
        (16, 8, .5), (16.5, 7, .5), (17, 6, 1.0), (18, 7, .5), (18.5, 8, .5), (19, 9, 1.0),
        (20, 8, .5), (20.5, 7, .5), (21, 6, .5), (21.5, 5, .5), (22, 4, 1.0), (23, 5, 1.0),
        (24, 7, .5), (24.5, 8, .5), (25, 9, 1.0), (26, 8, .5), (26.5, 7, .5), (27, 6, 1.0),
        (28, 5, .5), (28.5, 6, .5), (29, 7, .5), (29.5, 8, .5), (30, 5, 2.0),
    ]
    phrase_b = [
        (0, 7, 1.0), (1, 8, .5), (1.5, 9, .5), (2, 8, 1.0), (3, 7, 1.0),
        (4, 6, .5), (4.5, 7, .5), (5, 8, 1.0), (6, 7, .5), (6.5, 6, .5), (7, 5, 1.0),
        (8, 6, .5), (8.5, 7, .5), (9, 8, .5), (9.5, 7, .5), (10, 5, 1.0), (11, 4, 1.0),
        (12, 5, .5), (12.5, 6, .5), (13, 7, .5), (13.5, 8, .5), (14, 7, 1.0), (15, 5, 1.0),
        (16, 7, .5), (16.5, 8, .5), (17, 9, 1.0), (18, 8, .5), (18.5, 7, .5), (19, 6, 1.0),
        (20, 5, .5), (20.5, 6, .5), (21, 7, .5), (21.5, 6, .5), (22, 5, 1.0), (23, 3, 1.0),
        (24, 4, .5), (24.5, 5, .5), (25, 6, .5), (25.5, 7, .5), (26, 8, 1.0), (27, 7, 1.0),
        (28, 6, .5), (28.5, 5, .5), (29, 3, .5), (29.5, 4, .5), (30, 5, 2.0),
    ]
    for base, phrase, octv_boost in [(8, phrase_a, 0), (40, phrase_b, 0), (72, phrase_a, 0), (104, phrase_b, 0)]:
        if base == 104:
            # short final phrase only in the last 16 beats
            for off, idx, d in phrase[:32]:
                f = midi_freq(deg("C", idx, octv_boost))
                v = 0.86
                sig = wind(f, max(0.16, d * spb * 0.93), rng, "dizi", noise, amp_vib=0.05,
                           vib_depth=0.0055, attack=0.03, release=0.075, breath=0.04, swell=0.08)
                mix.add(sig, (base + off) * spb, pan=0.18, gain=0.56 * v)
            continue
        for off, idx, d in phrase:
            f = midi_freq(deg("C", idx, octv_boost))
            v = 0.84 + (0.08 if off % 4 == 0 else 0)
            sig = wind(f, max(0.16, d * spb * 0.93), rng, "dizi", noise, amp_vib=0.05,
                       vib_depth=0.0055, attack=0.03, release=0.075, breath=0.04, swell=0.08)
            mix.add(sig, (base + off) * spb, pan=0.18, gain=0.56 * v)

    # Guzheng lead in B section (beats 40..72), answering the dizi.
    zheng_lead = [
        (0, 5, .5), (0.5, 7, .5), (1, 8, 1.0), (2, 7, .5), (2.5, 5, .5), (3, 4, 1.0),
        (4, 5, .5), (4.5, 6, .5), (5, 7, .5), (5.5, 8, .5), (6, 7, 1.0), (7, 5, 1.0),
        (8, 8, .5), (8.5, 7, .5), (9, 5, 1.0), (10, 6, .5), (10.5, 7, .5), (11, 8, 1.0),
        (12, 7, .5), (12.5, 6, .5), (13, 5, .5), (13.5, 3, .5), (14, 5, 2.0),
    ]
    for rep in range(2):
        base = 40 + rep * 16
        for off, idx, d in zheng_lead:
            f = midi_freq(deg("C", idx, 0))
            v = 0.86 if d >= 1 else 0.72
            mix.add(pluck(f, max(0.95, d * spb + 0.6), rng, noise, bright=1.55, sustain=1.35, vib=0.0018),
                    (base + off) * spb, pan=-0.16, gain=0.56 * v)
            if rep == 1:
                sig = wind(f, max(0.16, d * spb * 0.88), rng, "dizi", noise, amp_vib=0.05,
                           vib_depth=0.005, attack=0.035, release=0.08, breath=0.04)
                mix.add(sig, (base + off) * spb, pan=0.2, gain=0.25)

    # Soft hand claps / woodblock light groove.
    for bar in range(2, beats // 4):
        base = bar * 4
        if bar >= 30:
            break
        for tb, g in [(0.0, 0.11), (1.5, 0.07), (2.0, 0.09), (3.5, 0.07)]:
            mix.add(woodblock(rng, f=1160, decay=62.0), (base + tb) * spb, pan=0.3, gain=g)
        if bar % 4 == 0:
            mix.add(drum(rng, dur=0.45, f0=150, f1=85, decay=24, tone=0.65, noise=0.1),
                    base * spb, pan=0.0, gain=0.14)

    out = apply_reverb(mix.mix(), rt60=1.8, wet=0.3, seed=44, bright=4600.0)
    out = master(out, peak=0.84, rms_db=-16.8, fade_in=0.35, fade_out=2.4)
    write_ogg(out, "assets/bgm/joyful.ogg", ffmpeg)


def compose_tense(ffmpeg):
    """紧张 · 夜雨惊弦 — erhu + pipa ostinato + drums, D yu pentatonic, 120 BPM."""
    bpm = 120.0
    spb = 60.0 / bpm
    beats = 144
    total = beats * spb + 3.0
    rng = np.random.default_rng(505)
    noise = make_noise_bed(int(total * SR), rng)
    mix = Mix(total)

    def pipa_low(idx, octv, vel=1.0, ring=0.5):
        f = midi_freq(deg("Dyu", idx, octv))
        return pluck(f, ring, rng, noise, bright=1.55, sustain=0.55, vib=0.0)

    # Intro (0..16): heartbeat drum, low drone, pipa ostinato.
    for bar in range(4):
        base = bar * 4
        for b in [0.0, 0.75]:
            mix.add(drum(rng, dur=0.6, f0=78, f1=46, decay=13, tone=0.9, noise=0.06),
                    (base + b) * spb, pan=0.0, gain=0.34)
    # low erhu drone (open D / A fifth)
    for i, (beat, idx) in enumerate([(0, 0), (16, 0), (48, 0), (80, 0), (112, 0)]):
        f = midi_freq(deg("Dyu", idx, -1))
        dur = 12.0 if i < 4 else 10.0
        sig = erhu(f, dur, rng, noise, attack=0.8, release=0.8, vib_depth=0.002, vib_rate=4.5)
        mix.add(sig, beat * spb, pan=-0.05, gain=0.12)

    # Pipa ostinato (sixteenths) through most of the track.
    ost_a = [0, 0, 3, 0, 0, 0, 3, 0, 0, 0, 3, 0, 2, 0, 3, 0]
    for bar in range(4, 32):
        base = bar * 4
        intensity = 0.55 if bar < 8 else (0.8 if bar < 28 else 1.0)
        for j in range(16):
            idx = ost_a[j] if bar < 8 else [0, 0, 3, 0, 4, 0, 3, 0, 0, 0, 3, 0, 4, 2, 3, 0][j]
            # busier in the middle section
            if 12 <= bar < 20:
                idx = [0, 3, 0, 3, 4, 3, 0, 3, 0, 3, 4, 3, 0, 3, 4, 2][j]
            v = intensity * (1.0 if j % 4 == 0 else (0.62 if j % 2 == 0 else 0.48))
            if idx >= 5:
                octv, ii = 0, idx - 5
            else:
                octv, ii = -1, idx
            f = midi_freq(deg("Dyu", ii, octv))
            mix.add(pluck(f, 0.42, rng, noise, bright=1.6, sustain=0.42),
                    (base + j * 0.25) * spb, pan=-0.26 + 0.04 * (j % 2), gain=0.3 * v)

    # Build drum pattern from bar 4 onward.
    for bar in range(4, 32):
        base = bar * 4
        if bar < 12:
            hits = [(0.0, 0.24), (2.5, 0.14)]
        elif bar < 28:
            hits = [(0.0, 0.3), (1.0, 0.16), (2.0, 0.24), (2.5, 0.6), (3.0, 0.14), (3.5, 0.18)]
        else:
            hits = [(0.0, 0.34), (0.5, 0.2), (1.0, 0.24), (1.5, 0.2), (2.0, 0.3), (2.5, 0.22),
                    (3.0, 0.26), (3.25, 0.16), (3.5, 0.22), (3.75, 0.18)]
        for tb, g in hits:
            mix.add(drum(rng, dur=0.7, f0=95 if g < 0.25 else 112, f1=48, decay=10.5, tone=0.92, noise=0.12),
                    (base + tb) * spb, pan=0.06 if tb not in (0.0, 2.0) else 0.0, gain=g)

    # Gongs at section starts / climax.
    for bar, g in [(0, 0.22), (4, 0.16), (12, 0.2), (20, 0.24), (28, 0.26), (32, 0.3)]:
        mix.add(gong(rng, dur=3.0, base=105, bright=0.75), bar * 4 * spb, pan=0.15, gain=g)

    # Erhu melody A (beats 16..48).
    erhu_a = [
        (0, 5, 1.5), (1.5, 4, .5), (2, 3, 1.0), (3, 2, 1.0),
        (4, 3, .5), (4.5, 2, .5), (5, 1, 1.5), (6.5, 0, .5), (7, 1, 1.0),
        (8, 5, 1.0), (9, 6, 1.0), (10, 7, 1.5), (11.5, 6, .5),
        (12, 5, 1.0), (13, 3, 1.0), (14, 4, 1.0), (15, 5, 1.0),
        (16, 7, 1.5), (17.5, 8, .5), (18, 7, 1.0), (19, 6, 1.0),
        (20, 7, .5), (20.5, 6, .5), (21, 5, 1.0), (22, 4, 1.0), (23, 3, 1.0),
        (24, 4, 1.0), (25, 2, 1.0), (26, 1, 1.0), (27, 0, 1.0),
        (28, 1, .5), (28.5, 2, .5), (29, 3, 1.0), (30, 4, 1.0), (31, 5, 1.0),
    ]
    erhu_events = [(16 + b, idx, d, 1.0) for b, idx, d in erhu_a]
    # B section (48..80): higher, more anguished, with tremolo sustained notes
    erhu_b = [
        (0, 8, 2.0), (2, 7, 1.0), (3, 6, 1.0),
        (4, 7, 2.0), (6, 5, 1.0), (7, 6, 1.0),
        (8, 8, 3.0), (11, 7, .5), (11.5, 8, .5),
        (12, 9, 2.0), (14, 8, 1.0), (15, 7, 1.0),
        (16, 6, 2.0), (18, 5, 1.0), (19, 4, 1.0),
        (20, 5, 1.5), (21.5, 6, .5), (22, 7, 1.0), (23, 5, 1.0),
        (24, 4, 2.0), (26, 5, 1.0), (27, 4, 1.0),
        (28, 3, 2.0), (30, 4, 1.0), (31, 5, 1.0),
    ]
    erhu_events += [(48 + b, idx, d, 1.08) for b, idx, d in erhu_b]
    erhu_events += [(80 + b, idx, d, 1.02) for b, idx, d in erhu_a]
    # Climax (112..132)
    erhu_c = [
        (0, 8, .5), (0.5, 8, .5), (1, 9, 1.0), (2, 8, .5), (2.5, 7, .5), (3, 6, 1.0),
        (4, 7, .5), (4.5, 8, .5), (5, 9, 1.0), (6, 8, .5), (6.5, 9, .5), (7, 8, 1.0),
        (8, 7, .5), (8.5, 6, .5), (9, 5, 1.0), (10, 6, .5), (10.5, 7, .5), (11, 8, 1.0),
        (12, 9, 1.5), (13.5, 8, .5), (14, 7, 1.0), (15, 5, 1.0),
    ]
    # tuples above are (beat, degree index, duration); dynamics are applied when scheduling.
    erhu_events += [(112 + b, idx, d, 1.16) for b, idx, d in erhu_c]
    # Outro (128..144): low descending, fading
    erhu_o = [(0, 4, 1.5), (1.5, 3, .5), (2, 2, 1.0), (3, 0, 1.0), (4, 1, 2.0), (6, 0, 4.0)]
    erhu_events += [(128 + b, idx, d, 0.85) for b, idx, d in erhu_o]

    prev_f = None
    prev_end = -1
    for b, idx, d, dyn in erhu_events:
        f = midi_freq(deg("Dyu", idx, 0))
        dur = max(0.3, d * spb)
        slide = None
        if prev_f is not None and abs(b - prev_end) < 0.05:
            slide = prev_f
        swell = 0.14 if dur > 0.8 else 0.0
        sig = erhu(f, dur + 0.05, rng, noise, slide_from=slide, attack=0.08 if d < 0.5 else 0.13,
                   vib_depth=0.016 if d >= 1.0 else 0.01, vib_rate=6.1, swell=swell, bright=1.15)
        mix.add(sig, b * spb, pan=0.12, gain=0.6 * dyn)
        prev_f = f
        prev_end = b + d
    # Climax tremolo pad under erhu.
    for b, idx, d in [(48, 8, 3.0), (56, 9, 3.0), (64, 8, 2.0), (72, 7, 2.0),
                      (112, 9, 4.0), (120, 8, 4.0)]:
        f = midi_freq(deg("Dyu", idx, 0))
        sig = erhu(f, d * spb, rng, noise, attack=0.16, release=0.2, trem=0.85, bright=1.0)
        mix.add(sig, b * spb, pan=-0.14, gain=0.22)

    # Cymbal swells at climax.
    for b, g in [(111.5, 0.14), (119.5, 0.16), (127.5, 0.18)]:
        mix.add(cymbal(rng, dur=1.6, decay=4.6, bright=0.85), b * spb, pan=0.0, gain=g)
    # Outro heartbeat, slowing and fading.
    for b, g in [(128.0, 0.22), (130.0, 0.17), (132.0, 0.13), (134.0, 0.09)]:
        mix.add(drum(rng, dur=0.8, f0=78, f1=46, decay=11, tone=0.9, noise=0.06),
                b * spb, pan=0.0, gain=g)
    mix.add(gong(rng, dur=3.4, base=105, bright=0.75), 128 * spb, pan=0.12, gain=0.2)

    out = apply_reverb(mix.mix(), rt60=2.2, wet=0.34, seed=55, bright=3800.0)
    out = master(out, peak=0.86, rms_db=-16.2, fade_in=0.35, fade_out=2.0)
    write_ogg(out, "assets/bgm/tense.ogg", ffmpeg)


def compose_festive(ffmpeg):
    """喜庆 · 金狮贺岁 — suona + gongs/drums + guzheng, G gong pentatonic, 126 BPM."""
    bpm = 126.0
    spb = 60.0 / bpm
    beats = 160
    total = beats * spb + 3.4
    rng = np.random.default_rng(606)
    noise = make_noise_bed(int(total * SR), rng)
    mix = Mix(total)

    def zheng(idx, octv, vel=1.0, ring=1.2):
        f = midi_freq(deg("G", idx, octv))
        return pluck(f, ring, rng, noise, bright=1.5, sustain=1.15, vib=0.0015)

    def suona_note(idx, octv, dur, vel=1.0, bend=0.0):
        f = midi_freq(deg("G", idx, octv))
        sig = suona(f, max(0.12, dur), rng, noise, bend_from=bend, swell=0.04)
        return sig

    # Drums / gongs / cymbals groove.
    def add_perc_bar(bar, level=1.0):
        base = bar * 4 * spb
        # big drum on downbeat, small drum syncopation
        mix.add(drum(rng, dur=1.0, f0=100, f1=48, decay=9.5, tone=0.95, noise=0.16), base, gain=0.34 * level)
        for off, g, f0, dec in [(1.0, 0.15, 145, 20), (1.5, 0.18, 145, 20), (2.0, 0.26, 100, 11),
                                (2.5, 0.14, 150, 22), (3.0, 0.2, 140, 18), (3.5, 0.2, 150, 20)]:
            mix.add(drum(rng, dur=0.55, f0=f0, f1=62, decay=dec, tone=0.8, noise=0.12),
                    base + off * spb, pan=0.12 if off != 2.0 else 0.0, gain=g * level)
        # cymbals on offbeats
        for off, g in [(0.5, 0.12), (1.5, 0.1), (2.5, 0.12), (3.5, 0.1)]:
            mix.add(cymbal(rng, dur=0.7, decay=12.0, bright=1.0, dur_noise=0.75),
                    base + off * spb, pan=-0.2, gain=g * level)
        if bar % 2 == 0:
            mix.add(gong(rng, dur=3.2, base=118, bright=0.9), base, pan=0.16, gain=0.24 * level)
        if bar % 4 == 3:
            mix.add(gong(rng, dur=2.4, base=150, bright=1.05), base + 2.5 * spb, pan=-0.16, gain=0.16 * level)

    # Intro (0..16): percussion flourish + guzheng lead-in.
    for off in np.arange(0, 4, 0.25):
        g = 0.08 + 0.16 * (off / 4.0)
        mix.add(drum(rng, dur=0.5, f0=140, f1=68, decay=20, tone=0.7, noise=0.14),
                off * spb, pan=0.1, gain=g)
    for bar in range(1, 4):
        add_perc_bar(bar, 0.9)
    for j, off in enumerate([0, 0.5, 1, 1.5, 2, 2.5, 3, 3.5]):
        idx = [0, 2, 4, 5, 4, 2, 3, 4][j]
        mix.add(zheng(idx, -1, 0.8, ring=1.6), (12 + off) * spb, pan=-0.26, gain=0.38)

    # Guzheng arpeggio accompaniment bars 4..40.
    roots = [0, 0, 3, 3, 4, 4, 3, 0]
    pat = [0, 2, 4, 3, 5, 4, 3, 2]
    for bar in range(4, 40):
        base = bar * 4
        root = roots[(bar - 4) % len(roots)] - 5
        for j, off in enumerate(pat):
            v = 0.62 if j % 2 == 0 else 0.45
            f = midi_freq(deg("G", root + off, 0))
            mix.add(pluck(f, 1.25, rng, noise, bright=1.4, sustain=1.05),
                    (base + j * 0.5) * spb, pan=-0.3 + 0.05 * (j % 2), gain=0.32 * v)
        if bar % 2 == 0:
            mix.add(pluck(midi_freq(deg("G", root, -1)), 2.0, rng, noise, bright=1.0, sustain=1.7),
                    base * spb, pan=-0.1, gain=0.24)

    # Suona melody A (beats 16..48).
    phrase_a = [
        (0, 5, .5), (0.5, 6, .5), (1, 7, 1.0), (2, 8, .5), (2.5, 8, .5), (3, 7, .5), (3.5, 6, .5),
        (4, 5, 1.0), (5, 7, .5), (5.5, 6, .5), (6, 5, 1.0), (7, 4, 1.0),
        (8, 5, .5), (8.5, 6, .5), (9, 7, .5), (9.5, 8, .5), (10, 7, 1.0), (11, 5, 1.0),
        (12, 6, .5), (12.5, 7, .5), (13, 8, 1.0), (14, 7, .5), (14.5, 6, .5), (15, 5, 1.0),
        (16, 8, 1.0), (17, 9, .5), (17.5, 8, .5), (18, 7, 1.0), (19, 8, 1.0),
        (20, 7, .5), (20.5, 6, .5), (21, 5, 1.0), (22, 6, .5), (22.5, 7, .5), (23, 6, 1.0),
        (24, 5, .5), (24.5, 7, .5), (25, 8, .5), (25.5, 7, .5), (26, 6, .5), (26.5, 5, .5), (27, 4, 1.0),
        (28, 5, 1.0), (29, 6, .5), (29.5, 7, .5), (30, 5, 2.0),
    ]
    # A' variation with ornaments (beats 80..112)
    phrase_a2 = phrase_a[:]

    def add_suona_phrase(base, phrase, gain=0.5):
        for off, idx, d in phrase:
            octv = -1
            if idx >= 10:
                octv, idx = 0, idx - 5
            dur = max(0.12, d * spb * 0.93)
            sig = suona_note(idx, octv, dur, bend=-0.015 if d <= 0.5 else 0.0)
            mix.add(sig, (base + off) * spb, pan=0.14, gain=gain * (0.86 + (0.12 if off % 4 == 0 else 0)))

    add_suona_phrase(16, phrase_a, 0.5)
    add_suona_phrase(80, phrase_a2, 0.48)

    # B section (beats 48..80): guzheng lead with dizi countermelody, percussion lighter.
    zheng_b = [
        (0, 5, .5), (0.5, 7, .5), (1, 8, .5), (1.5, 9, .5), (2, 8, 1.0), (3, 7, 1.0),
        (4, 5, .5), (4.5, 6, .5), (5, 7, 1.0), (6, 8, .5), (6.5, 7, .5), (7, 5, 1.0),
        (8, 6, .5), (8.5, 7, .5), (9, 8, .5), (9.5, 9, .5), (10, 8, 1.0), (11, 6, 1.0),
        (12, 7, .5), (12.5, 6, .5), (13, 5, .5), (13.5, 4, .5), (14, 5, 2.0),
        (16, 8, .5), (16.5, 9, .5), (17, 10, 1.0), (18, 9, .5), (18.5, 8, .5), (19, 7, 1.0),
        (20, 8, .5), (20.5, 7, .5), (21, 6, .5), (21.5, 5, .5), (22, 4, 1.0), (23, 5, 1.0),
        (24, 7, .5), (24.5, 8, .5), (25, 9, .5), (25.5, 8, .5), (26, 7, .5), (26.5, 6, .5), (27, 7, 1.0),
        (28, 8, .5), (28.5, 7, .5), (29, 6, .5), (29.5, 5, .5), (30, 5, 2.0),
    ]
    for rep in range(2):
        base = 48 + rep * 16
        for off, idx, d in zheng_b:
            f = midi_freq(deg("G", idx, -1))
            v = 0.9 if d >= 1 else 0.75
            mix.add(pluck(f, max(0.8, d * spb + 0.55), rng, noise, bright=1.6, sustain=1.1, vib=0.0015),
                    (base + off) * spb, pan=-0.16, gain=0.5 * v)

    # Percussion support through A, B and A'.
    for bar in range(4, 28):
        if bar < 12:
            add_perc_bar(bar, 0.86)
        elif bar < 20:
            add_perc_bar(bar, 0.72)
        else:
            add_perc_bar(bar, 0.9)

    # Finale / A'' (beats 112..160): suona + guzheng unison, full percussion, big ending.
    add_suona_phrase(112, phrase_a, 0.5)
    finale = [
        (0, 5, .5), (0.5, 6, .5), (1, 7, .5), (1.5, 8, .5), (2, 8, 1.0), (3, 7, 1.0),
        (4, 6, .5), (4.5, 7, .5), (5, 8, 1.0), (6, 9, 1.0), (7, 8, 1.0),
        (8, 7, .5), (8.5, 6, .5), (9, 5, .5), (9.5, 4, .5), (10, 5, 1.0), (11, 5, 1.0),
        (12, 5, 1.0), (13, 6, .5), (13.5, 7, .5), (14, 5, 2.0),
    ]
    add_suona_phrase(144, finale, 0.52)
    for bar in range(28, 40):
        add_perc_bar(bar, 1.0 if bar >= 32 else 0.9)
    # final hits
    mix.add(gong(rng, dur=4.2, base=110, bright=0.95), 160 * spb, pan=0.0, gain=0.38)
    mix.add(drum(rng, dur=1.2, f0=105, f1=45, decay=7.5, tone=1.0, noise=0.18), 160 * spb, pan=0.0, gain=0.42)
    mix.add(cymbal(rng, dur=2.2, decay=3.7, bright=1.0), 160 * spb, pan=0.0, gain=0.24)

    out = apply_reverb(mix.mix(), rt60=2.1, wet=0.28, seed=66, bright=4300.0)
    out = master(out, peak=0.88, rms_db=-15.8, fade_in=0.3, fade_out=2.3)
    write_ogg(out, "assets/bgm/festive.ogg", ffmpeg)


COMPOSERS = {
    "serene": compose_serene,
    "leisure": compose_leisure,
    "brisk": compose_brisk,
    "joyful": compose_joyful,
    "tense": compose_tense,
    "festive": compose_festive,
}


def find_ffmpeg(explicit):
    if explicit:
        return explicit
    env = os.environ.get("LUMINA_FFMPEG")
    if env and os.path.exists(env):
        return env
    cand = os.path.join(os.environ.get("LOCALAPPDATA", ""), "Lumina", "tools", "ffmpeg.exe")
    if os.path.exists(cand):
        return cand
    return "ffmpeg"


def main():
    global SR
    ap = argparse.ArgumentParser()
    ap.add_argument("--only", default="")
    ap.add_argument("--ffmpeg", default="")
    ap.add_argument("--rate", type=int, default=44100)
    args = ap.parse_args()
    SR = args.rate
    ffmpeg = find_ffmpeg(args.ffmpeg)
    os.makedirs("assets/bgm", exist_ok=True)
    ids = [x.strip() for x in args.only.split(",") if x.strip()] or list(COMPOSERS)
    for tid in ids:
        if tid not in COMPOSERS:
            print(f"unknown track {tid}", file=sys.stderr)
            sys.exit(2)
        print(f"composing {tid} ...", flush=True)
        COMPOSERS[tid](ffmpeg)


if __name__ == "__main__":
    main()

package media

import (
	"context"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"prismplayer/internal/config"
	"prismplayer/internal/ffmpeg"
)

// IsRemoteSource reports whether s points at a network resource.
func IsRemoteSource(s string) bool {
	l := strings.ToLower(s)
	for _, p := range []string{"http://", "https://", "rtsp://", "rtmp://", "mms://", "udp://", "tcp://", "ftp://", "srt://"} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}

func titleFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	base := path.Base(u.Path)
	if base == "" || base == "/" || base == "." {
		base = u.Host
	}
	if dec, err := url.PathUnescape(base); err == nil {
		base = dec
	}
	base = strings.TrimSuffix(base, path.Ext(base))
	if base == "" {
		base = u.Host
	}
	return base
}

func extForURL(raw string, probe *ffmpeg.ProbeResult) string {
	if u, err := url.Parse(raw); err == nil {
		ext := strings.TrimPrefix(strings.ToLower(path.Ext(u.Path)), ".")
		switch ext {
		case "mp4", "m4v", "m4a", "mp3", "flac", "wav", "ogg", "oga", "opus", "webm", "mov", "m4b":
			return ext
		}
	}
	if probe == nil {
		return ""
	}
	f := strings.ToLower(probe.Format.FormatName)
	switch {
	case f == "mp3":
		return "mp3"
	case f == "flac":
		return "flac"
	case f == "wav":
		return "wav"
	case strings.Contains(f, "ogg"):
		return "ogg"
	case strings.Contains(f, "mp4"):
		return "mp4"
	case strings.Contains(f, "webm"):
		return "webm"
	case strings.Contains(f, "matroska"):
		return "mkv"
	case strings.Contains(f, "mpegts"):
		return "ts"
	case f == "aac":
		return "aac"
	}
	return ""
}

func tagValue(tags map[string]string, keys ...string) string {
	for k, v := range tags {
		lk := strings.ToLower(k)
		for _, want := range keys {
			if lk == want && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

// PlanURL builds a play plan for a network stream. Web pages are resolved to
// the media they embed (<video>/<audio>/<source>, OpenGraph, HLS links).
func (m *Manager) PlanURL(ctx context.Context, raw string, settings config.Settings) *Plan {
	target, pageTitle, _ := ResolveEmbeddedMedia(ctx, raw)
	plan := &Plan{
		Session:   "url:" + hashKey(raw),
		Source:    "url",
		State:     "ready",
		Subtitles: []SubtitleTrack{},
		Title:     titleFromURL(target),
		Kind:      "audio",
	}
	if pageTitle != "" {
		plan.Title = pageTitle
	}
	probe, err := m.ProbeCached(ctx, target, 3*time.Minute)
	if err != nil {
		plan.State = "error"
		plan.Message = err.Error()
		return plan
	}
	as := probe.FirstOfType("audio")
	vs := probe.FirstOfType("video")
	hasVideo := vs != nil && !(vs.Disposition != nil && vs.Disposition["attached_pic"] == 1)
	if hasVideo {
		plan.Kind = "video"
		plan.VideoCodec = vs.CodecName
		plan.Width, plan.Height = vs.Width, vs.Height
	}
	if as != nil {
		plan.AudioCodec = as.CodecName
	}
	plan.Duration = probe.Duration()
	plan.Live = plan.Duration <= 0
	if t := tagValue(probe.Format.Tags, "title"); t != "" && pageTitle == "" {
		plan.Title = t
	} else if t := tagValue(probe.Format.Tags, "artist"); t != "" {
		plan.Artist = t
	}

	ext := extForURL(target, probe)
	direct := false
	if ext != "" {
		direct = m.nativePlayable(plan.Kind, probe, "media."+ext)
	}
	if direct {
		plan.Direct = true
		plan.StreamURL = "/api/media/url?mode=proxy&u=" + url.QueryEscape(target)
	} else {
		plan.StreamURL = "/api/media/url?mode=transcode&u=" + url.QueryEscape(target)
	}
	for _, ss := range probe.SubtitleStreams() {
		lang := ""
		label := ""
		if ss.Tags != nil {
			lang = tagValue(ss.Tags, "language")
			label = tagValue(ss.Tags, "title")
		}
		if label == "" {
			label = languageName(lang)
		}
		if label == "" {
			label = "Track " + strconv.Itoa(ss.Index)
		}
		plan.Subtitles = append(plan.Subtitles, SubtitleTrack{
			ID:    "e:" + strconv.Itoa(ss.Index),
			Label: label,
			Lang:  lang,
			Kind:  "embedded",
		})
	}
	_ = settings
	return plan
}

// URLInfo describes a probed network stream for the "open URL" dialog.
type URLInfo struct {
	URL        string  `json:"url"`
	Title      string  `json:"title"`
	Artist     string  `json:"artist"`
	Kind       string  `json:"kind"`
	Duration   float64 `json:"duration"`
	Live       bool    `json:"live"`
	VideoCodec string  `json:"videoCodec"`
	AudioCodec string  `json:"audioCodec"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Bitrate    int64   `json:"bitrate"`
}

// DescribeURL probes a URL and returns display metadata.
func (m *Manager) DescribeURL(raw string, probe *ffmpeg.ProbeResult) URLInfo {
	info := URLInfo{URL: raw, Title: titleFromURL(raw), Kind: "audio"}
	if probe == nil {
		return info
	}
	as := probe.FirstOfType("audio")
	vs := probe.FirstOfType("video")
	if vs != nil && !(vs.Disposition != nil && vs.Disposition["attached_pic"] == 1) {
		info.Kind = "video"
		info.VideoCodec = vs.CodecName
		info.Width, info.Height = vs.Width, vs.Height
	}
	if as != nil {
		info.AudioCodec = as.CodecName
	}
	info.Duration = probe.Duration()
	info.Live = info.Duration <= 0
	if t := tagValue(probe.Format.Tags, "title"); t != "" {
		info.Title = t
	}
	info.Artist = tagValue(probe.Format.Tags, "artist")
	info.Bitrate, _ = strconv.ParseInt(probe.Format.BitRate, 10, 64)
	return info
}

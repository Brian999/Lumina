package ffmpeg

import (
	"context"
	"strings"
	"time"
)

// Hardware describes the acceleration options supported by this ffmpeg build
// and the current machine.
type Hardware struct {
	Hwaccels  []string `json:"hwaccels"`
	Encoders  []string `json:"encoders"`
	Preferred string   `json:"preferred"` // nvenc | qsv | amf | ""
	Checked   bool     `json:"checked"`
}

// HasHwaccel reports whether the given decoder API is available.
func (h Hardware) HasHwaccel(name string) bool {
	for _, v := range h.Hwaccels {
		if v == name {
			return true
		}
	}
	return false
}

// HasEncoder reports whether a hardware encoder works on this machine.
func (h Hardware) HasEncoder(name string) bool {
	for _, v := range h.Encoders {
		if v == name {
			return true
		}
	}
	return false
}

// DetectHardware probes ffmpeg for hardware decoders and encoders. Encoding a
// tiny test frame is the only reliable way to know whether a driver is present.
func (f *FFmpeg) DetectHardware(ctx context.Context) Hardware {
	ff, _, ok := f.Binaries()
	if !ok {
		return Hardware{}
	}
	hw := Hardware{Checked: true}

	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if out, err := Command(cctx, ff, "-hide_banner", "-hwaccels").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "Hardware") {
				continue
			}
			switch line {
			case "d3d11va", "dxva2", "cuda", "qsv", "opencl", "vulkan":
				hw.Hwaccels = append(hw.Hwaccels, line)
			}
		}
	}

	tests := []struct {
		encoder string
		args    []string
	}{
		{"nvenc", []string{"-c:v", "h264_nvenc", "-preset", "fast", "-f", "null", "-"}},
		{"qsv", []string{"-c:v", "h264_qsv", "-preset", "fast", "-f", "null", "-"}},
		{"amf", []string{"-c:v", "h264_amf", "-quality", "balanced", "-f", "null", "-"}},
	}
	for _, t := range tests {
		tc, tcancel := context.WithTimeout(ctx, 12*time.Second)
		args := []string{"-hide_banner", "-v", "error", "-f", "lavfi", "-i", "color=c=black:s=256x144:r=25:d=0.2", "-frames:v", "3"}
		args = append(args, t.args...)
		err := Command(tc, ff, args...).Run()
		tcancel()
		if err == nil {
			hw.Encoders = append(hw.Encoders, t.encoder)
		}
	}
	for _, pref := range []string{"nvenc", "qsv", "amf"} {
		if hw.HasEncoder(pref) {
			hw.Preferred = pref
			break
		}
	}
	return hw
}

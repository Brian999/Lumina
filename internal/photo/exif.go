package photo

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

type exifInfo struct {
	make, model, lens, software string
	dateTime, dateOriginal      string
	orientation                 int
	width, height               int
	exposure, fnumber, iso      string
	focal                       string
	latRef, lonRef              string
	latVal, lonVal              []float64
	description, artist         string
	copyright                   string
	keywords                    string
}

func (e *exifInfo) applyTo(m *Meta) {
	if e.make != "" || e.model != "" {
		m.Camera = strings.TrimSpace(e.make + " " + e.model)
	}
	m.Lens = e.lens
	if e.dateOriginal != "" {
		m.DateTaken = e.dateOriginal
	} else if e.dateTime != "" {
		m.DateTaken = e.dateTime
	}
	m.Exposure = e.exposure
	m.Aperture = e.fnumber
	m.ISO = e.iso
	m.FocalLength = e.focal
	if e.orientation > 0 && e.orientation <= 8 {
		m.Orientation = e.orientation
	}
	if m.Width == 0 && e.width > 0 {
		m.Width = e.width
	}
	if m.Height == 0 && e.height > 0 {
		m.Height = e.height
	}
	if len(e.latVal) == 3 && len(e.lonVal) == 3 {
		lat := dms(e.latVal)
		lon := dms(e.lonVal)
		if strings.EqualFold(e.latRef, "S") {
			lat = -lat
		}
		if strings.EqualFold(e.lonRef, "W") {
			lon = -lon
		}
		if lat != 0 || lon != 0 {
			m.GPSLat = strconv.FormatFloat(lat, 'f', 6, 64)
			m.GPSLon = strconv.FormatFloat(lon, 'f', 6, 64)
		}
	}
	m.Description = e.description
	m.Artist = e.artist
	m.Copyright = e.copyright
	m.Keywords = e.keywords
}

func dms(v []float64) float64 {
	if len(v) < 3 {
		return 0
	}
	return v[0] + v[1]/60 + v[2]/3600
}

type exifReader struct {
	data  []byte
	order binary.ByteOrder
	base  int
}

func readExif(path, ext string) (*exifInfo, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	// Cap reads for huge RAW files: EXIF header sits at the start; embedded
	// TIFF offsets stay within the first few megabytes in practice.
	if len(data) > 8<<20 {
		data = data[:8<<20]
	}
	base := -1
	switch ext {
	case ".jpg", ".jpeg", ".jpe", ".jfif", ".heic", ".heif", ".avif":
		// JPEG APP1 Exif segment.
		if idx := indexBytes(data, []byte("Exif\x00\x00")); idx >= 0 {
			base = idx + 6
		}
	default:
		// TIFF-based containers: TIFF, DNG, CR2, NEF, ARW, ORF(RW2 is TIFF-like), PEF, SRW.
		if len(data) > 8 && (string(data[0:2]) == "II" || string(data[0:2]) == "MM") && (data[2] == 42 || data[2] == 0x4f) {
			base = 0
		}
	}
	if base < 0 || base+8 > len(data) {
		return nil, false
	}
	r := &exifReader{data: data, base: base}
	if string(data[base:base+2]) == "II" {
		r.order = binary.LittleEndian
	} else {
		r.order = binary.BigEndian
	}
	if r.order.Uint16(data[base+2:base+4]) != 42 {
		return nil, false
	}
	off := int(r.order.Uint32(data[base+4 : base+8]))
	info := &exifInfo{}
	ifd0 := r.ifd(off)
	if ifd0 == nil {
		return nil, false
	}
	readCommon(ifd0, info)
	if v, ok := ifd0[0x8769]; ok {
		if exifOff, ok := v.uint(0x8769); ok {
			if ex := r.ifd(int(exifOff)); ex != nil {
				readExifIFD(ex, info)
			}
		}
	}
	if v, ok := ifd0[0x8825]; ok {
		if gpsOff, ok := v.uint(0x8825); ok {
			if g := r.ifd(int(gpsOff)); g != nil {
				readGPS(g, info)
			}
		}
	}
	return info, true
}

func indexBytes(b, sub []byte) int {
	for i := 0; i+len(sub) <= len(b); i++ {
		match := true
		for j := range sub {
			if b[i+j] != sub[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

type ifdVal struct {
	typ   uint16
	raw   []byte
	count uint32
	order binary.ByteOrder
}

func (v ifdVal) str() string {
	if v.typ == 2 || v.typ == 7 || v.typ == 1 {
		s := strings.TrimRight(string(v.raw), "\x00")
		return strings.TrimSpace(s)
	}
	return ""
}

func (v ifdVal) nums() []float64 {
	n := int(v.count)
	if n > 64 {
		n = 64
	}
	out := make([]float64, 0, n)
	switch v.typ {
	case 3: // SHORT
		for i := 0; i < n && (i+1)*2 <= len(v.raw); i++ {
			out = append(out, float64(v.order.Uint16(v.raw[i*2:])))
		}
	case 4: // LONG
		for i := 0; i < n && (i+1)*4 <= len(v.raw); i++ {
			out = append(out, float64(v.order.Uint32(v.raw[i*4:])))
		}
	case 5: // RATIONAL
		for i := 0; i < n && (i+1)*8 <= len(v.raw); i++ {
			num := float64(v.order.Uint32(v.raw[i*8:]))
			den := float64(v.order.Uint32(v.raw[i*8+4:]))
			if den != 0 {
				out = append(out, num/den)
			}
		}
	case 10: // SRATIONAL
		for i := 0; i < n && (i+1)*8 <= len(v.raw); i++ {
			num := float64(int32(v.order.Uint32(v.raw[i*8:])))
			den := float64(int32(v.order.Uint32(v.raw[i*8+4:])))
			if den != 0 {
				out = append(out, num/den)
			}
		}
	case 9: // SLONG
		for i := 0; i < n && (i+1)*4 <= len(v.raw); i++ {
			out = append(out, float64(int32(v.order.Uint32(v.raw[i*4:]))))
		}
	}
	return out
}

func (v ifdVal) uint(tag uint16) (uint32, bool) {
	ns := v.nums()
	if len(ns) == 0 {
		return 0, false
	}
	return uint32(ns[0]), true
}

func (r *exifReader) ifd(off int) map[uint16]ifdVal {
	start := r.base + off
	if off <= 0 || start+2 > len(r.data) {
		return nil
	}
	count := int(r.order.Uint16(r.data[start : start+2]))
	if count > 512 {
		return nil
	}
	out := make(map[uint16]ifdVal, count)
	pos := start + 2
	for i := 0; i < count; i++ {
		if pos+12 > len(r.data) {
			break
		}
		ent := r.data[pos : pos+12]
		pos += 12
		tag := r.order.Uint16(ent[0:2])
		typ := r.order.Uint16(ent[2:4])
		cnt := r.order.Uint32(ent[4:8])
		size := 1
		switch typ {
		case 3, 8:
			size = 2
		case 4, 9, 11:
			size = 4
		case 5, 10:
			size = 8
		}
		total := size * int(cnt)
		var raw []byte
		if total <= 4 {
			raw = ent[8 : 8+total]
		} else {
			valOff := int(r.order.Uint32(ent[8:12]))
			s := r.base + valOff
			if s < 0 || s+total > len(r.data) {
				continue
			}
			raw = r.data[s : s+total]
		}
		out[tag] = ifdVal{typ: typ, raw: raw, count: cnt, order: r.order}
	}
	return out
}

func readCommon(m map[uint16]ifdVal, info *exifInfo) {
	if v, ok := m[0x010F]; ok {
		info.make = v.str()
	}
	if v, ok := m[0x0110]; ok {
		info.model = v.str()
	}
	if v, ok := m[0x0131]; ok {
		info.software = v.str()
	}
	if v, ok := m[0x0132]; ok {
		info.dateTime = v.str()
	}
	if v, ok := m[0x0112]; ok {
		if n := v.nums(); len(n) > 0 {
			info.orientation = int(n[0])
		}
	}
	if v, ok := m[0x010E]; ok {
		info.description = v.str()
	}
	if v, ok := m[0x013B]; ok {
		info.artist = v.str()
	}
	if v, ok := m[0x8298]; ok {
		info.copyright = v.str()
	}
	if v, ok := m[0x0100]; ok {
		if n := v.nums(); len(n) > 0 {
			info.width = int(n[0])
		}
	}
	if v, ok := m[0x0101]; ok {
		if n := v.nums(); len(n) > 0 {
			info.height = int(n[0])
		}
	}
}

func readExifIFD(m map[uint16]ifdVal, info *exifInfo) {
	if v, ok := m[0xA434]; ok {
		info.lens = v.str()
	}
	if v, ok := m[0x9003]; ok {
		info.dateOriginal = v.str()
	}
	if v, ok := m[0x829A]; ok {
		if n := v.nums(); len(n) > 0 && n[0] > 0 {
			if n[0] < 0.5 {
				info.exposure = "1/" + strconv.FormatFloat(math.Round(1/n[0]), 'f', 0, 64) + " s"
			} else {
				info.exposure = strconv.FormatFloat(n[0], 'f', 1, 64) + " s"
			}
		}
	}
	if v, ok := m[0x829D]; ok {
		if n := v.nums(); len(n) > 0 && n[0] > 0 {
			info.fnumber = "f/" + strconv.FormatFloat(n[0], 'f', 1, 64)
		}
	}
	if v, ok := m[0x8827]; ok {
		if n := v.nums(); len(n) > 0 && n[0] > 0 {
			info.iso = strconv.FormatFloat(n[0], 'f', 0, 64)
		}
	}
	if v, ok := m[0x920A]; ok {
		if n := v.nums(); len(n) > 0 && n[0] > 0 {
			info.focal = strconv.FormatFloat(n[0], 'f', 1, 64) + " mm"
		}
	}
	if v, ok := m[0xA002]; ok {
		if n := v.nums(); len(n) > 0 && info.width == 0 {
			info.width = int(n[0])
		}
	}
	if v, ok := m[0xA003]; ok {
		if n := v.nums(); len(n) > 0 && info.height == 0 {
			info.height = int(n[0])
		}
	}
}

func readGPS(m map[uint16]ifdVal, info *exifInfo) {
	if v, ok := m[1]; ok {
		info.latRef = v.str()
	}
	if v, ok := m[2]; ok {
		info.latVal = v.nums()
	}
	if v, ok := m[3]; ok {
		info.lonRef = v.str()
	}
	if v, ok := m[4]; ok {
		info.lonVal = v.nums()
	}
}

var _ = fmt.Sprintf

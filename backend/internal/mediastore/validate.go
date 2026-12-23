package mediastore

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strings"

	_ "golang.org/x/image/webp"
)

var allowed = map[string]string{
	"image/png": "image", "image/jpeg": "image", "image/webp": "image", "image/gif": "image",
	"video/mp4": "video", "video/quicktime": "video", "video/webm": "video",
	"audio/mp4": "audio", "audio/wav": "audio", "audio/mpeg": "audio", "audio/webm": "audio",
}

// Validate derives type from the uploaded bytes, never the name or incoming
// Content-Type. It is a format gate, not a codec or malware scanner. Serve the
// returned type with nosniff even after validation. Images are fully decoded
// (first frame only for GIF); video validation skips the large media payload.
func Validate(src io.ReadSeeker, size int64) (kind, contentType string, err error) {
	if src == nil || size < 12 {
		return "", "", ErrInvalidMedia
	}
	defer func() {
		if _, e := src.Seek(0, io.SeekStart); e != nil {
			kind, contentType, err = "", "", ErrInvalidMedia
		}
	}()
	end, e := src.Seek(0, io.SeekEnd)
	if e != nil || end != size {
		return "", "", ErrInvalidMedia
	}
	buf := make([]byte, min(size, 64))
	if !readAt(src, 0, buf) {
		return "", "", ErrInvalidMedia
	}
	switch {
	case string(buf[4:8]) == "ftyp":
		contentType = detectMP4(src, size, buf)
	case bytes.HasPrefix(buf, []byte{0x1a, 0x45, 0xdf, 0xa3}):
		contentType = detectWebM(src, size)
	case string(buf[:4]) == "RIFF" && string(buf[8:12]) == "WAVE":
		if validWAV(src, size, buf) {
			contentType = "audio/wav"
		}
	case string(buf[:3]) == "ID3" || buf[0] == 0xff && buf[1]&0xe6 == 0xe2:
		if validMP3(src, size, buf) {
			contentType = "audio/mpeg"
		}
	default:
		if _, e = src.Seek(0, io.SeekStart); e != nil {
			return "", "", ErrInvalidMedia
		}
		cfg, format, e := image.DecodeConfig(src)
		if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 32768 || cfg.Height > 32768 || int64(cfg.Width)*int64(cfg.Height) > 32_000_000 || allowed["image/"+format] != "image" {
			return "", "", ErrInvalidMedia
		}
		if _, e = src.Seek(0, io.SeekStart); e != nil {
			return "", "", ErrInvalidMedia
		}
		if _, decoded, e := image.Decode(src); e == nil && decoded == format {
			contentType = "image/" + format
		}
	}
	if kind = allowed[contentType]; kind == "" {
		return "", "", ErrInvalidMedia
	}
	return kind, contentType, nil
}

func readAt(src io.ReadSeeker, offset int64, b []byte) bool {
	if _, err := src.Seek(offset, io.SeekStart); err != nil {
		return false
	}
	_, err := io.ReadFull(src, b)
	return err == nil
}

func validWAV(r io.ReadSeeker, size int64, p []byte) bool {
	le := binary.LittleEndian
	if int64(le.Uint32(p[4:8]))+8 != size {
		return false
	}
	pos := int64(12)
	format := false
	var chunk [16]byte
	for i := 0; i < 256 && pos <= size-8; i++ {
		if !readAt(r, pos, chunk[:8]) {
			return false
		}
		tag := string(chunk[:4])
		n := int64(le.Uint32(chunk[4:8]))
		pos += 8
		if n > size-pos {
			return false
		}
		switch tag {
		case "fmt ":
			if n < 16 || !readAt(r, pos, chunk[:]) {
				return false
			}
			format = le.Uint16(chunk[:2]) != 0 && le.Uint16(chunk[2:4]) > 0 && le.Uint32(chunk[4:8]) > 0 && le.Uint16(chunk[12:14]) > 0
		case "data":
			return format && n > 0
		}
		pos += n + n%2
	}
	return false
}

// An ID3 tag alone is not an MP3. Check two consecutive Layer III frames.
func validMP3(r io.ReadSeeker, size int64, p []byte) bool {
	var pos int64
	if string(p[:3]) == "ID3" {
		for _, v := range p[6:10] {
			if v >= 128 {
				return false
			}
			pos = pos*128 + int64(v)
		}
		pos += 10
		if p[3] == 4 && p[5]&16 != 0 {
			pos += 10
		}
	}
	var h [4]byte
	for i := 0; i < 2; i++ {
		if !readAt(r, pos, h[:]) || h[0] != 255 || h[1]&0xe6 != 0xe2 {
			return false
		}
		version, rate, index := (h[1]>>3)&3, (h[2]>>2)&3, h[2]>>4
		if version == 1 || rate == 3 || index == 0 || index == 15 {
			return false
		}
		sample := []int{44100, 48000, 32000}[rate]
		bit := []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[index]
		if version != 3 {
			bit = []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[index]
			if version == 0 {
				sample /= 2
			}
		}
		pos += int64(144000*bit/sample + int((h[2]>>1)&1))
	}
	return pos <= size
}

// Seek over mdat, which can precede moov or exceed memory. Only descend
// through the fixed movie/track/media path and inspect actual handler boxes.
func detectMP4(r io.ReadSeeker, size int64, head []byte) string {
	brand := string(head[8:12])
	switch brand {
	case "qt  ", "M4A ", "M4V ", "M4B ", "mp41", "mp42", "isom", "iso2", "iso3", "iso4", "iso5", "iso6", "iso7", "iso8", "iso9", "avc1", "dash", "MSNV", "F4V ", "mp71":
	default:
		return ""
	}
	video, audio, payload := false, false, false
	budget := 4096
	var boxes func(int64, int64, int) bool
	boxes = func(pos, end int64, level int) bool {
		var h [12]byte
		for pos < end {
			budget--
			if budget < 0 || end-pos < 8 || !readAt(r, pos, h[:8]) {
				return false
			}
			length := int64(binary.BigEndian.Uint32(h[:4]))
			id := string(h[4:8])
			header := int64(8)
			switch length {
			case 1:
				if end-pos < 16 || !readAt(r, pos+8, h[:8]) {
					return false
				}
				length = int64(binary.BigEndian.Uint64(h[:8]))
				header = 16
			case 0:
				length = end - pos
			}
			if length < header || length > end-pos {
				return false
			}
			if pos == 0 && length < 16 {
				return false
			}
			switch {
			case level == 0 && id == "mdat":
				payload = payload || length > header
			case (level == 0 && id == "moov") || (level == 1 && id == "trak") || (level == 2 && id == "mdia"):
				if !boxes(pos+header, pos+length, level+1) {
					return false
				}
			case level == 3 && id == "hdlr":
				if length-header < 24 || !readAt(r, pos+header, h[:]) {
					return false
				}
				video = video || string(h[8:12]) == "vide"
				audio = audio || string(h[8:12]) == "soun"
			}
			pos += length
		}
		return true
	}
	if !boxes(0, size, 0) || !payload {
		return ""
	}
	if video {
		if brand == "qt  " {
			return "video/quicktime"
		}
		return "video/mp4"
	}
	if audio {
		return "audio/mp4"
	}
	return ""
}

func detectWebM(r io.ReadSeeker, size int64) string {
	// Require EBML DocType, Tracks, CodecID and Cluster before accepting WebM.
	header := make([]byte, min(size, 1<<20))
	if !readAt(r, 0, header) || !bytes.Contains(header[:min(len(header), 256)], []byte("\x42\x82\x84webm")) {
		return ""
	}
	start := bytes.Index(header, []byte("\x16\x54\xae\x6b"))
	cluster := bytes.Index(header, []byte("\x1f\x43\xb6\x75"))
	if start < 0 || cluster <= start+4 || int64(cluster)+5 >= size {
		return ""
	}
	metadata := string(header[start+4 : cluster])
	for _, codec := range []string{"V_VP8", "V_VP9", "V_AV1", "A_OPUS", "A_VORBIS"} {
		if strings.Contains(metadata, "\x86"+string([]byte{128 + byte(len(codec))})+codec) {
			if codec[0] == 'V' {
				return "video/webm"
			}
			return "audio/webm"
		}
	}
	return ""
}

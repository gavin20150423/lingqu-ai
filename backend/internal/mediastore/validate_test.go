package mediastore

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"testing"
)

func assertMedia(t *testing.T, b []byte, want string) {
	t.Helper()
	r := bytes.NewReader(b)
	kind, mime, err := Validate(r, int64(len(b)))
	if want == "" {
		if err != ErrInvalidMedia || kind != "" || mime != "" {
			t.Errorf("expected rejection, got %s %s %v", kind, mime, err)
		}
	} else if kind != allowed[want] || mime != want || err != nil {
		t.Errorf("got %s %s %v, want %s", kind, mime, err, want)
	}
	if pos, _ := r.Seek(0, io.SeekCurrent); pos != 0 {
		t.Errorf("unexpected position %d", pos)
	}
}

func TestImageValidation(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 3))
	img.Set(0, 0, color.White)
	for mime, encode := range map[string]func(io.Writer, image.Image) error{
		"image/png":  png.Encode,
		"image/gif":  func(w io.Writer, i image.Image) error { return gif.Encode(w, i, nil) },
		"image/jpeg": func(w io.Writer, i image.Image) error { return jpeg.Encode(w, i, nil) },
	} {
		var b bytes.Buffer
		if err := encode(&b, img); err != nil {
			t.Fatal(err)
		}
		assertMedia(t, b.Bytes(), mime)
		assertMedia(t, b.Bytes()[:b.Len()/2], "")
		if _, _, e := Validate(bytes.NewReader(b.Bytes()), int64(b.Len()+1)); e != ErrInvalidMedia {
			t.Error("invalid size accepted")
		}
	}
}

func isoBox(id string, data []byte) []byte {
	b := make([]byte, len(data)+8)
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	copy(b[4:8], id)
	copy(b[8:], data)
	return b
}

func TestMP4Validation(t *testing.T) {
	for _, tc := range []struct{ brand, handler, mime string }{
		{"isom", "vide", "video/mp4"}, {"qt  ", "vide", "video/quicktime"}, {"M4A ", "soun", "audio/mp4"}, {"isom", "hint", ""}, {"avif", "vide", ""},
	} {
		data := make([]byte, 24)
		copy(data[8:], tc.handler)
		header := isoBox("ftyp", append([]byte(tc.brand), make([]byte, 4)...))
		meta := isoBox("moov", isoBox("trak", isoBox("mdia", isoBox("hdlr", data))))
		b := bytes.Join([][]byte{header, isoBox("mdat", []byte{1, 2, 3}), meta}, nil)
		assertMedia(t, b, tc.mime)
		assertMedia(t, b[:len(b)-1], "")
		assertMedia(t, append(header, meta...), "")
	}
}

func TestAudioValidation(t *testing.T) {
	wav := []byte("RIFF\x28\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x04\x00\x00\x00\x00\x00\x00\x00")
	assertMedia(t, wav, "audio/wav")
	assertMedia(t, wav[:len(wav)-1], "")
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x64})
	assertMedia(t, append(frame, frame...), "audio/mpeg")
	assertMedia(t, frame, "")
}

func TestRejectSpoofedFiles(t *testing.T) {
	for _, b := range []string{
		"", "<!DOCTYPE html><script>alert(1)</script>", "<svg xmlns='http://www.w3.org/2000/svg'/>",
		"GIF89a<script>not a gif</script>", "\xff\xd8\xff<script>not a jpeg</script>",
		"RIFF\x08\x00\x00\x00WEBPfake", "RIFF\x08\x00\x00\x00WAVEfake",
		"ID3\x04\x00\x00\x00\x00\x00\x00<script>",
		"\x00\x00\x00\x01ftypisom\x00\x00\x00\x00", "\x00\x00\x00\x10ftypisom\x00\x00\x00\x00",
		"\x1a\x45\xdf\xa3\x42\x82\x84webm<script>xx</script>",
	} {
		assertMedia(t, []byte(b), "")
	}
}

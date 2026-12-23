package qualitysvg

import (
	"strings"
	"testing"
)

func TestAnimationExtract(t *testing.T) {
	for _, m := range []struct{ body, motion string }{
		{`<g><circle r="4"><animate attributeName="r" values="4;5;4" dur="1s"/></circle></g>`, "smil"},
		{`<style>@keyframes pedal{to{transform:rotate(360deg)}}.leg{animation:pedal 1s infinite}</style><use href="#leg" fill="url(#blue)"/>`, "css"},
		{`<rect width="8" height="8"/>`, "static"},
	} {
		r, err := EvaluateAnimation("answer\n```svg\n<svg viewBox=\"0 0 10 10\">" + m.body + "</svg>\n```\nnotes")
		if err != nil || !strings.HasPrefix(r.Document, `<svg xmlns="http://www.w3.org/2000/svg"`) ||
			!strings.HasSuffix(r.Document, "</svg>") || r.Motion != m.motion {
			t.Fatalf("unexpected extraction %#v %v", r, err)
		}
	}
	for _, body := range []string{
		`<script>alert(1)</script>`, `<g onload="oops"/>`, `<image href="file:example"/>`, `<foreignObject/>`,
		`<style>g{fill:url(https://example.com)}</style>`, `<use href="x.svg#link"/>`,
		`<animate attributeName="href" to="x"/>`, `<g>`,
	} {
		if _, err := EvaluateAnimation("<svg>" + body + "</svg>"); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}

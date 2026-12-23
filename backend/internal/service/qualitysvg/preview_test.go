package qualitysvg

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"strings"
	"testing"
)

func TestRebuildPreview(t *testing.T) {
	// The canvas size, paint cascade, line joins, drawing order, all primitive
	// types, and fractional/negative coordinates must survive reconstruction.
	const input = `<?xml version="1.0"?>
<svg width="600" height="400" viewBox="0 0 600 400">
  <!-- private comment -->
  <rect x="-2.50" y="3" width="600" height="390" rx="2" ry="3" fill="#CCEEFF"/>
  <g id="&quot; onload=&quot;no" fill="none" stroke="#ABC" stroke-width="3.50" stroke-linejoin="round">
    <circle cx="150" cy="300" r="70"/>
    <ellipse cy="300" cx="4.30e2" rx="70" ry="70"/>
    <g stroke="Gold">
      <line x1="150" y1="300" x2="240" y2="220" stroke-linecap="round"/>
      <polyline points="240,220 380,220 430,300"/>
    </g>
  </g>
  <ellipse cx="260" cy="150" rx="85" ry="54" fill="#ddd"/>
  <circle cx="345" cy="84" r="31"/>
  <polygon points="362,80 469,90 376,114" fill="#e38424"/>
</svg>`
	const want = `<svg xmlns="http://www.w3.org/2000/svg" width="600" height="400" viewBox="0 0 600 400">` +
		`<rect x="-2.5" y="3" width="600" height="390" rx="2" ry="3" fill="#cceeff"></rect>` +
		`<g fill="none" stroke="#abc" stroke-width="3.5" stroke-linejoin="round">` +
		`<circle cx="150" cy="300" r="70"></circle>` +
		`<ellipse cy="300" cx="430" rx="70" ry="70"></ellipse>` +
		`<g stroke="gold"><line x1="150" y1="300" x2="240" y2="220" stroke-linecap="round"></line>` +
		`<polyline points="240 220 380 220 430 300"></polyline></g></g>` +
		`<ellipse cx="260" cy="150" rx="85" ry="54" fill="#ddd"></ellipse>` +
		`<circle cx="345" cy="84" r="31"></circle>` +
		`<polygon points="362 80 469 90 376 114" fill="#e38424"></polygon></svg>`
	r, err := Evaluate(input)
	if err != nil || r.SVG != want || r.Score != 100 {
		t.Fatalf("got %q, score %d, error %v", r.SVG, r.Score, err)
	}
	var doc struct {
		XMLName xml.Name `xml:"http://www.w3.org/2000/svg svg"`
	}
	if err := xml.Unmarshal([]byte(r.SVG), &doc); err != nil {
		t.Fatal(err)
	}
	again, err := Evaluate(r.SVG)
	if err != nil || again.SVG != r.SVG || again.Score != r.Score {
		t.Fatal("the normalized image should be stable on re-evaluation")
	}
	payload, err := json.Marshal(r)
	if err != nil || strings.Contains(strings.ToLower(string(payload)), "svg") {
		t.Fatal("score JSON must not include preview")
	}
}

func TestRejectActiveOrUnsupportedPreview(t *testing.T) {
	for _, item := range []string{
		`<script>alert(1)</script>`, `<a href="other"/>`, `<image href="data:image/svg+xml,ignored"/>`,
		`<foreignObject/>`, `<style/>`, `<animate/>`, `<use/>`, `<filter/>`, `<path/>`,
		`<g onclick="alert(1)"/>`, `<g onload="error"/>`, `<g xml:base="https://example.com/"/>`,
		`<g xmlns="http://example.com"/>`, `<g xmlns:xlink="http://www.w3.org/1999/xlink"/>`,
		`<g xlink:href="#a"/>`, `<g style="fill: red"/>`, `<g transform="scale(99)"/>`,
		`<g fill="url(#abc)"/>`, `<g stroke="&#117;rl(https://example.com)"/>`,
		`<g fill="red green"/>`, `<g fill="inherit"/>`, `<g fill="currentColor"/>`,
		`<g stroke-linejoin="round;fill:red"/>`, `<g stroke-linecap="&quot; onload=&quot;x"/>`,
		`<g stroke-width="-1"/>`, `<g stroke-width="+Inf"/>`, `<g stroke-width="1e-300"/>`,
		`<line x1="0x1p0"/>`, `<line y2="1_00"/>`, `<g x="1"/>`, `<line points="0 0"/>`,
		`<?xml-stylesheet type="text/css" href="//example.com"?>`,
	} {
		r, err := Evaluate(openSVG + wheels + item + "</svg>")
		if !errors.Is(err, ErrInvalid) || r.SVG != "" {
			t.Errorf("rejected input %q must not produce a preview", item)
		}
	}
}

func TestPreviewSizeLimit(t *testing.T) {
	// Input is under 96 KiB; canonicalizing the exponent expands the data.
	poly := `<polygon points="` + strings.Repeat("1e-6 1e-6 ", 200) + `"/>`
	for _, count := range []int{16, 19} {
		doc := openSVG + wheels + strings.Repeat(poly, count) + "</svg>"
		r, err := Evaluate(doc)
		if count == 16 {
			if err != nil || len(r.SVG) < 55000 || len(r.SVG) > 64<<10 {
				t.Fatalf("expected valid preview under cap; got %d bytes, %v", len(r.SVG), err)
			}
		} else if !errors.Is(err, ErrInvalid) || r.SVG != "" {
			t.Fatal("must not return oversized preview or partial XML")
		}
	}
}

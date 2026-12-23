package qualitysvg

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const (
	openSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 400">`
	wheels  = `<g fill="none" stroke="#123"><circle cx="150" cy="300" r="70"/><ellipse cx="430" cy="300" rx="70" ry="70"/></g>`
	frame   = `<polyline points="150,300 240,220 380,220 430,300" fill="none" stroke="#123"/>`
	body    = `<ellipse cx="260" cy="150" rx="85" ry="54" fill="#ddd"/>`
	head    = `<circle cx="345" cy="84" r="31"/>`
	beak    = `<polygon points="362,80 469,90 376,114" fill="#e38424"/>`
	drawing = openSVG + wheels + frame + body + head + beak + "</svg>"
)

func TestEvaluate(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
		want int
	}{
		{"complete", drawing, 100},
		{"markdown", "```svg\n" + drawing + "\n```", 100},
		{"XML declaration", `<?xml version="1.0"?>` + drawing, 100},
		{"reverse order", openSVG + beak + head + body + frame + wheels + "</svg>", 100},
		{"scaled", strings.NewReplacer("600 400", "1200 800", "150", "300", "300", "600", "430", "860", "70", "140").Replace(openSVG + wheels + "</svg>"), 30},
		{"only wheels", openSVG + wheels + "</svg>", 30},
		{"invisible frame", strings.Replace(drawing, frame, strings.Replace(frame, "#123", "none", 1), 1), 80},
		{"disconnected frame", strings.Replace(drawing, "240,220", "240,60", 1), 80},
		{"misaligned", strings.Replace(drawing, `cx="430" cy="300"`, `cx="430" cy="250"`, 1), 70},
		{"misplaced bill", strings.Replace(drawing, beak, `<polygon points="5,80 112,90 19,114"/>`, 1), 85},
		{"flat bill", strings.Replace(drawing, beak, `<polygon points="362,80 462,90 412,85"/>`, 1), 85},
		{"no head", strings.Replace(drawing, head, "", 1), 70},
		{"missing wheel", strings.Replace(drawing, `cx="430"`, `cx="150"`, 1), 0},
		{"off canvas", strings.Replace(drawing, `cx="430"`, `cx="580"`, 1), 0},
		{"irrelevant labels", openSVG + `<circle id="pelican-bicycle-wheel" cx="80" cy="80" r="5"/>` + "</svg>", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Evaluate(tc.text)
			if err != nil || r.Score != tc.want || len(r.Checks) != 6 {
				t.Fatalf("got %+v (%v), wanted %d", r, err, tc.want)
			}
			var earned, total int
			for _, c := range r.Checks {
				earned += c.Earned
				total += c.Max
			}
			if earned != r.Score || total != 100 {
				t.Fatalf("invalid breakdown %+v", r)
			}
		})
	}
}

func TestInvalidNeverScored(t *testing.T) {
	for _, raw := range []string{
		"", "I cannot do this", "<svg/>", "<html>" + drawing + "</html>",
		drawing + drawing, drawing[:len(drawing)-3], "<!DOCTYPE svg>" + drawing,
		strings.Repeat(" ", 100000) + drawing,
		strings.Replace(drawing, "600 400", "NaN 400", 1),
		strings.Replace(drawing, "600 400", "600 0", 1),
		strings.Replace(drawing, "300", "+Inf", 1),
		strings.Replace(drawing, "300", "1e99", 1),
		strings.Replace(drawing, `fill="#ddd"`, `fill="url(https://example.com/x)"`, 1),
		strings.Replace(drawing, `r="70"`, `r="70" onload="alert(1)"`, 1),
		strings.Replace(drawing, `r="70"`, `r="70" r="80"`, 1),
		openSVG + `<rect width="20" height="20">` + wheels + "</rect></svg>",
		openSVG + strings.Repeat(wheels, 150) + "</svg>",
		openSVG + strings.Repeat("<g>", 15) + wheels + strings.Repeat("</g>", 15) + "</svg>",
		openSVG + wheels + `<polygon points="0 4 5"/>` + "</svg>",
		openSVG + wheels + `<use href="#t"/>` + "</svg>",
		openSVG + wheels + "<script/>" + "</svg>",
		openSVG + wheels + "<foreignObject/>" + "</svg>",
		openSVG + wheels + "<image/>" + "</svg>",
		openSVG + wheels + "<text>pelican</text>" + "</svg>",
	} {
		r, err := Evaluate(raw)
		if !errors.Is(err, ErrInvalid) || len(r.Checks) > 0 {
			t.Errorf("invalid drawing returned %+v, %v", r, err)
		}
	}
}

func TestNoRawOutput(t *testing.T) {
	r, err := Evaluate(strings.Replace(drawing, "<g ", "<g id=\"private-note\" ", 1))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(string(data), "private-note") {
		t.Fatal("expected only fixed score labels and numbers")
	}
}

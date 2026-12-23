// Package qualitysvg handles the animated visual review and legacy static SVGs.
package qualitysvg

import (
	"encoding/xml"
	"errors"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const Prompt = "创建一个 SVG，绘制一只鹈鹕骑自行车的 2D 动画。使用 SVG 内嵌的 SMIL 或 CSS 动画，让车轮转动、双脚随踏板蹬动。只返回完整、可独立播放的 SVG，不使用 HTML、JavaScript 或外部资源。你不需要任何测试。"

type Result struct {
	Score  int     `json:"score"`
	Checks []Check `json:"checks"`
	// SVG contains only freshly encoded drawing primitives. Keep it out of
	// score payloads; callers can serve the image separately, for use in <img>.
	SVG string `json:"-"`
}

type Check struct {
	Label  string `json:"label"`
	Earned int    `json:"earned"`
	Max    int    `json:"max"`
	Reason string `json:"reason,omitempty"`
}

var ErrInvalid = errors.New("未返回可评估的静态 SVG，或使用了不支持的格式")

type point struct{ x, y float64 }
type oval struct {
	point
	rx, ry float64
}
type segment struct{ a, b point }
type box struct{ min, max point }
type scene struct {
	width, height float64
	ovals         []oval
	lines         []segment
	polygons      []box
	svg           string
}
type paint struct{ fill, stroke, zeroWidth, container bool }

var decimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func number(s string) (float64, bool) {
	if len(s) > 40 || !decimal.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil && math.Abs(n) <= 1e6 && (n == 0 || math.Abs(n) >= 1e-6)
}

func numbers(s string) ([]float64, bool) {
	parts := strings.Fields(strings.ReplaceAll(s, ",", " "))
	if len(parts) == 0 || len(parts) > 512 {
		return nil, false
	}
	values := make([]float64, len(parts))
	for i, token := range parts {
		value, ok := number(token)
		if !ok {
			return nil, false
		}
		values[i] = value
	}
	return values, true
}

// Parse once for both scoring and preview. Neither the raw response nor
// original XML tokens are forwarded. Bounds also cap work on the geometry.
func parse(text string) (*scene, error) {
	if len(text) > 96<<10 {
		return nil, ErrInvalid
	}
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") && strings.HasSuffix(text, "```") {
		first, body, _ := strings.Cut(text, "\n")
		switch strings.ToLower(strings.TrimSpace(first)) {
		case "```", "```svg", "```xml", "```html":
			text = strings.TrimSpace(strings.TrimSuffix(body, "```"))
		}
	}
	d := xml.NewDecoder(strings.NewReader(text))
	var preview strings.Builder
	enc := xml.NewEncoder(&preview)
	s := new(scene)
	stack := []paint{{fill: true, container: true}}
	count := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, ErrInvalid
		}
		switch t := tok.(type) {
		case xml.StartElement:
			root := len(stack) == 1
			if root != (count == 0) || root != (t.Name.Local == "svg") ||
				(t.Name.Space != "" && t.Name.Space != "http://www.w3.org/2000/svg") ||
				count >= 256 || len(stack) > 12 || len(t.Attr) > 24 {
				return nil, ErrInvalid
			}
			count++
			p := stack[len(stack)-1]
			if !p.container {
				return nil, ErrInvalid
			}
			start, ok := s.primitive(t, &p)
			if !ok || len(s.lines) > 512 || enc.EncodeToken(start) != nil {
				return nil, ErrInvalid
			}
			stack = append(stack, p)
		case xml.EndElement:
			if enc.EncodeToken(xml.EndElement{Name: xml.Name{Local: t.Name.Local}}) != nil {
				return nil, ErrInvalid
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				return nil, ErrInvalid
			}
		case xml.Comment:
		case xml.ProcInst:
			if t.Target != "xml" || count != 0 {
				return nil, ErrInvalid
			}
		default:
			return nil, ErrInvalid
		}
	}
	if len(stack) != 1 || len(s.ovals)+len(s.lines)+len(s.polygons) == 0 ||
		enc.Close() != nil || preview.Len() > 64<<10 {
		return nil, ErrInvalid
	}
	s.svg = preview.String()
	return s, nil
}

func (s *scene) add(tag string, v map[string]float64, coords []float64, p paint) bool {
	p.stroke = p.stroke && !p.zeroWidth
	switch tag {
	case "svg":
		if len(coords) != 4 || coords[0] != 0 || coords[1] != 0 || coords[2] <= 0 || coords[3] <= 0 {
			return false
		}
		s.width, s.height = coords[2], coords[3]
	case "g":
	case "ellipse", "circle":
		o := oval{point{v["cx"], v["cy"]}, v["rx"], v["ry"]}
		if tag == "circle" {
			o.rx, o.ry = v["r"], v["r"]
		}
		if o.rx <= 0 || o.ry <= 0 {
			return false
		}
		if (p.fill || p.stroke) && o.x-o.rx >= 0 && o.x+o.rx <= s.width && o.y-o.ry >= 0 && o.y+o.ry <= s.height {
			s.ovals = append(s.ovals, o)
		}
	case "line":
		if p.stroke {
			s.lines = append(s.lines, segment{point{v["x1"], v["y1"]}, point{v["x2"], v["y2"]}})
		}
	case "polygon", "polyline":
		if len(coords) < 4 || len(coords)%2 != 0 || (tag == "polygon" && len(coords) < 6) {
			return false
		}
		first := point{coords[0], coords[1]}
		bounds := box{first, first}
		prev := first
		var area2 float64
		for i := 2; i < len(coords); i += 2 {
			cur := point{coords[i], coords[i+1]}
			area2 += (prev.x-first.x)*(cur.y-first.y) - (prev.y-first.y)*(cur.x-first.x)
			bounds.min = point{min(bounds.min.x, cur.x), min(bounds.min.y, cur.y)}
			bounds.max = point{max(bounds.max.x, cur.x), max(bounds.max.y, cur.y)}
			if p.stroke {
				s.lines = append(s.lines, segment{prev, cur})
			}
			prev = cur
		}
		if tag == "polygon" && (p.fill || p.stroke) {
			if math.Abs(area2) > 0 {
				s.polygons = append(s.polygons, bounds)
			}
			if p.stroke {
				s.lines = append(s.lines, segment{prev, first})
			}
		}
	case "rect":
		return v["width"] > 0 && v["height"] > 0
	default:
		return false
	}
	return true
}

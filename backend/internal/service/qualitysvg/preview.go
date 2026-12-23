package qualitysvg

import (
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
)

// The preview is a small drawing language, not a general-purpose SVG sanitizer.
// Each numeric attribute is valid only on its own element. Groups pass down
// paint but cannot create new viewports or reference other elements.
var geometry = map[string]string{
	"svg":      "width height",
	"g":        "",
	"circle":   "cx cy r",
	"ellipse":  "cx cy rx ry",
	"line":     "x1 y1 x2 y2",
	"polyline": "",
	"polygon":  "",
	"rect":     "x y width height rx ry",
}

var hexColor = regexp.MustCompile(`^#[a-f0-9]{3}(?:[a-f0-9]{3})?$`)

// Allow fixed named colors as a convenience for models that miss the hex
// instruction. No color functions, CSS variables, URL paints or context paint.
const palette = "none transparent black white silver gray grey maroon red purple fuchsia green lime olive yellow navy blue teal aqua orange pink gold brown coral salmon tomato cyan magenta skyblue lightblue lightskyblue royalblue steelblue lightgray lightgrey darkgray darkgrey darkblue darkgreen darkorange ivory beige tan whitesmoke"

func member(list, value string) bool {
	return value != "" && !strings.Contains(value, " ") && strings.Contains(" "+list+" ", " "+value+" ")
}

func formatNumber(n float64) string {
	return strconv.FormatFloat(n, 'f', -1, 64)
}

func (s *scene) primitive(input xml.StartElement, p *paint) (xml.StartElement, bool) {
	tag := input.Name.Local
	attrs, allowed := geometry[tag]
	if !allowed {
		return xml.StartElement{}, false
	}
	p.container = tag == "svg" || tag == "g"
	out := xml.StartElement{Name: xml.Name{Local: tag}}
	set := func(k, v string) {
		out.Attr = append(out.Attr, xml.Attr{Name: xml.Name{Local: k}, Value: v})
	}
	if tag == "svg" {
		set("xmlns", "http://www.w3.org/2000/svg")
	}
	seen := make(map[string]bool)
	values := make(map[string]float64)
	var coords []float64
	for _, a := range input.Attr {
		k, v := a.Name.Local, strings.TrimSpace(a.Value)
		if a.Name.Space != "" || seen[k] {
			return out, false
		}
		seen[k] = true
		switch k {
		case "xmlns":
			if tag != "svg" || v != "http://www.w3.org/2000/svg" {
				return out, false
			}
			continue
		case "id":
			// Not needed for drawing. References are prohibited.
			continue
		case "viewBox", "points":
			if k == "viewBox" && tag != "svg" || k == "points" && tag != "polyline" && tag != "polygon" {
				return out, false
			}
			var ok bool
			coords, ok = numbers(v)
			if !ok {
				return out, false
			}
			list := make([]string, len(coords))
			for i, n := range coords {
				list[i] = formatNumber(n)
			}
			v = strings.Join(list, " ")
		case "fill", "stroke":
			v = strings.ToLower(v)
			if !hexColor.MatchString(v) && !member(palette, v) {
				return out, false
			}
			visible := v != "none" && v != "transparent"
			if k == "fill" {
				p.fill = visible
			} else {
				p.stroke = visible
			}
		case "stroke-linecap":
			if !member("butt round square", v) {
				return out, false
			}
		case "stroke-linejoin":
			if !member("miter round bevel", v) {
				return out, false
			}
		default:
			if k != "stroke-width" && !member(attrs, k) {
				return out, false
			}
			n, ok := number(v)
			if !ok {
				return out, false
			}
			switch k {
			case "width", "height":
				if n <= 0 || tag == "svg" && n > 4096 {
					return out, false
				}
			case "stroke-width":
				if n < 0 {
					return out, false
				}
				p.zeroWidth = n == 0
			case "rx", "ry":
				if n < 0 {
					return out, false
				}
			}
			values[k] = n
			v = formatNumber(n)
		}
		set(k, v)
	}
	return out, s.add(tag, values, coords, *p)
}

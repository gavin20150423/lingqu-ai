package qualitysvg

import (
	"encoding/xml"
	"errors"
	"regexp"
	"strings"
)

// Legacy HTML previews keep their original, separate sandboxed viewer.
const HTMLPrefix = "pelican-html-v1\n"

type Animation struct {
	Document string
	Motion   string
}

var (
	svgStart      = regexp.MustCompile(`<svg(?:\s|>)`)
	localResource = regexp.MustCompile(`(?i)url\(\s*['"]?#[^)'"\s]+['"]?\s*\)`)
	anyResource   = regexp.MustCompile(`(?i)url\s*\(`)
	errAnimation  = errors.New("未收到完整的独立 SVG，或包含脚本、外部资源等不支持的内容")
)

func safeSVGValue(value string) bool {
	lower := strings.ToLower(value)
	return !strings.Contains(lower, "@import") && !strings.Contains(lower, "javascript:") &&
		!strings.Contains(lower, "data:") && !strings.Contains(lower, "\\") &&
		!anyResource.MatchString(localResource.ReplaceAllString(lower, ""))
}

// Extract a single SVG, including fenced XML answers. Only data-image previews
// and the isolated renderer may consume the validated bytes, never inline HTML.
// No part of the visual score depends on XML tag counts.
func EvaluateAnimation(reply string) (Animation, error) {
	if _, after, ok := strings.Cut(reply, "</think>"); ok {
		reply = after
	}
	start := svgStart.FindStringIndex(reply)
	if start == nil {
		return Animation{}, errAnimation
	}
	doc := reply[start[0]:]
	if len(doc) > 2<<20 {
		return Animation{}, errors.New("SVG 超过 2 MiB 预览容量，未评分")
	}
	dec := xml.NewDecoder(strings.NewReader(doc))
	depth, elements := 0, 0
	motion := "static"
	inStyle := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return Animation{}, errAnimation
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			elements++
			if depth > 96 || elements > 20000 || len(el.Attr) > 128 ||
				(el.Name.Space != "" && el.Name.Space != "http://www.w3.org/2000/svg") {
				return Animation{}, errAnimation
			}
			switch strings.ToLower(el.Name.Local) {
			case "script", "foreignobject", "a", "image", "feimage", "audio", "video", "iframe", "object", "embed", "handler", "listener":
				return Animation{}, errAnimation
			case "style":
				inStyle = true
			case "animate", "animatetransform", "animatemotion", "animatecolor", "set":
				motion = "smil"
			}
			for _, attr := range el.Attr {
				key := strings.ToLower(attr.Name.Local)
				value := strings.TrimSpace(attr.Value)
				if strings.HasPrefix(key, "on") || key == "src" || key == "base" || (key == "xmlns" && value == "") ||
					(key == "href" && !strings.HasPrefix(value, "#")) ||
					(key == "attributename" && unsafeAnimationTarget(value)) ||
					!safeSVGValue(value) {
					return Animation{}, errAnimation
				}
			}
		case xml.EndElement:
			depth--
			if el.Name.Local == "style" {
				inStyle = false
			}
			if depth == 0 {
				src := doc[:dec.InputOffset()]
				if el.Name.Space == "" {
					src = `<svg xmlns="http://www.w3.org/2000/svg"` + src[4:]
				}
				return Animation{Document: src, Motion: motion}, nil
			}
		case xml.CharData:
			if inStyle {
				css := string(el)
				if !safeSVGValue(css) {
					return Animation{}, errAnimation
				}
				if motion == "static" && strings.Contains(css, "keyframes") {
					motion = "css"
				}
			}
		case xml.ProcInst, xml.Directive:
			return Animation{}, errAnimation
		}
	}
}

func unsafeAnimationTarget(name string) bool {
	attr := strings.ToLower(name)
	return strings.Contains(attr, "href") || strings.HasPrefix(attr, "on") || attr == "src" || attr == "xml:base"
}

package qualitysvg

import "math"

func (p point) near(q point, radius float64) bool {
	return math.Hypot(p.x-q.x, p.y-q.y) <= radius
}

// Find the largest pair of distinct, roughly circular wheels in the lower
// half. Spokes, hubs and concentric rim decorations cannot form a pair.
func (s *scene) wheels() (left, right oval) {
	isWheel := func(o oval) bool {
		return o.y >= .5*s.height && o.rx >= .08*s.height && o.rx <= .29*s.height &&
			o.ry >= .75*o.rx && o.ry <= 1.25*o.rx
	}
	for _, a := range s.ovals {
		if !isWheel(a) {
			continue
		}
		for _, b := range s.ovals {
			if !isWheel(b) {
				continue
			}
			if a.x+a.rx > b.x-b.rx || b.x-a.x < .25*s.width || b.x-a.x > .83*s.width {
				continue
			}
			if a.rx+b.rx > left.rx+right.rx {
				left, right = a, b
			}
		}
	}
	return
}

// Trace connected frame segments from a hub, allowing small gaps in hand-
// placed joints. Keep paths within the bike area so a border does not count.
func (s *scene) frame(a, b oval, radius float64) bool {
	nodes := []point{a.point}
	used := make([]bool, len(s.lines))
	apex, connected := false, false
	for i := 0; i < len(nodes); i++ {
		for j, edge := range s.lines {
			if used[j] {
				continue
			}
			next := edge.b
			if !edge.a.near(nodes[i], radius*.22) {
				if !edge.b.near(nodes[i], radius*.22) {
					continue
				}
				next = edge.a
			}
			if next.x < a.x-radius*.3 || next.x > b.x+radius*.3 ||
				next.y < min(a.y, b.y)-2*radius || next.y > max(a.y, b.y)+radius*.5 {
				continue
			}
			used[j] = true
			nodes = append(nodes, next)
			connected = connected || next.near(b.point, radius*.22)
			apex = apex || (next.x > a.x && next.x < b.x && next.y < min(a.y, b.y)-.5*radius)
		}
	}
	return apex && connected
}

// Evaluate only geometry. Bad or unsupported input has no numeric verdict and
// must stay out of historical baselines. Only reconstructed geometry is shown.
func Evaluate(text string) (Result, error) {
	s, err := parse(text)
	if err != nil {
		return Result{}, err
	}
	a, b := s.wheels()
	pair := b.rx > 0
	r := (a.rx + b.rx) / 2
	aligned := pair && math.Abs(a.y-b.y) <= .25*r && math.Abs(a.rx-b.rx) <= .2*r && math.Abs(a.ry-b.ry) <= .2*r
	body, head, beak := false, false, false
	if pair {
		for _, torso := range s.ovals {
			if torso.x <= a.x || torso.x >= b.x || torso.y+torso.ry > min(a.y, b.y)-.25*r ||
				torso.rx < .5*r || torso.rx > 1.9*r || torso.ry < .4*r || torso.ry > 1.6*r {
				continue
			}
			body = true
			for _, h := range s.ovals {
				if h.x <= torso.x || h.x > torso.x+2*torso.rx || h.y >= torso.y-.4*torso.ry || h.y < torso.y-3*r ||
					h.rx < .15*r || h.rx > .86*torso.rx || h.ry < .15*r || h.ry > .85*r {
					continue
				}
				head = true
				for _, bill := range s.polygons {
					w, height := bill.max.x-bill.min.x, bill.max.y-bill.min.y
					if w >= 1.25*h.rx && w > 1.6*height && height > .1*h.ry && bill.max.x <= s.width &&
						bill.min.x >= h.x-.6*h.rx && bill.min.x <= h.x+1.2*h.rx &&
						bill.min.y <= h.y+h.ry && bill.max.y >= h.y-.8*h.ry {
						beak = true
					}
				}
			}
		}
	}
	result := Result{SVG: s.svg}
	add := func(label string, max int, passed bool) {
		c := Check{Label: label, Max: max}
		if passed {
			c.Earned = max
			result.Score += max
		}
		result.Checks = append(result.Checks, c)
	}
	add("两轮大小与间距", 20, pair)
	add("车轮等大且对齐", 10, aligned)
	add("车架连接两轮轴", 20, pair && s.frame(a, b, r))
	add("车架上方主体", 20, body)
	add("头部相对位置", 15, head)
	add("长喙轮廓与位置", 15, beak)
	return result, nil
}

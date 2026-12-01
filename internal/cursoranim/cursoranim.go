// Package cursoranim 实现类 Zed / Neovide 风格的纯 GPU 平滑光标动效与拖尾插件：
//   - zed（默认）：弹性插值顺滑跟随 + 四边形渐隐光带拖尾（Neovide / Zed smear-cursor 风格）；
//   - comet：柔和流星光晕尾迹；
//   - spark：光标跳跃时洒落轻盈主题色星尘粒子；
//   - cat（Animal 彩蛋）：光标快速跳转时留下淡雅可爱的小猫爪印渐隐尾迹。
//
// 仅在光标运动或拖尾尚未完全消散时请求 AnimationFrame，静止时零 CPU/GPU 额外开销。
package cursoranim

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// Style 表示光标动效的视觉风格。
const (
	StyleZed   = "zed"
	StyleComet = "comet"
	StyleSpark = "spark"
	StyleCat   = "cat"
)

// Options 控制单帧光标动效的开关、风格、强度与主题色。
type Options struct {
	Enabled  bool
	Style    string
	Strength float32 // 0.4 ~ 1.8，默认 1.0
	Color    ui.Color
}

type trailSegment struct {
	x0, y0, h0 float32
	x1, y1, h1 float32
	age        float32
	maxAge     float32
}

type particle struct {
	x, y   float32
	vx, vy float32
	size   float32
	age    float32
	maxAge float32
	isPaw  bool
}

// Tracker 维护单个编辑标签页的光标插值位置与拖尾粒子状态。
type Tracker struct {
	initialized bool
	lastOff     int
	curX        float32
	curY        float32
	curH        float32
	tailX       float32
	tailY       float32
	tailH       float32
	targetX     float32
	targetY     float32
	targetH     float32
	lastTick    time.Time
	segments    []trailSegment
	particles   []particle
	rngState    uint32
}

// NewTracker 创建一个新的光标动效追踪器。
func NewTracker() *Tracker {
	return &Tracker{rngState: 0x9e3779b9}
}

// Reset 重置追踪状态（如切换文档时调用，避免跨文档闪烁残影）。
func (t *Tracker) Reset() {
	if t == nil {
		return
	}
	t.initialized = false
	t.segments = nil
	t.particles = nil
}

// Update 根据最新光标矩形推进物理插值与拖尾生命周期，返回是否仍需要请求下一帧动画。
func (t *Tracker) Update(now time.Time, off int, caret ui.Rect, valid bool, opts Options) bool {
	if t == nil || !opts.Enabled || !valid || caret.H <= 0 {
		if t != nil {
			t.initialized = false
			t.segments = nil
			t.particles = nil
		}
		return false
	}

	strength := opts.Strength
	if strength < 0.4 {
		strength = 0.4
	} else if strength > 1.8 {
		strength = 1.8
	}

	if !t.initialized {
		t.initialized = true
		t.lastOff = off
		t.curX, t.curY, t.curH = caret.X, caret.Y, caret.H
		t.tailX, t.tailY, t.tailH = caret.X, caret.Y, caret.H
		t.targetX, t.targetY, t.targetH = caret.X, caret.Y, caret.H
		t.lastTick = now
		return false
	}

	dt := float32(now.Sub(t.lastTick).Seconds())
	t.lastTick = now
	if dt <= 0 || dt > 0.12 {
		dt = 1.0 / 60.0
	}

	// 检测目标光标是否发生跳跃（移动距离 > 2px）
	dx := caret.X - t.targetX
	dy := caret.Y - t.targetY
	jumpDist := float32(math.Hypot(float64(dx), float64(dy)))
	if jumpDist > 2.0 {
		// 忽略超大瞬移（如滚动整屏超过 900px）以免划出刺眼长斜线
		if jumpDist < 900 {
			dur := (0.14 + min(0.14, jumpDist/1400.0)) * (0.75 + 0.35*strength)
			t.segments = append(t.segments, trailSegment{
				x0:     t.curX,
				y0:     t.curY,
				h0:     t.curH,
				x1:     caret.X,
				y1:     caret.Y,
				h1:     caret.H,
				age:    0,
				maxAge: dur,
			})
			if len(t.segments) > 12 {
				t.segments = t.segments[len(t.segments)-12:]
			}

			switch opts.Style {
			case StyleSpark:
				t.spawnSparks(t.curX, t.curY+t.curH*0.5, caret.X, caret.Y+caret.H*0.5, strength)
			case StyleCat:
				if jumpDist >= 10 {
					t.spawnPaws(t.curX, t.curY+t.curH*0.55, caret.X, caret.Y+caret.H*0.55, strength)
				}
			}
		} else {
			t.curX, t.curY, t.curH = caret.X, caret.Y, caret.H
			t.tailX, t.tailY, t.tailH = caret.X, caret.Y, caret.H
		}
		t.targetX, t.targetY, t.targetH = caret.X, caret.Y, caret.H
		t.lastOff = off
	}

	// 双速指数阻尼平滑插值：头部迅速到位，尾部稍慢一步，形成丝滑的 Zed/Neovide 弹性拖尾
	headSpeed := float32(28.0) / (0.7 + 0.3*strength)
	tailSpeed := float32(14.5) / (0.65 + 0.35*strength)
	headAlpha := 1.0 - float32(math.Exp(float64(-headSpeed*dt)))
	tailAlpha := 1.0 - float32(math.Exp(float64(-tailSpeed*dt)))

	t.curX += (t.targetX - t.curX) * headAlpha
	t.curY += (t.targetY - t.curY) * headAlpha
	t.curH += (t.targetH - t.curH) * headAlpha

	t.tailX += (t.targetX - t.tailX) * tailAlpha
	t.tailY += (t.targetY - t.tailY) * tailAlpha
	t.tailH += (t.targetH - t.tailH) * tailAlpha

	// 推进拖尾片段生命周期
	keptSegs := t.segments[:0]
	for _, seg := range t.segments {
		seg.age += dt
		if seg.age < seg.maxAge {
			keptSegs = append(keptSegs, seg)
		}
	}
	t.segments = keptSegs

	// 推进粒子 / 猫爪印生命周期
	keptParts := t.particles[:0]
	for _, pt := range t.particles {
		pt.age += dt
		if pt.age < pt.maxAge {
			if !pt.isPaw {
				pt.x += pt.vx * dt
				pt.y += pt.vy * dt
				pt.vx *= 0.92
				pt.vy *= 0.92
			}
			keptParts = append(keptParts, pt)
		}
	}
	t.particles = keptParts

	remHead := float32(math.Hypot(float64(t.targetX-t.curX), float64(t.targetY-t.curY)))
	remTail := float32(math.Hypot(float64(t.targetX-t.tailX), float64(t.targetY-t.tailY)))
	if remHead < 0.35 && remTail < 0.45 && len(t.segments) == 0 && len(t.particles) == 0 {
		t.curX, t.curY, t.curH = t.targetX, t.targetY, t.targetH
		t.tailX, t.tailY, t.tailH = t.targetX, t.targetY, t.targetH
		return false
	}
	return true
}

// Paint 在编辑器前景层绘制 Zed 风格平滑光标拖尾与动效（origin 为编辑器相对画布左上角偏移）。
func (t *Tracker) Paint(p *ui.Painter, originX, originY float32, opts Options) {
	if t == nil || !opts.Enabled || !t.initialized {
		return
	}
	col := opts.Color
	if col.A == 0 {
		col = ui.Hex("#2563EB")
	}
	strength := opts.Strength
	if strength < 0.4 {
		strength = 0.4
	} else if strength > 1.8 {
		strength = 1.8
	}

	style := opts.Style
	if style == "" {
		style = StyleZed
	}

	// 1. 实时弹性拖尾主体（连接 tail -> cur 的平滑梯形光带）
	dx := t.curX - t.tailX
	dy := t.curY - t.tailY
	dist := float32(math.Hypot(float64(dx), float64(dy)))
	if dist > 0.8 {
		alpha := min(float32(0.50), (0.22+dist/260.0)*0.42*strength)
		if style == StyleComet {
			alpha = min(float32(0.62), alpha*1.35)
		}
		paintSmearQuad(p,
			originX+t.tailX, originY+t.tailY, t.tailH,
			originX+t.curX, originY+t.curY, t.curH,
			col.Alpha(alpha),
		)
		// 运动时的顺滑光标核心高亮条
		coreW := float32(2.4)
		if style == StyleComet {
			coreW = 3.2
		}
		p.Fill(ui.Rect{
			X: originX + t.curX - coreW*0.3,
			Y: originY + t.curY,
			W: coreW,
			H: t.curH,
		}, col.Alpha(min(float32(0.85), 0.55*strength)), 1.2)
	}

	// 2. 历史运动轨迹渐隐光带（连续按键/上下跳行时呈现丝滑弧线残影）
	for _, seg := range t.segments {
		prog := seg.age / seg.maxAge
		fade := (1.0 - prog) * (1.0 - prog)
		if fade <= 0.01 {
			continue
		}
		switch style {
		case StyleComet:
			// 多层柔和光晕点阵
			steps := 5
			for i := 0; i < steps; i++ {
				u := float32(i+1) / float32(steps)
				px := originX + seg.x0 + (seg.x1-seg.x0)*u
				py := originY + seg.y0 + (seg.y1-seg.y0)*u + (seg.h0+(seg.h1-seg.h0)*u)*0.5
				r := (2.2 + 2.6*u) * strength * (1.0 - prog*0.5)
				a := fade * u * 0.24 * strength
				p.Fill(ui.Rect{X: px - r, Y: py - r, W: r * 2, H: r * 2}, col.Alpha(min(float32(0.45), a)), r)
			}
		default:
			a := fade * 0.24 * strength
			if style == StyleCat {
				a *= 0.45
			}
			paintSmearQuad(p,
				originX+seg.x0, originY+seg.y0, seg.h0,
				originX+seg.x1, originY+seg.y1, seg.h1,
				col.Alpha(min(float32(0.42), a)),
			)
		}
	}

	// 3. 星尘粒子 / 萌宠猫爪印
	for _, pt := range t.particles {
		prog := pt.age / pt.maxAge
		fade := 1.0 - prog
		if fade <= 0.01 {
			continue
		}
		px := originX + pt.x
		py := originY + pt.y
		if pt.isPaw {
			paintMiniPaw(p, px, py, pt.size, col.Alpha(fade*0.58))
		} else {
			r := pt.size * (0.45 + 0.55*fade)
			p.Fill(ui.Rect{X: px - r, Y: py - r, W: r * 2, H: r * 2}, col.Alpha(fade*0.65), r)
		}
	}
}

func paintSmearQuad(p *ui.Painter, x0, y0, h0, x1, y1, h1 float32, col ui.Color) {
	if col.A == 0 {
		return
	}
	w := float32(2.2)
	// 从旧光标中心线向新光标展开，尾部略收窄呈现 Zed 标志性流线感
	shrink := h0 * 0.14
	var path ui.Path
	path.MoveTo(x0, y0+shrink).
		LineTo(x1+w, y1).
		LineTo(x1+w, y1+h1).
		LineTo(x0, y0+h0-shrink).
		Close()
	p.FillPath(&path, col)
}

func paintMiniPaw(p *ui.Painter, cx, cy, sz float32, col ui.Color) {
	if col.A == 0 {
		return
	}
	// 主肉垫
	padR := sz * 0.48
	p.Fill(ui.Rect{X: cx - padR, Y: cy - padR*0.5 + sz*0.16, W: padR * 2, H: padR * 1.5}, col, padR)
	// 三个小指垫
	toeR := sz * 0.24
	offsets := [][2]float32{
		{-sz * 0.46, -sz * 0.34},
		{0, -sz * 0.52},
		{sz * 0.46, -sz * 0.34},
	}
	for _, o := range offsets {
		p.Fill(ui.Rect{X: cx + o[0] - toeR, Y: cy + o[1] - toeR, W: toeR * 2, H: toeR * 2}, col, toeR)
	}
}

func (t *Tracker) spawnSparks(x0, y0, x1, y1, strength float32) {
	count := int(3 + 3*strength)
	if count > 8 {
		count = 8
	}
	for i := 0; i < count; i++ {
		u := float32(i+1) / float32(count+1)
		ang := t.nextRand() * 2 * math.Pi
		spd := 18 + t.nextRand()*36*strength
		t.particles = append(t.particles, particle{
			x:      x0 + (x1-x0)*u,
			y:      y0 + (y1-y0)*u,
			vx:     float32(math.Cos(float64(ang))) * spd,
			vy:     float32(math.Sin(float64(ang))) * spd,
			size:   1.5 + t.nextRand()*1.6,
			age:    0,
			maxAge: 0.24 + t.nextRand()*0.18,
		})
	}
	if len(t.particles) > 48 {
		t.particles = t.particles[len(t.particles)-48:]
	}
}

func (t *Tracker) spawnPaws(x0, y0, x1, y1, strength float32) {
	dist := float32(math.Hypot(float64(x1-x0), float64(y1-y0)))
	steps := int(dist / 36.0)
	if steps < 1 {
		steps = 1
	}
	if steps > 4 {
		steps = 4
	}
	for i := 0; i < steps; i++ {
		u := (float32(i) + 0.5) / float32(steps)
		side := float32(-3.5)
		if i%2 == 1 {
			side = 3.5
		}
		t.particles = append(t.particles, particle{
			x:      x0 + (x1-x0)*u,
			y:      y0 + (y1-y0)*u + side,
			size:   4.6 * (0.8 + 0.2*strength),
			age:    0,
			maxAge: 0.52 * (0.8 + 0.25*strength),
			isPaw:  true,
		})
	}
	if len(t.particles) > 24 {
		t.particles = t.particles[len(t.particles)-24:]
	}
}

func (t *Tracker) nextRand() float32 {
	x := t.rngState
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	t.rngState = x
	return float32(x&0xFFFF) / 65535.0
}

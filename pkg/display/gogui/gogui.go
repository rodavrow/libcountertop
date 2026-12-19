package gogui

import (
	"cmp"
	"context"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"log/slog"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/go-gui-org/go-glyph"

	"github.com/ygelfand/libcountertop/pkg/display/icons"

	"github.com/go-gui-org/go-gui/gui"
	"github.com/go-gui-org/go-gui/gui/shader"
	"github.com/go-gui-org/go-gui/gui/svg"
)

type Sink interface {
	Program(slot int, vs, fs string) error
	Texture(id uint32, w, h, x, y, rw, rh int, pix []byte) error
	Frame(
		rot int,
		clear [4]float32,
		quads []float32,
		runs []uint32,
	) (submitUS, finishUS uint32, err error)
}

const (
	slotSolid    = 0
	slotGlyph    = 1
	slotShadow   = 2
	slotGradient = 3
	slotImage    = 4

	runReplace = 1 << 31
	cutShader  = "countertop:cut"

	quadFloats = 36
	runWords   = 40

	imageIDs = 1 << 24
	memIdle  = 64

	touchWait = time.Second
)

const glyphFS = `
    #version 330
    uniform sampler2D tex;
    in vec2 uv;
    in vec4 color;
    in float params;
    out vec4 frag_color;
    void main() {
        frag_color = vec4(color.rgb, color.a * texture(tex, uv).a);
    }
`

const gradientFS = `
    #version 330
    uniform mat4 tm2;
    in vec2 uv;
    in vec4 color;
    in float params;
    in vec4 stop12;
    in vec4 stop34;
    in vec4 axis;
    in vec4 meta;
    out vec4 frag_color;

    vec4 stop(float packed, float rest, out float at) {
        at = floor(rest / 256.0) / 10000.0;
        return vec4(
            mod(packed, 256.0),
            mod(floor(packed / 256.0), 256.0),
            floor(packed / 65536.0),
            mod(rest, 256.0)) / 255.0;
    }

    void blend(inout vec4 pre, float t, float from, float at, vec4 c, bool live) {
        float f = clamp((t - from) / max(at - from, 0.0001), 0.0, 1.0);
        vec4 next = vec4(c.rgb * c.a, c.a);
        pre = live ? mix(pre, next, f) : pre;
    }

    void main() {
        float radius = floor(params / 4096.0) / 4.0;
        vec2 half_size = meta.xy;
        int n = int(meta.w);
        vec2 pos = uv * half_size;

        float t = meta.z > 0.5 ? length(pos) / axis.w : dot(uv, axis.zw) * 0.5 + 0.5;
        t = clamp(t, 0.0, 1.0);

        float p0, p1, p2, p3, p4, p5, p6, p7, p8, p9, p10, p11;
        vec4 c0 = stop(stop12.x, stop12.y, p0);
        vec4 c1 = stop(stop12.z, stop12.w, p1);
        vec4 c2 = stop(stop34.x, stop34.y, p2);
        vec4 c3 = stop(stop34.z, stop34.w, p3);
        vec4 c4 = stop(tm2[0].x, tm2[0].y, p4);
        vec4 c5 = stop(tm2[0].z, tm2[0].w, p5);
        vec4 c6 = stop(tm2[1].x, tm2[1].y, p6);
        vec4 c7 = stop(tm2[1].z, tm2[1].w, p7);
        vec4 c8 = stop(tm2[2].x, tm2[2].y, p8);
        vec4 c9 = stop(tm2[2].z, tm2[2].w, p9);
        vec4 c10 = stop(tm2[3].x, tm2[3].y, p10);
        vec4 c11 = stop(tm2[3].z, tm2[3].w, p11);

        vec4 pre = vec4(c0.rgb * c0.a, c0.a);
        blend(pre, t, p0, p1, c1, n > 1);
        blend(pre, t, p1, p2, c2, n > 2);
        blend(pre, t, p2, p3, c3, n > 3);
        blend(pre, t, p3, p4, c4, n > 4);
        blend(pre, t, p4, p5, c5, n > 5);
        blend(pre, t, p5, p6, c6, n > 6);
        blend(pre, t, p6, p7, c7, n > 7);
        blend(pre, t, p7, p8, c8, n > 8);
        blend(pre, t, p8, p9, c9, n > 9);
        blend(pre, t, p9, p10, c10, n > 10);
        blend(pre, t, p10, p11, c11, n > 11);

        vec3 rgb = pre.rgb / max(pre.a, 0.0001);
        rgb += (fract(52.9829189 * fract(dot(gl_FragCoord.xy, vec2(0.06711056, 0.00583715)))) - 0.5) / 255.0;

        float alpha = color.a * pre.a;
        if (radius > 0.0) {
            vec2 q = abs(pos) - half_size + vec2(radius);
            float d = length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - radius;
            d = d / max(length(vec2(dFdx(d), dFdy(d))), 0.001);
            alpha *= 1.0 - smoothstep(-0.59, 0.59, d);
        }
        frag_color = vec4(rgb, alpha);
    }
`

type Stats struct {
	Quads, Runs, Bytes int
	Layout, Encode     time.Duration
	Send               time.Duration
	SubmitUS, FinishUS uint32
}

type Renderer struct {
	sink    Sink
	textSys *glyph.TextSystem
	back    *glyphBack

	quads []float32
	runs  []uint32
	slot  uint32
	tex   uint32
	clip  [4]uint32
	open  bool
	rot   int
	spin  glyph.AffineTransform

	clear  *gui.Color
	events chan gui.Event
	wake   chan struct{}

	images    map[string]picture
	mem       map[string]memPicture
	memGen    uint64
	live      map[string]uint32
	free      []uint32
	frame     uint64
	nextImage uint32
	norm      []gui.GradientStop
	sampled   []gui.GradientStop

	still map[uint64][2]float32
}

type picture struct {
	id uint32
	ok bool
}

type memPicture struct {
	id     uint32
	serial uint64
	seen   uint64
}

func New(sink Sink, w *gui.Window) (*Renderer, error) {
	if err := sink.Program(slotSolid, shader.VsGLSL, shader.FsGLSL); err != nil {
		return nil, err
	}
	if err := sink.Program(slotGlyph, shader.VsGLSL, glyphFS); err != nil {
		return nil, err
	}
	if err := sink.Program(slotShadow, shader.VsShadowGLSL, shader.FsShadowGLSL); err != nil {
		return nil, err
	}
	if err := sink.Program(slotGradient, shader.VsGradientGLSL, gradientFS); err != nil {
		return nil, err
	}
	if err := sink.Program(slotImage, shader.VsGLSL, shader.FsImageClipGLSL); err != nil {
		return nil, err
	}
	r := &Renderer{
		sink:   sink,
		images: map[string]picture{},
		mem:    map[string]memPicture{},
		live:   map[string]uint32{},
		events: make(chan gui.Event, 256),
		wake:   make(chan struct{}, 1),
		still:  map[uint64][2]float32{},
	}
	r.back = &glyphBack{r: r, textures: map[glyph.TextureID]*page{}}
	if err := os.Setenv("XDG_DATA_DIRS", "/system"); err != nil {
		slog.Warn("gogui: system fonts", "err", err)
	}
	ts, err := glyph.NewTextSystem(r.back)
	if err != nil {
		return nil, fmt.Errorf("gogui: text system: %w", err)
	}
	if data := gui.IconFontData; len(data) > 0 {
		if err := ts.AddFontBytes(data); err != nil {
			slog.Warn("gogui: icon font", "err", err)
		}
	}
	if err := ts.AddFontBytes(icons.MDI); err != nil {
		slog.Warn("gogui: material design icons", "err", err)
	}
	gui.LoadAppFonts(ts, "gogui")
	r.textSys = ts
	w.SetTextMeasurer(&measurer{ts: ts})
	w.SetSvgParser(svg.New())
	return r, nil
}

// Close frees the text system, which removes the temp files backing its in-memory fonts. Call it
// once the window is done: nothing may render or measure text after.
func (r *Renderer) Close() {
	if r.textSys == nil {
		return
	}
	r.textSys.Free()
	r.textSys = nil
}

func (r *Renderer) SetRotation(quarterTurns int) { r.rot = quarterTurns & 3 }

func (r *Renderer) SetClear(c *gui.Color) { r.clear = c }

type Phase int

const (
	Began Phase = iota
	Moved
	Ended
	Cancelled
)

var phases = [...]gui.EventType{
	gui.EventTouchesBegan,
	gui.EventTouchesMoved,
	gui.EventTouchesEnded,
	gui.EventTouchesCancelled,
}

func (r *Renderer) Touch(p Phase, id uint64, x, y float32) {
	slog.Debug("touch in", "phase", int(p), "x", int(x), "y", int(y))
	if p < Began || p > Cancelled {
		return
	}
	switch p {
	case Began:
		r.still[id] = [2]float32{x, y}
	case Moved:
		if down, ok := r.still[id]; ok {
			dx, dy := x-down[0], y-down[1]
			slop := gui.CurrentTheme().Cfg.TextStyleDef.Size
			if dx*dx+dy*dy <= slop*slop {
				return
			}
			delete(r.still, id)
		}
	default:
		delete(r.still, id)
	}
	e := gui.Event{Type: phases[p], NumTouches: 1}
	e.Touches[0] = gui.TouchPoint{
		Identifier: id,
		PosX:       x,
		PosY:       y,
		ToolType:   gui.TouchToolFinger,
		Changed:    true,
	}
	if p == Moved {
		select {
		case r.events <- e:
		default:
		}
		return
	}
	select {
	case r.events <- e:
	case <-time.After(touchWait):
	}
}

func (r *Renderer) Type(ch rune) { r.queue(gui.Event{Type: gui.EventChar, CharCode: uint32(ch)}) }

func (r *Renderer) Press(k gui.KeyCode) {
	r.queue(gui.Event{Type: gui.EventKeyDown, KeyCode: k})
	r.queue(gui.Event{Type: gui.EventKeyUp, KeyCode: k})
}

func (r *Renderer) queue(e gui.Event) {
	select {
	case r.events <- e:
	default:
	}
	r.poke()
}

func (r *Renderer) poke() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Renderer) Run(ctx context.Context, w *gui.Window) error {
	if w.Config.OnInit != nil {
		w.Config.OnInit(w)
	}
	w.SetWakeMainFn(r.poke)
	for {
		for drained := false; !drained; {
			select {
			case e := <-r.events:
				w.EventFn(&e)
			default:
				drained = true
			}
		}
		if w.FrameFn() {
			w.Lock()
			_, err := r.draw(w)
			w.Unlock()
			if err != nil {
				return err
			}
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case e := <-r.events:
			w.EventFn(&e)
		case <-r.wake:
		}
	}
}

func (r *Renderer) run(slot, tex uint32) { r.runWith(slot, tex, nil, nil) }

func (r *Renderer) runWith(slot, tex uint32, tm, tm2 *[16]float32) {
	if tm == nil && r.open && r.slot == slot && r.tex == tex {
		return
	}
	r.slot, r.tex, r.open = slot, tex, tm == nil
	first := uint32(len(r.quads) / quadFloats)
	r.runs = append(r.runs, slot, tex, r.clip[0], r.clip[1], r.clip[2], r.clip[3], first, 0)
	for _, m := range []*[16]float32{tm, tm2} {
		for i := range 16 {
			var v float32
			if m != nil {
				v = m[i]
			}
			r.runs = append(r.runs, math.Float32bits(v))
		}
	}
}

func (r *Renderer) shadow(c *gui.RenderCmd) {
	x, y := c.X+c.OffsetX, c.Y+c.OffsetY
	expand := c.BlurRadius*1.5 + c.Spread
	tm := identityTM()
	tm[12], tm[13], tm[14] = c.OffsetX, c.OffsetY, c.Spread
	r.runWith(slotShadow, 0, &tm, nil)
	v := buildQuad(
		x-expand,
		y-expand,
		c.W+2*expand,
		c.H+2*expand,
		c.Color,
		c.Radius+c.Spread,
		c.BlurRadius,
	)
	r.push(&v)
}

func (r *Renderer) gradient(c *gui.RenderCmd) {
	if c.Gradient == nil || len(c.Gradient.Stops) == 0 || c.W <= 0 || c.H <= 0 {
		return
	}
	stops := gui.NormalizeGradientStopsInto(c.Gradient.Stops, &r.norm, &r.sampled)
	if len(stops) == 0 {
		return
	}
	if r.banded(c, stops) {
		return
	}
	tm, tm2 := packGradientUniforms(c.Gradient, stops, c.W, c.H)
	r.runWith(slotGradient, 0, &tm, &tm2)
	v := buildQuad(c.X, c.Y, c.W, c.H, gui.White, c.Radius, 0)
	r.push(&v)
}

func (r *Renderer) banded(c *gui.RenderCmd, stops []gui.GradientStop) bool {
	dx, dy := gui.GradientDir(c.Gradient, c.W, c.H)
	if c.Radius > 0 || c.Gradient.Type != gui.GradientLinear {
		return false
	}
	vertical := abs32(dx) < 1e-3 && abs32(abs32(dy)-1) < 1e-3
	horizontal := abs32(dy) < 1e-3 && abs32(abs32(dx)-1) < 1e-3
	if !vertical && !horizontal {
		return false
	}
	for i := 1; i < len(stops); i++ {
		if stops[i].Pos > stops[i-1].Pos && stops[i].Color != stops[i-1].Color {
			return false
		}
	}
	band := func(from, to float32, col gui.Color) {
		if to <= from {
			return
		}
		reversed := (vertical && dy < 0) || (horizontal && dx < 0)
		if reversed {
			from, to = 1-to, 1-from
		}
		if vertical {
			r.quad(c.X, c.Y+from*c.H, c.W, (to-from)*c.H, col, 0, 0)
			return
		}
		r.quad(c.X+from*c.W, c.Y, (to-from)*c.W, c.H, col, 0, 0)
	}
	band(0, stops[0].Pos, stops[0].Color)
	for i := 1; i < len(stops); i++ {
		band(stops[i-1].Pos, stops[i].Pos, stops[i-1].Color)
	}
	last := stops[len(stops)-1]
	band(last.Pos, 1, last.Color)
	return true
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func (r *Renderer) imageID() uint32 {
	if n := len(r.free); n > 0 {
		id := r.free[n-1]
		r.free = r.free[:n-1]
		return id
	}
	r.nextImage++
	return imageIDs + r.nextImage
}

func (r *Renderer) memPicture(src string) picture {
	mi, ok := gui.LookupImage(src)
	m, cached := r.mem[src]
	if !ok {
		if cached {
			r.dropMem(src, m)
		}
		return picture{}
	}
	m.seen = r.frame
	if cached && m.serial == mi.Serial {
		r.mem[src] = m
		return picture{id: m.id, ok: true}
	}
	if !cached {
		m.id = r.imageID()
	}
	if err := r.sink.Texture(m.id, mi.W, mi.H, 0, 0, mi.W, mi.H, mi.Pix); err != nil {
		r.dropMem(src, m)
		return picture{}
	}
	m.serial = mi.Serial
	r.mem[src] = m
	return picture{id: m.id, ok: true}
}

func (r *Renderer) dropMem(src string, m memPicture) {
	delete(r.mem, src)
	r.free = append(r.free, m.id)
}

func (r *Renderer) sweepMem() {
	if gen := gui.ImageRegistryGen(); gen != r.memGen {
		r.memGen = gen
		for src, m := range r.mem {
			if s, ok := gui.ImageSerial(src); !ok || s != m.serial {
				r.dropMem(src, m)
			}
		}
	}
	var idle []string
	for src, m := range r.mem {
		if m.seen != r.frame {
			idle = append(idle, src)
		}
	}
	if len(idle) <= memIdle {
		return
	}
	slices.SortFunc(
		idle,
		func(a, b string) int { return cmp.Compare(r.mem[a].seen, r.mem[b].seen) },
	)
	for _, src := range idle[:len(idle)-memIdle] {
		r.dropMem(src, r.mem[src])
	}
}

func (r *Renderer) picture(path string) picture {
	if strings.HasPrefix(path, livePrefix) {
		return r.livePicture(path)
	}
	if strings.HasPrefix(path, "mem:") {
		return r.memPicture(path)
	}
	if p, ok := r.images[path]; ok {
		return p
	}
	p := picture{}
	if f, err := os.Open(path); err == nil {
		src, _, err := image.Decode(f)
		f.Close()
		if err == nil {
			b := src.Bounds()
			nrgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
			draw.Draw(nrgba, nrgba.Bounds(), src, b.Min, draw.Src)
			id := r.imageID()
			if err := r.sink.Texture(
				id,
				b.Dx(),
				b.Dy(),
				0,
				0,
				b.Dx(),
				b.Dy(),
				nrgba.Pix,
			); err != nil {
				r.free = append(r.free, id)
			} else {
				p = picture{id: id, ok: true}
			}
		}
	}
	r.images[path] = p
	return p
}

func (r *Renderer) image(c *gui.RenderCmd) {
	p := r.picture(c.Resource)
	if !p.ok {
		return
	}
	if c.Color.A > 0 {
		r.quad(c.X, c.Y, c.W, c.H, c.Color, 0, 0)
	}
	r.run(slotImage, p.id)
	v := buildQuad(c.X, c.Y, c.W, c.H, gui.White.WithOpacity(c.Opacity), c.ClipRadius, 0)
	r.push(&v)
}

func (r *Renderer) push(v *[4]vertex) {
	for _, p := range v {
		r.quads = append(r.quads, p.X, p.Y, p.Z, p.U, p.V, p.R, p.G, p.B, p.A)
	}
	r.runs[len(r.runs)-runWords+7]++
}

func (r *Renderer) text(c *gui.RenderCmd) {
	if len(c.Text) == 0 {
		return
	}
	cfg := textConfigFromRender(c)
	if r.spin == (glyph.AffineTransform{}) {
		_ = r.textSys.DrawText(c.X, c.Y, c.Text, cfg)
		return
	}
	l, err := r.textSys.LayoutTextCached(c.Text, cfg)
	if err != nil {
		return
	}
	r.textSys.DrawLayoutTransformed(l, 0, 0, r.spin.Multiply(glyph.AffineTranslation(c.X, c.Y)))
}

func (r *Renderer) quad(x, y, w, h float32, c gui.Color, radius, thickness float32) {
	r.run(slotSolid, 0)
	v := buildQuad(x, y, w, h, c, radius, thickness)
	r.push(&v)
}

func Cut() *gui.Shader { return &gui.Shader{GLSL: cutShader} }

func (r *Renderer) cut(x, y, w, h float32) {
	r.run(slotSolid|runReplace, 0)
	v := buildQuad(x, y, w, h, gui.Color{}, 0, 0)
	r.push(&v)
}

func (r *Renderer) setClip(x, y, w, h float32) {
	cx, cy, cw, ch := clipRect(x, y, w, h)
	r.clip = [4]uint32{
		uint32(max(cx, 0)),
		uint32(max(cy, 0)),
		uint32(max(cw, 0)),
		uint32(max(ch, 0)),
	}
	r.open = false
}

func (r *Renderer) line(c *gui.RenderCmd) {
	dx, dy := c.OffsetX-c.X, c.OffsetY-c.Y
	length := float32(math.Hypot(float64(dx), float64(dy)))
	if length < 0.001 {
		return
	}
	thick := max(c.Thickness, 1)
	nx, ny := -dy/length*thick*0.5, dx/length*thick*0.5
	cr, cg, cb, ca := normColor(c.Color.R, c.Color.G, c.Color.B, c.Color.A)
	r.run(slotSolid, 0)
	v := [4]vertex{
		{X: c.X + nx, Y: c.Y + ny, U: -1, V: -1, R: cr, G: cg, B: cb, A: ca},
		{X: c.OffsetX + nx, Y: c.OffsetY + ny, U: 1, V: -1, R: cr, G: cg, B: cb, A: ca},
		{X: c.OffsetX - nx, Y: c.OffsetY - ny, U: 1, V: 1, R: cr, G: cg, B: cb, A: ca},
		{X: c.X - nx, Y: c.Y - ny, U: -1, V: 1, R: cr, G: cg, B: cb, A: ca},
	}
	r.push(&v)
}

const maxTriangleFloats = 1_200_000

func (r *Renderer) triangles(c *gui.RenderCmd) {
	if c.IsClipMask || len(c.Triangles) == 0 || len(c.Triangles)%6 != 0 ||
		len(c.Triangles) > maxTriangleFloats {
		return
	}
	n := len(c.Triangles) / 2
	colored := len(c.VertexColors) == n
	scale := float32(1)
	if c.HasVertexAlpha {
		scale = max(0, min(c.VertexAlphaScale, 1))
	}
	var sinA, cosA float64
	if c.RotAngle != 0 {
		sinA, cosA = math.Sincos(float64(c.RotAngle) * math.Pi / 180)
	}
	at := func(i int) vertex {
		x, y := c.Triangles[i*2], c.Triangles[i*2+1]
		if c.HasXform {
			x, y = x*c.ScaleX+c.TransX, y*c.ScaleY+c.TransY
		}
		if c.RotAngle != 0 {
			dx, dy := float64(x-c.RotCX), float64(y-c.RotCY)
			x, y = c.RotCX+float32(dx*cosA-dy*sinA), c.RotCY+float32(dx*sinA+dy*cosA)
		}
		col := c.Color
		if colored {
			col = c.VertexColors[i]
			if c.HasVertexAlpha {
				col.A = uint8(float32(col.A) * scale)
			}
		}
		cr, cg, cb, ca := normColor(col.R, col.G, col.B, col.A)
		return vertex{X: c.X + x*c.Scale, Y: c.Y + y*c.Scale, R: cr, G: cg, B: cb, A: ca}
	}
	r.run(slotSolid, 0)
	for i := 0; i < n; i += 3 {
		third := at(i + 2)
		v := [4]vertex{at(i), at(i + 1), third, third}
		r.push(&v)
	}
}

func (r *Renderer) Render(w *gui.Window) (Stats, error) {
	t0 := time.Now()
	w.SetHeadlessRender(true)
	w.TestRender(nil)
	st, err := r.draw(w)
	st.Layout = time.Since(t0) - st.Encode - st.Send
	return st, err
}

func (r *Renderer) draw(w *gui.Window) (Stats, error) {
	cmds := w.Renderers()
	t1 := time.Now()

	r.quads, r.runs = r.quads[:0], r.runs[:0]
	r.clip, r.open, r.spin = [4]uint32{}, false, glyph.AffineTransform{}
	r.frame++

	for i := range cmds {
		c := &cmds[i]
		switch c.Kind {
		case gui.RenderClip:
			r.setClip(c.X, c.Y, c.W, c.H)
		case gui.RenderRect:
			if c.Fill {
				r.quad(c.X, c.Y, c.W, c.H, c.Color, c.Radius, 0)
			}
		case gui.RenderStrokeRect:
			r.quad(c.X, c.Y, c.W, c.H, c.Color, c.Radius, c.Thickness)
		case gui.RenderCircle:
			if c.Fill && c.Radius > 0 {
				r.quad(c.X-c.Radius, c.Y-c.Radius, 2*c.Radius, 2*c.Radius, c.Color, c.Radius, 0)
			}
		case gui.RenderLine:
			r.line(c)
		case gui.RenderShadow:
			r.shadow(c)
		case gui.RenderGradient:
			r.gradient(c)
		case gui.RenderImage:
			r.image(c)
		case gui.RenderSvg:
			r.triangles(c)
		case gui.RenderCustomShader:
			if c.Shader != nil && c.Shader.GLSL == cutShader {
				r.cut(c.X, c.Y, c.W, c.H)
			}
		case gui.RenderRotateBegin:
			r.spin = glyph.AffineRotationAround(c.RotAngle*math.Pi/180, c.RotCX, c.RotCY)
		case gui.RenderRotateEnd:
			r.spin = glyph.AffineTransform{}
		case gui.RenderText:
			r.text(c)
		case gui.RenderLayout, gui.RenderLayoutPlaced:
			if c.LayoutPtr != nil {
				r.textSys.DrawLayout(*c.LayoutPtr, c.X, c.Y)
			}
		}
	}
	r.textSys.Commit()
	r.sweepMem()
	t2 := time.Now()

	bg := w.FrameBackground()
	if r.clear != nil {
		bg = *r.clear
	}
	clear := [4]float32{
		float32(bg.R) / 255,
		float32(bg.G) / 255,
		float32(bg.B) / 255,
		float32(bg.A) / 255,
	}
	sub, fin, err := r.sink.Frame(r.rot, clear, r.quads, r.runs)
	return Stats{
		Quads: len(r.quads) / quadFloats,
		Runs:  len(r.runs) / runWords,
		Bytes: len(
			r.quads,
		)*4 + len(
			r.runs,
		)*4,
		Encode:   t2.Sub(t1),
		Send:     time.Since(t2),
		SubmitUS: sub,
		FinishUS: fin,
	}, err
}

type page struct {
	id   uint32
	w, h int
}

type glyphBack struct {
	r        *Renderer
	textures map[glyph.TextureID]*page
	next     glyph.TextureID
}

func (b *glyphBack) NewTexture(width, height int) glyph.TextureID {
	b.next++
	b.textures[b.next] = &page{id: uint32(b.next), w: width, h: height}
	_ = b.r.sink.Texture(uint32(b.next), width, height, 0, 0, 0, 0, nil)
	return b.next
}

func (b *glyphBack) UpdateTexture(id glyph.TextureID, data []byte) {
	if p := b.textures[id]; p != nil && len(data) >= p.w*p.h*4 {
		_ = b.r.sink.Texture(p.id, p.w, p.h, 0, 0, p.w, p.h, data[:p.w*p.h*4])
	}
}

func (b *glyphBack) UpdateTextureRect(id glyph.TextureID, data []byte, srcStride, _, y, _, h int) {
	p := b.textures[id]
	if p == nil || h <= 0 || srcStride != p.w*4 {
		return
	}
	y = max(y, 0)
	h = min(h, p.h-y)
	if h <= 0 || len(data) < (y+h)*srcStride {
		return
	}
	_ = b.r.sink.Texture(p.id, p.w, p.h, 0, y, p.w, h, data[y*srcStride:(y+h)*srcStride])
}

func (b *glyphBack) DeleteTexture(id glyph.TextureID) { delete(b.textures, id) }

func (b *glyphBack) DrawTexturedQuad(id glyph.TextureID, src, dst glyph.Rect, c glyph.Color) {
	b.DrawTexturedQuadTransformed(id, src, dst, c, glyph.AffineTransform{XX: 1, YY: 1})
}

func (b *glyphBack) DrawFilledRect(dst glyph.Rect, c glyph.Color) {
	b.r.quad(dst.X, dst.Y, dst.Width, dst.Height, gui.Color{R: c.R, G: c.G, B: c.B, A: c.A}, 0, 0)
}

func (b *glyphBack) DrawTexturedQuadTransformed(
	id glyph.TextureID,
	src, dst glyph.Rect,
	c glyph.Color,
	t glyph.AffineTransform,
) {
	p := b.textures[id]
	if p == nil {
		return
	}
	cr, cg, cb, ca := normColor(c.R, c.G, c.B, c.A)
	tw, th := float32(p.w), float32(p.h)
	u0, v0 := src.X/tw, src.Y/th
	u1, v1 := (src.X+src.Width)/tw, (src.Y+src.Height)/th
	x0, y0, x1, y1 := dst.X, dst.Y, dst.X+dst.Width, dst.Y+dst.Height
	b.r.run(slotGlyph, p.id)
	v := [4]vertex{
		{X: x0, Y: y0, U: u0, V: v0, R: cr, G: cg, B: cb, A: ca},
		{X: x1, Y: y0, U: u1, V: v0, R: cr, G: cg, B: cb, A: ca},
		{X: x1, Y: y1, U: u1, V: v1, R: cr, G: cg, B: cb, A: ca},
		{X: x0, Y: y1, U: u0, V: v1, R: cr, G: cg, B: cb, A: ca},
	}
	for i := range v {
		v[i].X, v[i].Y = t.Apply(v[i].X, v[i].Y)
	}
	b.r.push(&v)
}

func (b *glyphBack) DPIScale() float32 { return 1 }

var _ glyph.RectTextureUpdater = (*glyphBack)(nil)

type measurer struct{ ts *glyph.TextSystem }

func cfg(s gui.TextStyle) glyph.TextConfig { return styleToGlyphConfig(s) }

func (m *measurer) TextWidth(text string, s gui.TextStyle) float32 {
	w, _ := m.ts.TextWidth(text, cfg(s))
	return w
}

func (m *measurer) TextHeight(text string, s gui.TextStyle) float32 {
	h, _ := m.ts.TextHeight(text, cfg(s))
	return h
}

func (m *measurer) TextInkBounds(text string, s gui.TextStyle) (gui.InkBounds, bool) {
	r, ok := m.ts.InkBounds(text, cfg(s))
	if !ok {
		return gui.InkBounds{}, false
	}
	return gui.InkBounds{X: r.X, Y: r.Y, Width: r.Width, Height: r.Height}, true
}

func (m *measurer) FontHeight(s gui.TextStyle) float32 {
	h, err := m.ts.FontHeight(cfg(s))
	if err != nil {
		return s.Size * 1.4
	}
	return h
}

func (m *measurer) FontAscent(s gui.TextStyle) float32 {
	f, err := m.ts.FontMetrics(cfg(s))
	if err != nil {
		return s.Size * 0.8
	}
	return f.Ascender
}

func (m *measurer) LayoutText(text string, s gui.TextStyle, wrap float32) (glyph.Layout, error) {
	c := cfg(s)
	if wrap > 0 {
		c.Block.Width, c.Block.Wrap = wrap, glyph.WrapWord
	} else if wrap < 0 {
		c.Block.Width, c.Block.Wrap = -wrap, glyph.WrapNone
	}
	return m.ts.LayoutText(text, c)
}

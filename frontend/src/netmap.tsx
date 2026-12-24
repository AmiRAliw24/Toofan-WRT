import type { ComponentChildren } from 'preact';
import { useEffect, useRef } from 'preact/hooks';
import { Building2, Globe, Lock, Server as ServerIcon } from 'lucide-preact';
import type { Device, Overview } from './api';
import { L, lang, num, rate } from './i18n';
import { CountryChip } from './icons';
import { prefersReducedMotion } from './ui';
import { useAway } from './pageart';
import { TypeIcon } from './devicerow';

/**
 * loop runs draw about 30 times a second while the canvas can be seen, and
 * not at all in a hidden tab, off screen, or for people who asked for less
 * motion (they get one still picture per change instead). It sleeps between
 * frames: a callback on every screen refresh, even one that draws nothing,
 * makes the browser prepare a whole frame.
 */
function loop(canvas: HTMLCanvasElement, draw: (dt: number) => void): { stop: () => void; once: () => void } {
  let raf = 0, timer = 0, last = 0, seen = true, running = false;
  const still = prefersReducedMotion();
  const tick = (now: number) => {
    draw(last ? Math.min(0.1, (now - last) / 1000) : 0);
    last = now;
    timer = window.setTimeout(() => { raf = requestAnimationFrame(tick); }, 24);
  };
  const sync = () => {
    const run = seen && !document.hidden && !still;
    if (run === running) return;
    running = run;
    clearTimeout(timer);
    cancelAnimationFrame(raf);
    if (run) { last = 0; raf = requestAnimationFrame(tick); }
  };
  const io = typeof IntersectionObserver === 'function'
    ? new IntersectionObserver((e) => { seen = e[e.length - 1].isIntersecting; sync(); }) : null;
  io?.observe(canvas);
  document.addEventListener('visibilitychange', sync);
  sync();
  return {
    once: () => { if (!running) draw(0); },
    stop: () => { seen = false; sync(); io?.disconnect(); document.removeEventListener('visibilitychange', sync); },
  };
}

/**
 * fitter sizes the canvas to its box in real pixels. The box is measured
 * only when it changed: asking for it on every frame would make the browser
 * lay the whole page out 30 times a second.
 */
function fitter(canvas: HTMLCanvasElement, ctx: CanvasRenderingContext2D) {
  const size = { w: 0, h: 0 };
  const fit = () => {
    size.w = canvas.clientWidth;
    size.h = canvas.clientHeight;
    const k = Math.min(1.5, window.devicePixelRatio || 1);
    canvas.width = Math.round(size.w * k);
    canvas.height = Math.round(size.h * k);
    ctx.setTransform(k, 0, 0, k, 0, 0);
  };
  return { size, fit };
}

const inks = ['--chart-1', '--chart-2', '--ok', '--danger-strong', '--border-strong', '--primary'] as const;
type Ink = Record<(typeof inks)[number], string>;
function readInks(): Ink {
  const cs = getComputedStyle(document.documentElement);
  return Object.fromEntries(inks.map((k) => [k, cs.getPropertyValue(k).trim() || '#888'])) as Ink;
}

const rateText = (b: number) => { const r = rate(b); return r.v + ' ' + r.u; };

type P = [number, number];
type Curve = [P, P, P, P];
/** wire is one cable of the map: what it joins, how busy it is. */
interface Wire { a: string; b: string; down: number; up: number; ok: boolean; tunnel?: boolean }
/** Phases live across updates, so packets never jump when the rate changes. */
interface Flow { d: number; u: number; dn: number; un: number }

function at(c: Curve, t: number): P {
  const s = 1 - t;
  const a = s * s * s, b = 3 * s * s * t, d = 3 * s * t * t, e = t * t * t;
  return [a * c[0][0] + b * c[1][0] + d * c[2][0] + e * c[3][0], a * c[0][1] + b * c[1][1] + d * c[2][1] + e * c[3][1]];
}

/** packets: how many are on a cable at this rate; it grows with every tenfold. */
const packets = (bps: number) => (bps < 2000 ? 0 : Math.min(8, 1 + Math.log10(bps / 2000) * 2));
const speed = (bps: number) => 0.22 + Math.min(0.4, Math.log10(1 + bps / 1e4) * 0.13);

/** RouterArt: the box itself. Its lights show the real state of the line. */
export function RouterArt(p: { wan: boolean; wifi?: boolean; vpn: 'on' | 'busy' | 'off'; blink?: string }) {
  return (
    <svg class="rt" viewBox="0 0 160 118" aria-hidden="true" focusable="false" style={p.blink ? ({ '--blink': p.blink } as any) : undefined}>
      <g class="rt-waves" fill="none" stroke="var(--primary)" stroke-width="2.6" stroke-linecap="round">
        <path class="w1" d="M69 26a15.500 15.500 0 0 1 22 0" />
        <path class="w2" d="M61 17a27 27 0 0 1 38 0" />
        <path class="w3" d="M53 8a38 38 0 0 1 54 0" />
      </g>
      <g class="rt-ant" stroke-linecap="round">
        <path d="M34 68L25 24" /><path d="M126 68l9-44" /><path d="M80 66V36" />
      </g>
      <circle class="rt-tip" cx="25" cy="23" r="3.6" /><circle class="rt-tip" cx="135" cy="23" r="3.6" /><circle class="rt-tip" cx="80" cy="35" r="3.6" />
      <rect class="rt-foot" x="34" y="100" width="18" height="7" rx="3" /><rect class="rt-foot" x="108" y="100" width="18" height="7" rx="3" />
      <rect class="rt-body" data-n="case" x="14" y="64" width="132" height="39" rx="12" />
      <path class="rt-shine" d="M26 65.500h108" />
      <g class="rt-vents"><path d="M106 78h26M106 84h26M106 90h18" /></g>
      <circle class="led on" cx="32" cy="84" r="4" />
      <circle class={'led ' + (p.wan ? 'on blink' : 'bad')} cx="48" cy="84" r="4" />
      <circle class={'led ' + (p.wifi === false ? '' : 'on blink b2')} cx="64" cy="84" r="4" />
      <circle class={'led vpn ' + (p.vpn === 'on' ? 'on' : p.vpn === 'busy' ? 'busy' : '')} cx="80" cy="84" r="4" />
    </svg>
  );
}

function Node(p: { id: string; cls?: string; icon: ComponentChildren; title: string; sub: ComponentChildren; state: 'ok' | 'bad' | 'off' }) {
  return (
    <div class={'nm-node ' + p.state + (p.cls ? ' ' + p.cls : '')} data-n={p.id}>
      <span class="nm-ic">{p.icon}</span>
      <div class="nm-tx">
        <div class="nm-t truncate" dir="auto">{p.title}</div>
        <div class="nm-s">{p.sub}</div>
      </div>
    </div>
  );
}

/**
 * NetMap: the home network as it is right now. Devices, the router, the
 * operator, and the two ways out (Iran and the world, in a tunnel when it
 * is up). The packets are the measured traffic: more and faster ones on a
 * busier cable, blue coming in and orange going out. Past the operator the
 * router can't tell which way a byte went, so those two cables pace their
 * packets by the measured ping instead.
 */
export function NetMap({ o }: { o: Overview }) {
  const box = useRef<HTMLDivElement>(null);
  const cv = useRef<HTMLCanvasElement>(null);
  const bg = useRef<HTMLCanvasElement>(null); // the cables, drawn only when they change
  const wires = useRef<Wire[]>([]);
  const redraw = useRef<() => void>(() => {});
  const up = o.wan.up;
  const connected = o.proxy.mode === 'connected';
  // The busiest four, each in a place of its own: sorted by traffic they
  // would swap places every couple of seconds.
  const devs: Device[] = o.top.slice(0, 4).sort((a, b) => (a.mac < b.mac ? -1 : 1));
  const extOk = o.quality.ext >= 0, domOk = o.quality.dom >= 0;
  const moving = o.wan.rxBps + o.wan.txBps;
  useAway(box);

  const pace = (ms: number) => (ms < 0 ? 0 : 4e5 / Math.max(1, ms / 40));
  wires.current = [
    ...devs.map((d, i) => ({ a: 'd' + i, b: 'router', down: d.downBps, up: d.upBps, ok: !d.blocked })),
    { a: 'router', b: 'isp', down: up ? o.wan.rxBps : 0, up: up ? o.wan.txBps : 0, ok: up, tunnel: connected },
    { a: 'isp', b: 'dom', down: moving > 2000 ? pace(o.quality.dom) : 0, up: moving > 2000 ? pace(o.quality.dom) / 8 : 0, ok: domOk },
    { a: 'isp', b: 'ext', down: moving > 2000 ? pace(o.quality.ext) : 0, up: moving > 2000 ? pace(o.quality.ext) / 8 : 0, ok: extOk, tunnel: connected },
  ];

  useEffect(() => {
    const el = box.current, canvas = cv.current, ctx = canvas?.getContext('2d');
    const back = bg.current, bctx = back?.getContext('2d');
    if (!el || !canvas || !ctx || !back || !bctx) return;
    let curves = new Map<string, Curve>();
    let ink = readInks();
    const flows = new Map<string, Flow>();
    const { size, fit } = fitter(canvas, ctx);
    const under = fitter(back, bctx);

    const measure = () => {
      fit();
      const base = canvas.getBoundingClientRect();
      // A 4K layout is zoomed: rects are in screen pixels, the canvas isn't.
      const z = base.width / Math.max(1, canvas.clientWidth);
      const rect = new Map<string, { x0: number; y0: number; x1: number; y1: number }>();
      el.querySelectorAll<HTMLElement | SVGElement>('[data-n]').forEach((n) => {
        const r = n.getBoundingClientRect();
        rect.set(n.dataset.n!, { x0: (r.left - base.left) / z, y0: (r.top - base.top) / z, x1: (r.right - base.left) / z, y1: (r.bottom - base.top) / z });
      });
      // On a phone the map is a tree: the operator above the router.
      const R = rect.get('router'), I = rect.get('isp');
      const tree = !!R && !!I && I.y1 <= R.y0;
      // Side by side, cables plug into the case itself (and end just behind
      // its edge): nothing is painted behind the router to hide loose ends.
      const K = rect.get('case');
      const port = K && { x0: K.x0 + 8, x1: K.x1 - 8, y0: K.y0, y1: K.y1 };
      const end = (n: string) => (n === 'router' && !tree && port) || rect.get(n);
      curves = new Map();
      for (const w of wires.current) {
        const A = end(w.a), B = end(w.b);
        if (!A || !B) continue;
        const cx = (r: typeof A) => (r.x0 + r.x1) / 2, cy = (r: typeof A) => (r.y0 + r.y1) / 2;
        let p: P, q: P, c: Curve;
        const gapX = Math.max(B.x0 - A.x1, A.x0 - B.x1);
        if (!tree && gapX > 12) {
          p = [B.x0 > A.x1 ? A.x1 : A.x0, cy(A)];
          q = [B.x0 > A.x1 ? B.x0 : B.x1, cy(B)];
          const m = (p[0] + q[0]) / 2;
          c = [p, [m, p[1]], [m, q[1]], q];
        } else {
          p = [cx(A), B.y0 > A.y1 ? A.y1 : A.y0];
          q = [cx(B), B.y0 > A.y1 ? B.y0 : B.y1];
          const m = (p[1] + q[1]) / 2;
          c = [p, [p[0], m], [q[0], m], q];
        }
        curves.set(w.a + w.b, c);
      }
    };

    const cables = () => {
      under.fit();
      const ctx = bctx;
      ctx.clearRect(0, 0, under.size.w, under.size.h);
      ctx.lineCap = 'round';
      for (const wire of wires.current) {
        const c = curves.get(wire.a + wire.b);
        if (!c) continue;
        const path = () => { ctx.beginPath(); ctx.moveTo(c[0][0], c[0][1]); ctx.bezierCurveTo(c[1][0], c[1][1], c[2][0], c[2][1], c[3][0], c[3][1]); ctx.stroke(); };
        if (wire.tunnel && wire.ok) {
          ctx.globalAlpha = 0.16; ctx.strokeStyle = ink['--ok']; ctx.lineWidth = 16; path();
          ctx.globalAlpha = 0.1; ctx.lineWidth = 24; path();
        }
        ctx.globalAlpha = wire.ok ? 0.9 : 0.75;
        ctx.strokeStyle = wire.ok ? ink['--border-strong'] : ink['--danger-strong'];
        ctx.lineWidth = 2;
        ctx.setLineDash(wire.ok ? [] : [3, 7]);
        path();
      }
    };

    const draw = (dt: number) => {
      const { w, h } = size;
      ctx.clearRect(0, 0, w, h);
      ctx.lineCap = 'round';
      for (const wire of wires.current) {
        const key = wire.a + wire.b;
        const c = curves.get(key);
        if (!c || !wire.ok) continue;
        const f = flows.get(key) || { d: Math.random(), u: Math.random(), dn: 0, un: 0 };
        flows.set(key, f);
        // Counts ease toward the new rate, so a burst builds up and fades.
        // The first frame, and a still picture, take the rate as it is.
        const ease = dt ? Math.min(1, dt * 1.6) : 1;
        f.dn += (packets(wire.down) - f.dn) * ease;
        f.un += (packets(wire.up) - f.un) * ease;
        f.d = (f.d + dt * speed(wire.down)) % 1;
        f.u = (f.u + dt * speed(wire.up)) % 1;
        const lane = (count: number, phase: number, color: string, back: boolean, off: number) => {
          const slots = 8;
          ctx.strokeStyle = color;
          for (let i = 0; i < slots; i++) {
            const a = Math.min(1, count - ((i * 3) % slots)); // fill the slots spread out
            if (a <= 0.02) continue;
            const t0 = (phase + i / slots) % 1;
            const t = back ? 1 - t0 : t0;
            const tail = back ? Math.min(1, t + 0.05) : Math.max(0, t - 0.05);
            const [x, y] = at(c, t), [x2, y2] = at(c, tail);
            const len = Math.hypot(x - x2, y - y2) || 1;
            const nx = (-(y - y2) / len) * off, ny = ((x - x2) / len) * off;
            const edge = Math.min(1, t0 * 8, (1 - t0) * 8);
            ctx.globalAlpha = 0.22 * a * edge; ctx.lineWidth = 8;
            ctx.beginPath(); ctx.moveTo(x + nx, y + ny); ctx.lineTo(x + nx, y + ny); ctx.stroke();
            ctx.globalAlpha = a * edge; ctx.lineWidth = 3.2;
            ctx.beginPath(); ctx.moveTo(x2 + nx, y2 + ny); ctx.lineTo(x + nx, y + ny); ctx.stroke();
          }
        };
        lane(f.dn, f.d, ink['--chart-1'], true, 3.5);  // toward home
        lane(f.un, f.u, ink['--chart-2'], false, 3.5); // toward the world
      }
      ctx.globalAlpha = 1;
    };

    measure();
    cables();
    const l = loop(canvas, draw);
    redraw.current = () => { measure(); cables(); l.once(); };
    const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(redraw.current) : null;
    ro?.observe(el);
    const mo = new MutationObserver(() => { ink = readInks(); redraw.current(); });
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme', 'dir'] });
    l.once();
    return () => { l.stop(); ro?.disconnect(); mo.disconnect(); };
  }, []);

  // Other devices, or a cable that broke or healed: draw the cables anew.
  const shape = devs.map((d) => d.mac).join() + lang.value + wires.current.map((w) => +w.ok + +!!w.tunnel * 2).join('');
  useEffect(() => { redraw.current(); }, [shape]);

  const isp = o.operator?.isp ? (lang.value === 'fa' && o.operator.ispFa ? o.operator.ispFa : o.operator.isp) : L('اپراتور', 'Operator');
  const blink = moving > 1e6 ? '0.28s' : moving > 1e5 ? '0.55s' : moving > 4e3 ? '1.1s' : '2.6s';
  return (
    <div class="netmap" ref={box} role="group" aria-label={L('نقشهٔ زندهٔ شبکه', 'Live network map')}>
      <canvas ref={bg} class="nm-canvas" aria-hidden="true" />
      <canvas ref={cv} class="nm-canvas" aria-hidden="true" />
      <div class="nm-devs">
        {devs.length === 0 && <div class="nm-none small faint">{L('دستگاهی در حال استفاده نیست', 'No device is active')}</div>}
        {devs.map((d, i) => (
          <a class="nm-node nm-dev" href="#/devices" data-n={'d' + i} key={d.mac}>
            <span class="nm-ic"><TypeIcon type={d.type || d.guessType} size={17} /></span>
            <div class="nm-tx">
              <div class="nm-t truncate" dir="auto">{d.name || d.hostname || d.ip}</div>
              <div class="nm-s ltr">{rateText(d.downBps)}</div>
            </div>
          </a>
        ))}
      </div>
      <div class="nm-router" data-n="router">
        <RouterArt wan={up} vpn={connected ? 'on' : ['connecting', 'degraded', 'waiting'].includes(o.proxy.mode) ? 'busy' : 'off'} blink={blink} />
        <div class="nm-t" dir="auto">{o.system.model || L('روتر', 'Router')}</div>
        <div class="nm-s">{L(`${num(o.devices.online)} دستگاه وصل`, `${o.devices.online} devices online`)}</div>
      </div>
      <Node id="isp" cls="nm-isp" icon={<ServerIcon size={18} />} title={isp} state={up ? 'ok' : 'bad'}
        sub={up ? <span class="mono">{o.operator?.ip || o.wan.gateway || '—'}</span> : L('خط قطع است', 'line is down')} />
      <div class="nm-outs">
        <Node id="ext" icon={connected ? <Lock size={17} /> : <Globe size={18} />} title={L('جهان', 'World')} state={extOk ? 'ok' : up ? 'bad' : 'off'} cls={connected ? 'tun' : ''}
          sub={extOk
            ? <span class="nm-exit">{connected && o.exit?.ip && <CountryChip cc={o.exit.countryCode} size={16} />}<span dir="ltr">{num(o.quality.ext)} ms</span></span>
            : L('بدون پاسخ', 'no response')} />
        <Node id="dom" icon={<Building2 size={18} />} title={L('ایران', 'Iran')} state={domOk ? 'ok' : up ? 'bad' : 'off'}
          sub={domOk ? <span dir="ltr">{num(o.quality.dom)} ms</span> : L('بدون پاسخ', 'no response')} />
      </div>
    </div>
  );
}

/**
 * NetField: the backdrop of the login page. A slowly drifting network whose
 * links light up as packets hop from node to node.
 */
export function NetField() {
  const cv = useRef<HTMLCanvasElement>(null);
  useEffect(() => {
    const canvas = cv.current, ctx = canvas?.getContext('2d');
    if (!canvas || !ctx) return;
    let ink = readInks();
    const { size, fit } = fitter(canvas, ctx);
    fit();
    const N = Math.min(46, Math.max(18, Math.round((window.innerWidth * window.innerHeight) / 26000)));
    const pts = Array.from({ length: N }, () => ({ x: Math.random(), y: Math.random(), vx: (Math.random() - 0.5) * 0.012, vy: (Math.random() - 0.5) * 0.012 }));
    const hops = Array.from({ length: 9 }, () => ({ a: 0, b: 0, t: 1, c: 0 }));
    const near = (i: number, w: number, h: number) => {
      const out: number[] = [];
      for (let j = 0; j < N; j++) if (j !== i && Math.hypot((pts[i].x - pts[j].x) * w, (pts[i].y - pts[j].y) * h) < 190) out.push(j);
      return out;
    };
    const l = loop(canvas, (dt) => {
      const { w, h } = size;
      ctx.clearRect(0, 0, w, h);
      for (const p of pts) {
        p.x += p.vx * dt; p.y += p.vy * dt;
        if (p.x < 0 || p.x > 1) p.vx *= -1;
        if (p.y < 0 || p.y > 1) p.vy *= -1;
      }
      ctx.strokeStyle = ink['--primary']; ctx.lineWidth = 1;
      for (let i = 0; i < N; i++) for (let j = i + 1; j < N; j++) {
        const d = Math.hypot((pts[i].x - pts[j].x) * w, (pts[i].y - pts[j].y) * h);
        if (d > 190) continue;
        ctx.globalAlpha = 0.22 * (1 - d / 190);
        ctx.beginPath(); ctx.moveTo(pts[i].x * w, pts[i].y * h); ctx.lineTo(pts[j].x * w, pts[j].y * h); ctx.stroke();
      }
      ctx.fillStyle = ink['--primary'];
      ctx.globalAlpha = 0.5;
      for (const p of pts) { ctx.beginPath(); ctx.arc(p.x * w, p.y * h, 2.2, 0, 7); ctx.fill(); }
      for (const k of hops) {
        k.t += dt * 0.9;
        if (k.t >= 1) {
          const from = k.t < 1.5 && Math.random() < 0.85 ? k.b : Math.floor(Math.random() * N);
          const to = near(from, w, h);
          k.a = from; k.b = to.length ? to[Math.floor(Math.random() * to.length)] : from; k.t = 0; k.c = Math.random() < 0.7 ? 0 : 1;
        }
        const A = pts[k.a], B = pts[k.b];
        const x = (A.x + (B.x - A.x) * k.t) * w, y = (A.y + (B.y - A.y) * k.t) * h;
        ctx.fillStyle = k.c ? ink['--chart-2'] : ink['--chart-1'];
        ctx.globalAlpha = 0.2; ctx.beginPath(); ctx.arc(x, y, 7, 0, 7); ctx.fill();
        ctx.globalAlpha = 0.95; ctx.beginPath(); ctx.arc(x, y, 2.6, 0, 7); ctx.fill();
      }
      ctx.globalAlpha = 1;
    });
    const refit = () => { fit(); l.once(); };
    window.addEventListener('resize', refit);
    const mo = new MutationObserver(() => { ink = readInks(); });
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
    l.once();
    return () => { l.stop(); mo.disconnect(); window.removeEventListener('resize', refit); };
  }, []);
  return <canvas ref={cv} class="net-field" aria-hidden="true" />;
}

/**
 * Pipe: a stretch of cable with packets inside, for places where one link
 * is the whole story (the tunnel, a speed test). Only transforms move.
 */
export function Pipe(p: { state: 'on' | 'busy' | 'off' | 'bad'; dir?: 'both' | 'in' | 'out'; tube?: boolean; pace?: string; children?: ComponentChildren }) {
  const dir = p.dir || 'both';
  return (
    <div class={`pipe ${p.state}${p.tube ? ' tube' : ''}`} style={p.pace ? ({ '--pace': p.pace } as any) : undefined} aria-hidden="true">
      <span class="pipe-line" />
      {p.state !== 'off' && p.state !== 'bad' && (
        <>
          {dir !== 'in' && [0, 1, 2].map((i) => <i class="pk out" style={{ '--k': i } as any} />)}
          {dir !== 'out' && [0, 1, 2].map((i) => <i class="pk in" style={{ '--k': i + 0.5 } as any} />)}
        </>
      )}
      {p.children && <span class="pipe-mid">{p.children}</span>}
    </div>
  );
}

import { signal } from '@preact/signals';
import type { ComponentChildren, JSX } from 'preact';
import { useContext, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'preact/hooks';
import { createContext } from 'preact';
import { createPortal } from 'preact/compat';
import { Eye, EyeOff, X } from 'lucide-preact';
import { L, lang, num, dateLocale } from './i18n';
import { EmptyArt, Mark } from './icons';
import { PageArt } from './pageart';
import { errText } from './errors';

// ---- toasts ----
interface Toast { id: number; text: string; error?: boolean; out?: boolean }
const toasts = signal<Toast[]>([]);
let toastId = 0;
export function toast(text: string, error = false) {
  const id = ++toastId;
  // At most three at once: a burst of errors must not cover the page.
  toasts.value = [...toasts.value.slice(-2), { id, text, error }];
  const life = error ? 5000 : 2800;
  setTimeout(() => (toasts.value = toasts.value.map((t) => (t.id === id ? { ...t, out: true } : t))), life);
  setTimeout(() => (toasts.value = toasts.value.filter((t) => t.id !== id)), life + 220);
}
export function Toasts() {
  return (
    <div class="toasts" role="status" aria-live="polite">
      {toasts.value.map((t) => (
        <div key={t.id} class={'toast' + (t.error ? ' error' : '') + (t.out ? ' out' : '')}>
          <Mark ok={!t.error} size={18} />
          <span>{t.text}</span>
        </div>
      ))}
    </div>
  );
}

// ---- motion ----
const reduceMotion = typeof matchMedia === 'function' ? matchMedia('(prefers-reduced-motion: reduce)') : null;
export const prefersReducedMotion = () => !!reduceMotion?.matches;

/**
 * Tween shows a number that glides to each new value instead of jumping.
 * It writes the text node directly on every frame, so a page full of
 * moving numbers never re-renders a component tree.
 */
export function Tween(p: { value: number; format: (v: number) => string; ms?: number; class?: string }) {
  const el = useRef<HTMLSpanElement>(null);
  const shown = useRef(p.value);
  const fmt = useRef(p.format);
  fmt.current = p.format;
  useLayoutEffect(() => {
    const node = el.current;
    if (!node) return;
    const from = shown.current;
    const to = Number.isFinite(p.value) ? p.value : 0;
    if (from === to || prefersReducedMotion() || document.hidden || !Number.isFinite(from)) {
      shown.current = to;
      node.textContent = fmt.current(to);
      return;
    }
    const dur = p.ms ?? 700;
    const t0 = performance.now();
    let raf = 0;
    let wrote = 0;
    const step = (now: number) => {
      const k = Math.min(1, (now - t0) / dur);
      // New text means a new layout of the page: about 20 a second looks
      // the same as 60 and costs a third.
      if (k < 1 && now - wrote < 48) { raf = requestAnimationFrame(step); return; }
      wrote = now;
      const e = 1 - Math.pow(1 - k, 3); // ease-out cubic
      shown.current = from + (to - from) * e;
      const t = fmt.current(shown.current);
      if (node.textContent !== t) node.textContent = t;
      if (k < 1) raf = requestAnimationFrame(step);
    };
    raf = requestAnimationFrame(step);
    return () => cancelAnimationFrame(raf);
  }, [p.value]);
  return <span ref={el} class={p.class}>{p.format(shown.current)}</span>;
}

/**
 * Spark draws live series as smooth areas. Each new sample slides the
 * chart one step to the left over the sampling period (a transform, so
 * the compositor does the work), which reads as one continuous stream.
 */
export function Spark(p: {
  series: { values: number[]; color: string; fill?: boolean }[];
  height?: number;
  periodMs?: number;
  max?: number;
  label?: string;
}) {
  const h = p.height || 64;
  const w = 300;
  const n = Math.max(2, ...p.series.map((s) => s.values.length));
  const step = w / Math.max(1, n - 2);
  const max = p.max ?? Math.max(1, ...p.series.flatMap((s) => s.values)) * 1.15;
  const wrap = useRef<HTMLDivElement>(null);
  const last = p.series[0]?.values.length || 0;
  useLayoutEffect(() => {
    const el = wrap.current;
    if (!el || prefersReducedMotion() || last < 3) return;
    // Start one step to the right, then glide into place.
    el.style.transition = 'none';
    el.style.transform = `translateX(${(step / w) * 100}%)`;
    el.getBoundingClientRect();
    el.style.transition = `transform ${p.periodMs || 2000}ms linear`;
    el.style.transform = 'translateX(0)';
  }, [last]);
  const path = (vals: number[], area: boolean) => {
    if (vals.length === 0) return '';
    const off = n - vals.length;
    const pts = vals.map((v, i) => [(i + off - 1) * step, h - 2 - (Math.max(0, v) / max) * (h - 6)] as const);
    let d = `M${pts[0][0]},${pts[0][1]}`;
    for (let i = 1; i < pts.length; i++) {
      const [x0, y0] = pts[i - 1];
      const [x1, y1] = pts[i];
      const cx = (x0 + x1) / 2;
      d += `C${cx},${y0} ${cx},${y1} ${x1},${y1}`;
    }
    if (area) d += `L${pts[pts.length - 1][0]},${h}L${pts[0][0]},${h}Z`;
    return d;
  };
  return (
    <div class="spark" style={{ height: h + 'px' }} role="img" aria-label={p.label}>
      {last < 3 && h > 40 && <div class="spark-wait"><span dir="auto">{L('در حال دریافت داده…', 'Collecting data…')}</span></div>}
      <div class="spark-inner" ref={wrap}>
        <svg viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" width="100%" height={h} aria-hidden="true">
          {p.series.map((s) => (
            <g>
              {s.fill !== false && <path d={path(s.values, true)} fill={s.color} opacity="0.14" />}
              <path d={path(s.values, false)} fill="none" stroke={s.color} stroke-width="2" vector-effect="non-scaling-stroke" stroke-linejoin="round" stroke-linecap="round" />
            </g>
          ))}
        </svg>
      </div>
    </div>
  );
}

/** run wraps an async action with success/error toasts. */
export async function run<T>(fn: () => Promise<T>, ok?: string, mapErr?: (msg: string) => string): Promise<T | undefined> {
  try {
    const r = await fn();
    if (ok) toast(ok);
    return r;
  } catch (e: any) {
    // fetch() itself failed: the page lost the router (often because the
    // Wi-Fi this device uses was just restarted).
    if (e instanceof TypeError) {
      toast(L('ارتباط با روتر لحظه‌ای قطع شد (اگر وای‌فای را تغییر دادید طبیعی است). چند ثانیه صبر کنید و صفحه را تازه کنید.', 'Lost the connection to the router for a moment (normal after changing Wi-Fi). Wait a few seconds and refresh.'), true);
      return undefined;
    }
    const msg = e?.message || L('خطا', 'Error');
    toast(mapErr ? mapErr(msg) : errText(msg), true);
    return undefined;
  }
}

/**
 * press makes a non-button element (a list row) act like one: focusable,
 * and Enter / Space run it. Keys pressed inside nested controls are left
 * to those controls.
 */
export function press(fn: () => void, role: 'button' | 'radio' = 'button', checked?: boolean) {
  return {
    role, tabIndex: 0, onClick: fn,
    'aria-checked': role === 'radio' ? !!checked : undefined,
    onKeyDown: (e: KeyboardEvent) => {
      if (e.target !== e.currentTarget) return;
      if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); fn(); }
    },
  };
}

// ---- layout primitives ----
export function Card(p: { children: ComponentChildren; class?: string; pad?: boolean }) {
  return <section class={'card' + (p.pad ? ' card-pad' : '') + (p.class ? ' ' + p.class : '')}>{p.children}</section>;
}

export function CardHead(p: {
  icon: ComponentChildren;
  title: ComponentChildren;
  sub?: ComponentChildren;
  tone?: 'ok' | 'warn' | 'danger' | 'violet' | 'info';
  action?: ComponentChildren;
}) {
  return (
    <div class="card-head">
      <div class={'head-icon' + (p.tone ? ' ' + p.tone : '')}>{p.icon}</div>
      <div class="grow">
        <div class="card-title">{p.title}</div>
        {p.sub && <div class="card-sub">{p.sub}</div>}
      </div>
      {p.action}
    </div>
  );
}

export function PageHead(p: { title: string; sub?: string; art?: string; action?: ComponentChildren }) {
  return (
    <div class="page-head row between wrap">
      <div>
        <h1 class="page-title">{p.title}</h1>
        {p.sub && <p class="page-sub">{p.sub}</p>}
      </div>
      {p.action}
      {p.art && <PageArt of={p.art} />}
    </div>
  );
}

// A setting row names the switch inside it: without this every toggle was
// announced as just "switch".
const SettingTitle = createContext<string | undefined>(undefined);

export function Toggle(p: { on: boolean; onChange: (v: boolean) => void; disabled?: boolean; label?: string }) {
  const titleId = useContext(SettingTitle);
  return (
    <button
      type="button"
      role="switch"
      aria-checked={p.on}
      aria-label={p.label}
      aria-labelledby={p.label ? undefined : titleId}
      class={'toggle' + (p.on ? ' on' : '')}
      disabled={p.disabled}
      onClick={() => p.onChange(!p.on)}
    >
      <span class="track" />
      <span class="knob" />
    </button>
  );
}

export function Setting(p: { title: ComponentChildren; desc?: ComponentChildren; children: ComponentChildren }) {
  const id = useId();
  return (
    <div class="setting">
      <div class="grow">
        <div class="setting-title" id={id + 't'}>{p.title}</div>
        {p.desc && <div class="setting-desc" id={id + 'd'}>{p.desc}</div>}
      </div>
      <SettingTitle.Provider value={id + 't'}>{p.children}</SettingTitle.Provider>
    </div>
  );
}

export function Btn(
  p: JSX.ButtonHTMLAttributes<HTMLButtonElement> & {
    kind?: 'primary' | 'danger' | 'danger-solid' | 'ghost';
    sm?: boolean;
    icon?: boolean;
    busy?: boolean;
  },
) {
  const { kind, sm, icon, busy, children, class: cls, disabled, ...rest } = p;
  const c = ['btn', kind, sm && 'sm', icon && 'icon', busy && 'busy', cls].filter(Boolean).join(' ');
  // While busy the label stays (hidden) so the button keeps its size and
  // the row around it doesn't jump; the spinner sits on top.
  return (
    <button type="button" class={c} disabled={disabled || busy} aria-busy={busy || undefined} {...rest}>
      {busy ? <><span class="btn-label">{children}</span><span class="spinner btn-spin" aria-hidden="true" /></> : children}
    </button>
  );
}

/**
 * useGlider moves one highlight under the active item of a tab strip or
 * segmented control, so switching slides it across instead of blinking.
 * It is measured from the DOM (any label length, either direction) and
 * re-measured when the strip resizes or the language changes.
 */
function useGlider(dep: unknown) {
  const box = useRef<HTMLDivElement>(null);
  const [ready, setReady] = useState(false);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const place = () => {
      const a = el.querySelector<HTMLElement>(':scope > .active, :scope > [aria-selected="true"]');
      if (!a) { el.style.setProperty('--gw', '0px'); return; }
      el.style.setProperty('--gx', a.offsetLeft + 'px');
      el.style.setProperty('--gy', a.offsetTop + 'px');
      el.style.setProperty('--gw', a.offsetWidth + 'px');
      el.style.setProperty('--gh', a.offsetHeight + 'px');
    };
    place();
    // On a phone the row scrolls: bring the chosen tab into the middle.
    if (el.scrollWidth > el.clientWidth + 1) {
      const a = el.querySelector<HTMLElement>(':scope > .active');
      if (a) {
        const b = el.getBoundingClientRect(), r = a.getBoundingClientRect();
        el.scrollBy({ left: r.left + r.width / 2 - (b.left + b.width / 2), behavior: ready && !prefersReducedMotion() ? 'smooth' : 'auto' });
      }
    }
    if (!ready) requestAnimationFrame(() => setReady(true));
    const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(place) : null;
    ro?.observe(el);
    el.querySelectorAll(':scope > button').forEach((b) => ro?.observe(b));
    return () => ro?.disconnect();
  }, [dep, lang.value]);
  return { box, cls: ' glides' + (ready ? ' glide-on' : '') };
}

export function Tabs<T extends string>(p: {
  value: T;
  onChange: (v: T) => void;
  items: { id: T; label: string; icon?: ComponentChildren }[];
}) {
  const g = useGlider(p.value);
  return (
    <div class={'tabs' + g.cls} role="tablist" ref={g.box}>
      <span class="glider" aria-hidden="true" />
      {p.items.map((it) => (
        <button
          key={it.id}
          role="tab"
          aria-selected={p.value === it.id}
          class={'tab' + (p.value === it.id ? ' active' : '')}
          onClick={() => p.onChange(it.id)}
        >
          {it.icon}
          {it.label}
        </button>
      ))}
    </div>
  );
}

export function Seg<T extends string>(p: { value: T; onChange: (v: T) => void; items: { id: T; label: string }[] }) {
  const g = useGlider(p.value);
  return (
    <div class={'seg' + g.cls} ref={g.box}>
      <span class="glider" aria-hidden="true" />
      {p.items.map((it) => (
        <button key={it.id} type="button" class={p.value === it.id ? 'active' : ''} aria-pressed={p.value === it.id} onClick={() => p.onChange(it.id)}>
          {it.label}
        </button>
      ))}
    </div>
  );
}

export function Badge(p: { tone?: 'ok' | 'warn' | 'danger' | 'info' | 'violet'; children: ComponentChildren; title?: string }) {
  return (
    <span class={'badge' + (p.tone ? ' ' + p.tone : '')} title={p.title}>
      {p.children}
    </span>
  );
}

/** How long a closing dialog animates before it leaves the DOM. */
export const LEAVE_MS = 190;

// Open dialogs, the newest last. Only that one listens to the keyboard, and
// the page behind stays locked until the last one is gone.
const layers: object[] = [];
/** openLayer registers a dialog, drawer or palette; call close() when it goes. */
export function openLayer() {
  const me = {};
  layers.push(me);
  document.body.classList.add('modal-open');
  return {
    top: () => layers[layers.length - 1] === me,
    close: () => {
      const i = layers.indexOf(me);
      if (i >= 0) layers.splice(i, 1);
      if (!layers.length) document.body.classList.remove('modal-open');
    },
  };
}

export function Modal(p: { title: ComponentChildren; onClose: () => void; children: ComponentChildren; foot?: ComponentChildren; wide?: boolean; leaving?: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  const [out, setOut] = useState(false);
  const onClose = useRef(p.onClose);
  onClose.current = p.onClose;
  // Escape, the backdrop and the X play the closing animation first.
  const close = useRef(() => {});
  close.current = () => {
    if (out) return;
    if (prefersReducedMotion()) return onClose.current();
    setOut(true);
    setTimeout(() => onClose.current(), LEAVE_MS);
  };
  useEffect(() => {
    const prev = document.activeElement as HTMLElement | null;
    const layer = openLayer();
    const onKey = (e: KeyboardEvent) => {
      if (!layer.top()) return;
      if (e.key === 'Escape') close.current();
      // Keep Tab inside the dialog.
      if (e.key === 'Tab' && box.current) {
        const f = box.current.querySelectorAll<HTMLElement>('button:not([disabled]),input:not([disabled]),select,textarea,a[href],[tabindex]:not([tabindex="-1"])');
        if (!f.length) return;
        const first = f[0], last = f[f.length - 1];
        if (e.shiftKey && document.activeElement === first) { last.focus(); e.preventDefault(); }
        else if (!e.shiftKey && document.activeElement === last) { first.focus(); e.preventDefault(); }
      }
    };
    window.addEventListener('keydown', onKey);
    box.current?.focus({ preventScroll: true });
    return () => {
      window.removeEventListener('keydown', onKey);
      layer.close();
      prev?.focus?.({ preventScroll: true });
    };
  }, []);
  // A portal on <body>: a transformed ancestor (the phone drawer) would
  // otherwise trap the fixed overlay inside itself.
  return createPortal(
    <div class={'overlay' + (out || p.leaving ? ' leaving' : '')} onClick={(e) => e.target === e.currentTarget && close.current()}>
      <div class="modal" role="dialog" aria-modal="true" tabIndex={-1} ref={box} style={p.wide ? 'max-width:720px' : undefined}>
        <div class="modal-head">
          <div class="card-title grow">{p.title}</div>
          <Btn kind="ghost" sm icon onClick={() => close.current()} aria-label={L('بستن', 'Close')}>
            <X size={18} />
          </Btn>
        </div>
        <div class="modal-body">{p.children}</div>
        {p.foot && <div class="modal-foot">{p.foot}</div>}
      </div>
    </div>,
    document.body,
  );
}

// ---- confirm dialog ----
const confirmState = signal<{ text: string; danger?: boolean; resolve: (v: boolean) => void } | null>(null);
export function confirmDialog(text: string, danger = false): Promise<boolean> {
  return new Promise((resolve) => (confirmState.value = { text, danger, resolve }));
}
export function ConfirmHost() {
  const s = confirmState.value;
  const [leaving, setLeaving] = useState(false);
  if (!s) return null;
  const close = (v: boolean) => {
    if (leaving) return;
    s.resolve(v);
    if (prefersReducedMotion()) { confirmState.value = null; return; }
    setLeaving(true);
    setTimeout(() => { confirmState.value = null; setLeaving(false); }, LEAVE_MS);
  };
  return (
    <Modal
      leaving={leaving}
      title={L('مطمئن هستید؟', 'Are you sure?')}
      onClose={() => close(false)}
      foot={
        <>
          <Btn onClick={() => close(false)}>{L('انصراف', 'Cancel')}</Btn>
          <Btn kind={s.danger ? 'danger-solid' : 'primary'} onClick={() => close(true)}>
            {L('تأیید', 'Confirm')}
          </Btn>
        </>
      }
    >
      <p style="margin:0">{s.text}</p>
    </Modal>
  );
}

/** Field ties its label (and hint) to the first control inside it, so
 * screen readers name the input and clicking the label focuses it. */
export function Field(p: { label: string; hint?: ComponentChildren; children: ComponentChildren }) {
  const id = useId();
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const c = box.current?.querySelector<HTMLElement>('input:not([type=hidden]), select, textarea');
    if (!c) return;
    if (!c.id) c.id = id + 'c';
    const lb = box.current!.querySelector('label');
    if (lb) lb.htmlFor = c.id;
    if (!c.hasAttribute('aria-label')) c.setAttribute('aria-labelledby', id + 'l');
    if (p.hint) c.setAttribute('aria-describedby', id + 'h');
  });
  return (
    <div class="field" ref={box}>
      <label id={id + 'l'} htmlFor={id + 'c'}>{p.label}</label>
      {p.children}
      {p.hint && <div class="hint" id={id + 'h'}>{p.hint}</div>}
    </div>
  );
}

export function Password(p: { value: string; onInput: (v: string) => void; placeholder?: string; autocomplete?: string }) {
  const [show, setShow] = useState(false);
  return (
    <div class="input-wrap">
      <input
        class="input ltr"
        type={show ? 'text' : 'password'}
        value={p.value}
        placeholder={p.placeholder}
        autoComplete={p.autocomplete || 'new-password'}
        onInput={(e) => p.onInput((e.target as HTMLInputElement).value)}
      />
      <Btn kind="ghost" icon onClick={() => setShow(!show)} aria-label={L('نمایش رمز', 'Show password')}>
        {show ? <EyeOff size={18} /> : <Eye size={18} />}
      </Btn>
    </div>
  );
}

export function Spinner() {
  return <span class="spinner" role="status" aria-label={L('در حال بارگذاری', 'Loading')} />;
}

export function Empty(p: { icon: ComponentChildren; text: string; children?: ComponentChildren }) {
  return (
    <div class="empty">
      <EmptyArt icon={p.icon} />
      <div class="empty-text">{p.text}</div>
      {p.children}
    </div>
  );
}

/** Skeleton holds the place of loading content. With an error it says so and offers to try again. */
export function Skeleton(p: { h?: number; error?: string | null; retry?: () => void }) {
  if (p.error) {
    return (
      <div class="empty" role="alert">
        <div class="empty-text">{L('اطلاعات از روتر گرفته نشد', 'Could not load this from the router')}</div>
        <div class="tiny faint ltr">{p.error}</div>
        {p.retry && <Btn sm style="margin-top:10px" onClick={p.retry}>{L('تلاش دوباره', 'Try again')}</Btn>}
      </div>
    );
  }
  return <div class="skeleton" aria-busy="true" style={{ height: (p.h || 120) + 'px' }} />;
}

export function Meter(p: { value: number; color?: string }) {
  const v = Math.max(0, Math.min(100, p.value));
  return (
    <div class="meter" role="meter" aria-valuenow={Math.round(v)} aria-valuemin={0} aria-valuemax={100}>
      <div style={{ transform: `scaleX(${v / 100})`, background: p.color }} />
    </div>
  );
}

export function latClass(ms: number) {
  if (ms < 0) return 'bad';
  if (ms < 250) return 'good';
  if (ms < 600) return 'mid';
  return 'bad';
}

/** niceTicks returns 3 round values spanning [min, max]. */
function niceTicks(min: number, max: number): number[] {
  if (max <= min) max = min + 1;
  const raw = (max - min) / 2;
  const mag = Math.pow(10, Math.floor(Math.log10(raw)));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => s >= raw) || raw;
  const lo = Math.floor(min / step) * step;
  return [lo, lo + step, lo + 2 * step];
}

/**
 * LineChart: a latency series over time. 2px line, faint area, recessive
 * grid with three round ticks, emphasised last point, and a hover / touch
 * crosshair with a tooltip. Negative values are failures, drawn as gaps
 * with a red tick on the baseline.
 */
export function LineChart(p: { points: { t: number; v: number }[]; color?: string; height?: number; loading?: boolean; unit?: string }) {
  const h = p.height || 130;
  const w = 640;
  const padL = 34;
  const pts = p.points;
  const [hover, setHover] = useState<number | null>(null);
  const geo = useMemo(() => {
    const ok = pts.filter((x) => x.v >= 0).map((x) => x.v);
    const ticks = niceTicks(ok.length ? Math.min(...ok) : 0, ok.length ? Math.max(...ok) : 1);
    const mn = ticks[0];
    const mx = Math.max(ticks[2], ...ok);
    const span = Math.max(1, mx - mn);
    const step = pts.length > 1 ? (w - padL) / (pts.length - 1) : 0;
    const X = (i: number) => padL + i * step;
    const Y = (v: number) => 6 + (1 - (v - mn) / span) * (h - 14);
    let d = '';
    let a = '';
    let open = false;
    let last = -1;
    pts.forEach((pt, i) => {
      if (pt.v < 0) {
        if (open) a += `L${X(last)},${h - 8}Z`;
        open = false;
        return;
      }
      if (!open) {
        d += `M${X(i)},${Y(pt.v)}`;
        a += `M${X(i)},${h - 8}L${X(i)},${Y(pt.v)}`;
        open = true;
      } else {
        d += `L${X(i)},${Y(pt.v)}`;
        a += `L${X(i)},${Y(pt.v)}`;
      }
      last = i;
    });
    if (open) a += `L${X(last)},${h - 8}Z`;
    const fails = pts.map((pt, i) => (pt.v < 0 ? X(i) : -1)).filter((x) => x >= 0);
    return { d, a, ticks, X, Y, fails, last, step };
  }, [pts, h]);
  const color = p.color || 'var(--chart-1)';
  if (pts.length === 0) {
    if (p.loading) return <div class="skeleton" style={{ height: h + 'px' }} />;
    return (
      <div class="empty small" style={{ height: h + 'px', padding: '0', display: 'grid', placeItems: 'center' }}>
        {L('در حال جمع‌آوری داده؛ هر دقیقه یک نقطه اضافه می‌شود', 'Collecting data; a point is added every minute')}
      </div>
    );
  }
  const onMove = (e: PointerEvent) => {
    const el = e.currentTarget as SVGSVGElement;
    const r = el.getBoundingClientRect();
    const x = ((e.clientX - r.left) / r.width) * w;
    const i = Math.round((x - padL) / Math.max(geo.step, 1e-6));
    setHover(Math.max(0, Math.min(pts.length - 1, i)));
  };
  const hp = hover !== null ? pts[hover] : null;
  const fmtTime = (t: number) => new Date(t * 1000).toLocaleString(dateLocale(), { hour: '2-digit', minute: '2-digit', day: pts[pts.length - 1].t - pts[0].t > 86400 * 1.5 ? 'numeric' : undefined, month: pts[pts.length - 1].t - pts[0].t > 86400 * 1.5 ? 'short' : undefined });
  const lastPt = geo.last >= 0 ? pts[geo.last] : null;
  return (
    <div class="chart-wrap">
      <svg class="chart" viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" style={{ height: h + 'px' }} role="img"
        aria-label={lastPt ? `${num(lastPt.v)} ${p.unit || 'ms'}` : ''}
        onPointerMove={onMove} onPointerDown={onMove} onPointerLeave={() => setHover(null)}>
        {geo.ticks.map((t) => (
          <g>
            <line x1={padL} x2={w} y1={geo.Y(t)} y2={geo.Y(t)} stroke="var(--chart-grid)" stroke-width="1" vector-effect="non-scaling-stroke" />
          </g>
        ))}
        <path d={geo.a} fill={color} opacity="0.12" />
        <path d={geo.d} fill="none" stroke={color} stroke-width="2" vector-effect="non-scaling-stroke" stroke-linejoin="round" stroke-linecap="round" />
        {geo.fails.map((x) => (
          <line x1={x} x2={x} y1={h - 8} y2={h} stroke="var(--danger-strong)" stroke-width="2" vector-effect="non-scaling-stroke" />
        ))}
        {hover !== null && (
          <line x1={geo.X(hover)} x2={geo.X(hover)} y1={0} y2={h - 8} stroke="var(--text-3)" stroke-width="1" stroke-dasharray="3 3" vector-effect="non-scaling-stroke" />
        )}
      </svg>
      {/* y tick labels and endpoint dot are HTML so they don't stretch with the SVG */}
      {geo.ticks.map((t) => (
        <span class="tiny faint" style={{ position: 'absolute', left: '0', top: (geo.Y(t) / h) * 100 + '%', transform: 'translateY(-50%)', direction: 'ltr', fontVariantNumeric: 'tabular-nums', lineHeight: 1 }}>{num(t)}</span>
      ))}
      {lastPt && (
        <span style={{ position: 'absolute', left: `calc(${(geo.X(geo.last) / w) * 100}% - 4px)`, top: `calc(${(geo.Y(lastPt.v) / h) * 100}% - 4px)`, width: '8px', height: '8px', borderRadius: '50%', background: color, boxShadow: '0 0 0 2px var(--bg-elev)' }} />
      )}
      {hp && (
        <div class="chart-tip" style={{ left: `${(geo.X(hover!) / w) * 100}%` }}>
          {hp.v >= 0 ? `${num(hp.v)} ${p.unit || 'ms'}` : L('بدون پاسخ', 'no response')} · {fmtTime(hp.t)}
        </div>
      )}
      <div class="chart-axis" style={{ paddingLeft: padL / w * 100 + '%' }}>
        <span>{fmtTime(pts[0].t)}</span>
        <span>{fmtTime(pts[Math.floor(pts.length / 2)].t)}</span>
        <span>{fmtTime(pts[pts.length - 1].t)}</span>
      </div>
    </div>
  );
}

/** Gauge: the speed test's dial. The needle swings to each new reading. */
export function Gauge(p: { value: number; max: number; label: string; unit: string; color?: string }) {
  const frac = Math.max(0, Math.min(1, (p.value || 0) / Math.max(1, p.max)));
  // A 240 degree sweep around (120, 116).
  const pt = (deg: number, r: number) => {
    const a = ((deg - 90) * Math.PI) / 180;
    return [120 + r * Math.cos(a), 116 + r * Math.sin(a)];
  };
  const [x0, y0] = pt(-120, 92), [x1, y1] = pt(120, 92);
  const arc = `M${x0} ${y0}A92 92 0 1 1 ${x1} ${y1}`;
  const N = 40;
  return (
    <svg class="dial" viewBox="0 0 240 190" role="img" aria-label={`${p.label}: ${p.value} ${p.unit}`} style={{ '--dc': p.color || 'var(--primary)' } as any}>
      <path class="dial-track" d={arc} fill="none" stroke-width="13" stroke-linecap="round" />
      <path class="dial-val" d={arc} fill="none" stroke-width="13" stroke-linecap="round" pathLength="100" stroke-dasharray="100 200" style={{ strokeDashoffset: 100 - frac * 100, opacity: frac > 0.002 ? 1 : 0 }} />
      {Array.from({ length: N + 1 }, (_, i) => {
        const d = -120 + (240 * i) / N, big = i % 10 === 0;
        const [a, b] = pt(d, 78), [c, e] = pt(d, big ? 68 : 73);
        return <line key={i} class={'dial-tick' + (i / N <= frac && frac > 0 ? ' on' : '')} x1={a} y1={b} x2={c} y2={e} stroke-width={big ? 2.6 : 1.5} stroke-linecap="round" />;
      })}
      {[0, 1, 2, 3, 4].map((i) => {
        const [x, y] = pt(-120 + 60 * i, 56);
        return <text key={i} x={x} y={y + 4} text-anchor="middle" font-size="10.5" font-weight="600" fill="var(--text-3)">{num(Math.round((p.max * i) / 4))}</text>;
      })}
      <g class="dial-needle" style={{ transform: `rotate(${-120 + 240 * frac}deg)` }}><path d="M116.500 116L119 48a1 1 0 0 1 2 0L123.500 116z" /></g>
      <circle class="dial-hub" cx="120" cy="116" r="8" />
      <text x="120" y="158" text-anchor="middle" font-size="32" font-weight="800" fill="var(--text)">{num(p.value, p.value < 10 ? 1 : 0)}</text>
      <text x="120" y="177" text-anchor="middle" font-size="12" fill="var(--text-2)">{p.unit} · {p.label}</text>
    </svg>
  );
}

import type { ComponentChildren } from 'preact';
import { useId } from 'preact/hooks';

/*
 * The panel's own animated icons. Everything here is inline SVG that moves
 * with transform, opacity or stroke-dashoffset only (cheap for the browser),
 * and every motion stops under prefers-reduced-motion (see styles.css).
 * Icons are decorative (aria-hidden); the text next to them carries the meaning.
 */

/**
 * Logo: the ToofanWrt mark. Three arcs of a storm's eye turning around a
 * bright core; they also read as signal rings around a router. The arcs
 * turn slowly (faster on hover) and draw themselves in when first shown.
 */
const ink = { fill: 'none', stroke: 'var(--logo-ink, #fff)', 'stroke-linecap': 'round' } as const;
export function Logo(p: { size?: number; still?: boolean; class?: string }) {
  const id = useId().replace(/[^a-zA-Z0-9_-]/g, '');
  const s = p.size || 40;
  return (
    <span class={'logo' + (p.still ? ' still' : '') + (p.class ? ' ' + p.class : '')} style={{ width: s + 'px', height: s + 'px' }} aria-hidden="true">
      <svg viewBox="0 0 48 48" focusable="false">
        <defs>
          <linearGradient id={`lg${id}`} x1="0" y1="0" x2="1" y2="1">
            <stop offset="0" stop-color="var(--logo-a)" />
            <stop offset="0.55" stop-color="var(--logo-b)" />
            <stop offset="1" stop-color="var(--logo-c)" />
          </linearGradient>
          <radialGradient id={`ls${id}`} cx="0.28" cy="0.18" r="0.95">
            <stop offset="0" stop-color="#fff" stop-opacity="0.38" />
            <stop offset="0.55" stop-color="#fff" stop-opacity="0" />
          </radialGradient>
        </defs>
        <rect class="logo-bg" width="48" height="48" rx="14" fill={`url(#lg${id})`} />
        <rect width="48" height="48" rx="14" fill={`url(#ls${id})`} />
      </svg>
      {/* Each arc is a picture of its own, like the rings of the Orb. */}
      <svg class="logo-arc a1" viewBox="0 0 48 48" {...ink}><path d="M24 9A15 15 0 1 1 11.01 31.5" stroke-width="3.4" pathLength="100" /></svg>
      <svg class="logo-arc a2" viewBox="0 0 48 48" {...ink}><path d="M24 14A10 10 0 1 1 15.34 29" stroke-width="3" opacity="0.88" pathLength="100" transform="rotate(120 24 24)" /></svg>
      <svg class="logo-arc a3" viewBox="0 0 48 48" {...ink}><path d="M24 19A5 5 0 1 1 22.29 28.7" stroke-width="2.6" opacity="0.75" pathLength="100" transform="rotate(240 24 24)" /></svg>
      <svg class="logo-core" viewBox="0 0 48 48"><circle cx="24" cy="24" r="2.4" fill="var(--logo-ink, #fff)" /></svg>
    </span>
  );
}

/** Burger: three bars that fold into an X while the menu is open. */
export function Burger(p: { open: boolean; size?: number }) {
  const s = p.size || 22;
  return (
    <svg class={'burger' + (p.open ? ' open' : '')} width={s} height={s} viewBox="0 0 24 24" aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round">
      <line class="b1" x1="4" y1="7" x2="20" y2="7" />
      <line class="b2" x1="4" y1="12" x2="20" y2="12" />
      <line class="b3" x1="4" y1="17" x2="14" y2="17" />
    </svg>
  );
}

/** Mark: an animated check (ok) or cross (failed) in a ring; replaces ✓ and ✗. */
export function Mark(p: { ok: boolean; size?: number; class?: string }) {
  const s = p.size || 16;
  return (
    <svg class={'mark ' + (p.ok ? 'ok' : 'bad') + (p.class ? ' ' + p.class : '')} width={s} height={s} viewBox="0 0 24 24" aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
      <circle class="mark-ring" cx="12" cy="12" r="9.5" pathLength="100" />
      {p.ok
        ? <path class="mark-ink" d="M7.5 12.4l3 3 6-6.4" pathLength="100" />
        : <path class="mark-ink" d="M8.6 8.6l6.8 6.8M15.4 8.6l-6.8 6.8" pathLength="100" />}
    </svg>
  );
}

/** Dir: download / upload arrow for inline rates; replaces ↓ and ↑. */
export function Dir(p: { d: 'down' | 'up'; size?: number; live?: boolean }) {
  const s = p.size || 14;
  return (
    <svg class={'dir ' + p.d + (p.live ? ' live' : '')} width={s} height={s} viewBox="0 0 24 24" aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round">
      <g class="dir-g">
        {p.d === 'down'
          ? <><path d="M12 4v13" /><path d="M6.5 12.5L12 18l5.5-5.5" /></>
          : <><path d="M12 20V7" /><path d="M6.5 11.5L12 6l5.5 5.5" /></>}
      </g>
      <path class="dir-base" d={p.d === 'down' ? 'M6 21h12' : 'M6 3h12'} opacity="0.45" />
    </svg>
  );
}

/** Flow: a "from → to" arrow whose dashes travel; replaces →. */
export function Flow(p: { size?: number; rtl?: boolean }) {
  const s = p.size || 16;
  return (
    <svg class={'flow-arrow' + (p.rtl ? ' rtl' : '')} width={s * 1.5} height={s} viewBox="0 0 36 24" aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
      <path class="flow-dash" d="M3 12h26" stroke-dasharray="4 5" />
      <path d="M25 6.5L31 12l-6 5.5" />
    </svg>
  );
}

function hue(cc: string) {
  let h = 0;
  for (const c of cc) h = (h * 31 + c.charCodeAt(0)) % 360;
  return h;
}

/**
 * CountryChip: a small round badge with the country code, tinted per
 * country; replaces flag emoji (which Windows cannot show). With no code
 * it shows a turning globe.
 */
export function CountryChip(p: { cc?: string; size?: number; cloud?: boolean; title?: string }) {
  const s = p.size || 26;
  if (p.cloud) {
    return (
      <span class="cchip cloud" style={{ width: s + 'px', height: s + 'px' }} title={p.title || 'Cloudflare'} aria-hidden="true">
        <svg width={s * 0.62} height={s * 0.62} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
          <path class="cloud-body" d="M17.5 19H8a5 5 0 1 1 1.3-9.83A6 6 0 0 1 20.6 11 4 4 0 0 1 17.5 19z" />
        </svg>
      </span>
    );
  }
  const cc = (p.cc || '').toUpperCase();
  if (cc.length !== 2) {
    return (
      <span class="cchip globe" style={{ width: s + 'px', height: s + 'px' }} aria-hidden="true">
        <svg width={s * 0.62} height={s * 0.62} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
          <circle cx="12" cy="12" r="9" />
          <g class="globe-m"><ellipse cx="12" cy="12" rx="4" ry="9" /></g>
          <path d="M3.5 9h17M3.5 15h17" />
        </svg>
      </span>
    );
  }
  const h = hue(cc);
  return (
    <span class="cchip" title={p.title || cc} aria-hidden="true"
      style={{ width: s + 'px', height: s + 'px', fontSize: Math.round(s * 0.38) + 'px', '--h': h } as any}>
      {cc}
    </span>
  );
}

/**
 * Orb: the status emblem of the home page. A soft disc, a ring that fills
 * for the connection quality, a dashed orbit that turns (fast while
 * connecting) and an icon in the middle that draws itself in.
 */
export function Orb(p: { tone: string; busy?: boolean; icon: ComponentChildren; size?: number; label?: string }) {
  const s = p.size || 84;
  return (
    <div class={'orb ' + p.tone + (p.busy ? ' busy' : '')} style={{ width: s + 'px', height: s + 'px' }} role="img" aria-label={p.label}>
      {/* One picture per moving part: whole pictures turn on the graphics
          chip, while a part of one is redrawn by the page every frame. */}
      <svg class="orb-svg" viewBox="0 0 100 100" aria-hidden="true"><circle class="orb-disc" cx="50" cy="50" r="40" /></svg>
      <svg class="orb-svg orb-orbit" viewBox="0 0 100 100" aria-hidden="true"><circle cx="50" cy="50" r="47" fill="none" stroke-width="1.6" stroke-dasharray="2 7" stroke-linecap="round" /></svg>
      <svg class="orb-svg orb-sweep" viewBox="0 0 100 100" aria-hidden="true"><circle cx="50" cy="50" r="40" fill="none" stroke-width="3" stroke-linecap="round" pathLength="100" stroke-dasharray="22 78" /></svg>
      <svg class="orb-svg orb-sat" viewBox="0 0 100 100" aria-hidden="true"><circle cx="50" cy="3" r="3" /></svg>
      <span class="orb-icon">{p.icon}</span>
    </div>
  );
}

/** RingGauge: a round meter whose arc glides to each new value. */
export function RingGauge(p: { value: number; size?: number; stroke?: number; color?: string; children?: ComponentChildren; label?: string }) {
  const s = p.size || 64;
  const sw = p.stroke || 7;
  const v = Math.max(0, Math.min(100, Number.isFinite(p.value) ? p.value : 0));
  return (
    <div class="ring-gauge" style={{ width: s + 'px', height: s + 'px' }} role="meter" aria-valuenow={Math.round(v)} aria-valuemin={0} aria-valuemax={100} aria-label={p.label}>
      <svg viewBox="0 0 64 64" width={s} height={s} aria-hidden="true">
        <circle cx="32" cy="32" r={32 - sw / 2 - 1} fill="none" stroke="var(--bg-sunken)" stroke-width={sw} />
        <circle class="ring-val" cx="32" cy="32" r={32 - sw / 2 - 1} fill="none" stroke={p.color || 'var(--primary)'} stroke-width={sw}
          stroke-linecap="round" pathLength="100" stroke-dasharray="100 100" style={{ strokeDashoffset: 100 - v }} transform="rotate(-90 32 32)" />
      </svg>
      {p.children && <span class="ring-in">{p.children}</span>}
    </div>
  );
}

/** EmptyArt: the picture above an empty list; the icon floats inside soft rings. */
export function EmptyArt(p: { icon: ComponentChildren }) {
  return (
    <span class="empty-art" aria-hidden="true">
      <span class="ea-ring r1" />
      <span class="ea-ring r2" />
      <span class="ea-spark s1" />
      <span class="ea-spark s2" />
      <span class="ea-icon">{p.icon}</span>
    </span>
  );
}

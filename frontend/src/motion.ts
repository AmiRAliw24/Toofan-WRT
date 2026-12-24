// 2.7 motion helpers: the press ripple and page transitions. Everything
// here checks prefers-reduced-motion and falls back to an instant change.
import { prefersReducedMotion } from './ui';

const RIPPLE_ON = '.btn, .tab, .seg button, .nav-item, .quick-btn, .mobile-bar button, .choice, .provider, .list-item.clickable';

/**
 * installRipple: a soft circle spreads from the point a control is pressed.
 * One delegated listener for the whole panel; the circle lives in a clipped
 * layer so badges that overhang a button (the bell count) aren't cut off.
 */
export function installRipple() {
  if (typeof document === 'undefined') return;
  document.addEventListener('pointerdown', (e) => {
    if (e.button !== 0 || prefersReducedMotion()) return;
    const el = (e.target as Element | null)?.closest<HTMLElement>(RIPPLE_ON);
    if (!el || (el as HTMLButtonElement).disabled || el.getAttribute('aria-disabled') === 'true') return;
    const r = el.getBoundingClientRect();
    const size = Math.max(r.width, r.height) * 2.2;
    let layer = el.querySelector<HTMLElement>(':scope > .rpl');
    if (!layer) {
      layer = document.createElement('span');
      layer.className = 'rpl';
      layer.setAttribute('aria-hidden', 'true');
      el.appendChild(layer);
    }
    const dot = document.createElement('span');
    dot.className = 'rpl-dot';
    dot.style.cssText = `width:${size}px;height:${size}px;left:${e.clientX - r.left - size / 2}px;top:${e.clientY - r.top - size / 2}px`;
    layer.appendChild(dot);
    const done = () => dot.remove();
    dot.addEventListener('animationend', done, { once: true });
    setTimeout(done, 900); // in case the animation never runs
  }, { passive: true });
}

type VT = { finished: Promise<void>; ready: Promise<void> };
type DocVT = Document & { startViewTransition?: (cb: () => Promise<void> | void) => VT };

/**
 * transition runs a DOM update as a page transition where the browser
 * supports view transitions: the old page slides and fades out while the
 * new one slides in, in the direction of travel (dir 1 = forward). The
 * update itself is synchronous state; the rendered DOM follows on the
 * microtask queue, so the callback waits one macrotask for it.
 */
export function transition(update: () => void, dir: 1 | -1 | 0) {
  const d = document as DocVT;
  if (!d.startViewTransition || prefersReducedMotion() || document.hidden) {
    update();
    return;
  }
  const root = document.documentElement;
  root.dataset.nav = dir > 0 ? 'fwd' : dir < 0 ? 'back' : 'same';
  try {
    const vt = d.startViewTransition(() => {
      update();
      return new Promise<void>((r) => setTimeout(r, 0));
    });
    vt.ready.catch(() => {}); // skipped: another page was opened meanwhile
    vt.finished.catch(() => {}).then(() => delete root.dataset.nav);
  } catch {
    update();
  }
}

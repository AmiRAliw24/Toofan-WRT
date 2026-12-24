import { signal } from '@preact/signals';
import { authed, get, type Overview } from './api';

/**
 * Live data for the whole panel. The router pushes an overview snapshot
 * every 2 s over Server-Sent Events; when that stream is refused (an old
 * backend, a proxy that buffers) or keeps dropping, the panel polls
 * instead. Nothing runs while the tab is hidden, so a forgotten tab costs
 * the router nothing.
 */
export const overview = signal<Overview | null>(null);

/** live: 'live' while the stream delivers, 'poll' on the fallback, 'off' when the router is unreachable. */
export const live = signal<'live' | 'poll' | 'off'>('poll');

/** The last two minutes of WAN throughput and CPU, for the live charts. */
export interface Sample { t: number; rx: number; tx: number; cpu: number }
export const wanHist = signal<Sample[]>([]);
const HIST = 60;

// When each overview arrived, for the clock's skew check.
export const fetchedAt = signal(0);

function accept(o: Overview) {
  const now = Date.now();
  fetchedAt.value = now;
  overview.value = o;
  let h = wanHist.value;
  // After a hidden tab or an outage the old points no longer join up.
  if (h.length && now - h[h.length - 1].t > 10000) h = [];
  const next = h.length >= HIST ? h.slice(h.length - HIST + 1) : h.slice();
  next.push({ t: now, rx: o.wan.rxBps, tx: o.wan.txBps, cpu: o.system.cpuPercent });
  wanHist.value = next;
}

/** refreshOverview fetches one snapshot now (after an action, or on demand). */
export function refreshOverview(): Promise<void> {
  // A router that vanished answers nothing at all: without a limit the
  // request hangs for minutes and the page never says so.
  const limit = new AbortController();
  const timer = setTimeout(() => limit.abort(), 8000);
  return get<Overview>('/overview', limit.signal)
    .then((o) => {
      accept(o);
      if (live.value === 'off') {
        live.value = 'poll';
        // Back after an outage: try the live stream again rather than
        // polling for the rest of the session.
        if (started && !es && !document.hidden) {
          failures = 0;
          openStream();
        }
      }
    })
    .catch(() => {
      if (live.value !== 'live') live.value = 'off';
    })
    .finally(() => clearTimeout(timer));
}

let es: EventSource | null = null;
let pollTimer = 0;
let failures = 0;
let polls = 0;
let started = false;
let watchdog = 0;

/**
 * A router that loses power, or a phone that leaves the Wi-Fi, never closes
 * the stream, so the browser reports no error and the page kept showing its
 * last numbers as live. A snapshot is due every 2 s: four missed ones mean
 * the stream is dead.
 */
const SILENT_MS = 9000;
function watchStream() {
  clearTimeout(watchdog);
  watchdog = window.setTimeout(() => {
    if (!es || document.hidden) return;
    es.close();
    es = null;
    failures++;
    if (live.value === 'live') live.value = 'poll';
    startPolling();
  }, SILENT_MS);
}

function stopAll() {
  clearTimeout(watchdog);
  es?.close();
  es = null;
  clearInterval(pollTimer);
  pollTimer = 0;
}

function startPolling() {
  if (pollTimer) return;
  live.value = live.value === 'off' ? 'off' : 'poll';
  refreshOverview();
  pollTimer = window.setInterval(() => {
    if (document.hidden) return;
    refreshOverview();
    // Now and then try the stream again: one bad minute must not leave the
    // page on polling until it is reloaded.
    if (!es && started && ++polls % 10 === 0) {
      failures = Math.min(failures, 2);
      openStream();
    }
  }, 3000);
}

function openStream() {
  if (typeof EventSource === 'undefined' || failures >= 3) {
    startPolling();
    return;
  }
  es?.close();
  es = new EventSource('/api/stream');
  watchStream();
  es.addEventListener('overview', (e) => {
    try {
      accept(JSON.parse((e as MessageEvent).data));
      failures = 0;
      live.value = 'live';
      watchStream();
      // The stream works again: the fallback can stop.
      clearInterval(pollTimer);
      pollTimer = 0;
    } catch {}
  });
  es.addEventListener('auth', () => {
    stopAll();
    authed.value = false;
  });
  es.onerror = () => {
    // EventSource retries by itself; meanwhile keep the numbers moving.
    // The stream is down, so it is no longer "live": otherwise a failed
    // poll never reported the router as unreachable.
    if (live.value === 'live') live.value = 'poll';
    failures++;
    if (es && es.readyState === EventSource.CLOSED) es = null;
    if (failures >= 3) {
      es?.close();
      es = null;
    }
    startPolling();
  };
}

function onVisibility() {
  if (!started) return;
  if (document.hidden) {
    stopAll();
  } else {
    failures = Math.min(failures, 2);
    openStream();
  }
}

/** startLive begins the stream once logged in; stopLive ends it on logout. */
export function startLive() {
  if (started) return;
  started = true;
  failures = 0;
  document.addEventListener('visibilitychange', onVisibility);
  if (!document.hidden) openStream();
}

export function stopLive() {
  started = false;
  document.removeEventListener('visibilitychange', onVisibility);
  stopAll();
}

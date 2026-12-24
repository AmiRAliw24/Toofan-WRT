import { signal } from '@preact/signals';
import { useEffect, useRef, useState, useCallback } from 'preact/hooks';

export const authed = signal<boolean | null>(null);

export class ApiError extends Error {
  status: number;
  constructor(status: number, msg: string) {
    super(msg);
    this.status = status;
  }
}

export async function api<T = any>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const res = await fetch('/api' + path, {
    method,
    credentials: 'same-origin',
    signal,
    headers: body !== undefined || method !== 'GET' ? { 'Content-Type': 'application/json' } : {},
    body: body !== undefined ? JSON.stringify(body) : method !== 'GET' ? '{}' : undefined,
  });
  if (res.status === 401 && path !== '/login') {
    authed.value = false;
    throw new ApiError(401, 'login required');
  }
  const ct = res.headers.get('content-type') || '';
  const data = ct.includes('json') ? await res.json() : await res.text();
  if (!res.ok) throw new ApiError(res.status, (data && data.error) || res.statusText);
  return data as T;
}

export const get = <T = any>(p: string, signal?: AbortSignal) => api<T>('GET', p, undefined, signal);
export const post = <T = any>(p: string, b?: unknown) => api<T>('POST', p, b ?? {});
export const del = <T = any>(p: string) => api<T>('DELETE', p);

// Last answer per path. A page opens at once with what it showed last time
// (or what was prefetched) and refreshes in the background, instead of
// flashing a placeholder whose height differs from the real content.
const cache = new Map<string, unknown>();
const inflight = new Map<string, Promise<unknown>>();

/** prefetch warms the cache for pages the user is likely to open. */
export function prefetch(paths: string[]) {
  for (const p of paths) {
    if (cache.has(p) || inflight.has(p)) continue;
    const q = get(p)
      .then((d) => { cache.set(p, d); return d; })
      .catch(() => undefined)
      .finally(() => inflight.delete(p));
    inflight.set(p, q);
  }
}

/** usePoll fetches a resource and refreshes it while the tab is visible. */
export function usePoll<T>(path: string | null, intervalMs = 3000) {
  const [data, setDataRaw] = useState<T | null>(() => (path && cache.has(path) ? (cache.get(path) as T) : null));
  const setData = useCallback((d: T | null | ((prev: T | null) => T | null)) => {
    setDataRaw((prev) => {
      const next = typeof d === 'function' ? (d as (p: T | null) => T | null)(prev) : d;
      if (path && next != null) cache.set(path, next);
      return next;
    });
  }, [path]);
  const [error, setError] = useState<string | null>(null);
  // The path now on screen. An answer for another one (the user switched the
  // time window or the device while it was on its way) must not replace it.
  const now = useRef<string | null>(null);
  const last = useRef(0);
  const busy = useRef(false);

  const load = useCallback(async () => {
    if (!path) return;
    try {
      const d = await get<T>(path);
      cache.set(path, d);
      if (now.current === path) {
        last.current = Date.now();
        setData(d);
        setError(null);
      }
    } catch (e: any) {
      if (now.current === path) setError(e?.message || 'error');
    }
  }, [path]);

  useEffect(() => {
    now.current = path;
    last.current = 0;
    busy.current = false;
    setError(null);
    // A new path (e.g. another time window): show its cached copy at once.
    if (path && cache.has(path)) setDataRaw(cache.get(path) as T);
    // One timed request at a time: on a slow router they used to pile up,
    // each making the next one slower.
    const tick = () => {
      if (document.hidden || busy.current) return;
      busy.current = true;
      load().finally(() => { if (now.current === path) busy.current = false; });
    };
    tick();
    if (document.hidden) load(); // opened in a background tab
    // Back on this tab: show today's numbers, not those from an hour ago.
    const seen = () => {
      if (!document.hidden && Date.now() - last.current > Math.max(intervalMs, 5000)) tick();
    };
    if (intervalMs > 0) document.addEventListener('visibilitychange', seen);
    const t = intervalMs > 0 ? window.setInterval(tick, intervalMs) : 0;
    return () => {
      now.current = null;
      clearInterval(t);
      document.removeEventListener('visibilitychange', seen);
    };
  }, [load, intervalMs]);

  return { data, error, reload: load, setData };
}

// ---- shared types ----

export interface Server {
  id: string;
  name: string;
  protocol: string;
  address: string;
  port: number;
  network: string;
  security: string;
  subId?: string;
  latencyMs: number;
  testedAt?: number;
  testError?: string;
}

export interface Subscription {
  id: string;
  name: string;
  url: string;
  updatedAt?: number;
  error?: string;
  count: number;
}

export interface ProxyEvent { at: number; kind: string; msg: string }

export interface ProxyStatus {
  enabled: boolean;
  mode: 'off' | 'connecting' | 'connected' | 'degraded' | 'fallback' | 'killswitch' | 'safe' | 'waiting';
  activeId: string;
  server?: Server;
  latencyMs: number;
  checkedAt: number;
  fails: number;
  lastError?: string;
  since: number;
  events: ProxyEvent[];
  testing: boolean;
  pending?: string[]; // servers whose test result is still due
}

export type IranMode = 'direct' | 'tunnel' | 'block';

export interface ProxyConfig {
  enabled: boolean;
  engine: string;
  servers: Server[];
  subscriptions: Subscription[];
  activeId: string;
  preferredId: string;
  splitIran: boolean;
  iranMode: IranMode;
  killSwitch: boolean;
  blockIPv6: boolean;
  guestProxy: boolean;
  allowQUIC?: boolean;
  autoBest: boolean;
  healthPaused?: boolean;
  healthInterval?: number; // seconds
  subAutoUpdate: boolean;
}

export interface Device {
  mac: string;
  ip: string;
  hostname: string;
  online: boolean;
  link: 'wifi5' | 'wifi24' | 'lan' | 'guest' | '';
  signal?: number;
  randomMac: boolean;
  downBps: number;
  upBps: number;
  downTotal: number;
  upTotal: number;
  lastSeen: number;
  guessType: string;
  name: string;
  type: string;
  blocked: boolean;
  direct: boolean;
  priority: boolean;
  downKbps: number;
  upKbps: number;
  vendor?: string;
  ssid?: string;
  wifiGen?: number;
  rxMbps?: number;
  txMbps?: number;
  noise?: number;
  connectedSec?: number;
  onlineSince?: number;
  leaseExpires?: number;
}

export interface Site { domain: string; count: number; first: number; last: number; devices?: number }
export interface SitesResp { enabled: boolean; since: number; sites: Site[]; counts: Record<string, number> }

export interface Schedule {
  id: string;
  macs: string[];
  days: number[];
  from: string;
  to: string;
  enabled: boolean;
}

export interface SystemStats {
  model: string;
  hostname: string;
  firmware: string;
  kernel: string;
  uptimeSec: number;
  cpuPercent: number;
  cores: number;
  load: number[];
  memTotalKb: number;
  memAvailKb: number;
  diskTotalKb: number;
  diskFreeKb: number;
  tempC?: number;
  tempSensor?: string;
  temps?: { name: string; c: number }[];
}

export interface WAN {
  up: boolean;
  proto: string;
  ip: string;
  gateway: string;
  dns: string[];
  device: string;
  rxBps: number;
  txBps: number;
  uptimeSec: number;
}

export interface NetInfo {
  ip: string;
  isp: string;
  ispFa?: string;
  country: string;
  countryCode: string;
  city: string;
  at: number;
  error?: string;
}

export interface Overview {
  system: SystemStats;
  wan: WAN;
  proxy: ProxyStatus;
  split: boolean;
  iranMode?: IranMode;
  devices: { total: number; online: number };
  top: Device[];
  quality: { ext: number; dom: number };
  operator?: NetInfo;
  exit?: NetInfo;
  fwError?: string;
  clock?: { unixMs: number; offsetMin: number };
}

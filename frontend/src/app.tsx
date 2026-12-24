import { signal } from '@preact/signals';
import { useEffect, useErrorBoundary, useRef, useState } from 'preact/hooks';
import type { ComponentChildren } from 'preact';
import {
  Bell, Check, ChevronsLeft, ChevronsRight, Globe, Home as HomeIcon, Languages, LogOut, Menu, Palette, RefreshCw,
  Settings, Shield, Smartphone, Wifi, Lock, Gamepad2, X, Cpu, XCircle, AlertTriangle, Info, Search, Gauge,
  Stethoscope, KeyRound, HardDriveDownload, WifiOff, Moon, Sun,
} from 'lucide-preact';
import { Palette as CmdPalette, type PaletteItem } from './palette';
import { installRipple, transition } from './motion';
import { authed, get, post, type Overview, prefetch } from './api';
import { overview, live, fetchedAt, refreshOverview, startLive, stopLive } from './live';
import { L, lang, setLang, num, ago, dateLocale } from './i18n';
import { Btn, ConfirmHost, Empty, Modal, Toasts, Tween, openLayer, toast } from './ui';
import { Burger, Logo } from './icons';
import { Home } from './pages/Home';
import { Login } from './pages/Login';
import { lazyPage, loadPages } from './lazy';

export type Route = 'home' | 'internet' | 'proxy' | 'devices' | 'wifi' | 'gaming' | 'dns' | 'system';

function readRoute(): Route {
  const r = location.hash.replace(/^#\/?/, '').split('?')[0] as Route;
  return ['home', 'internet', 'proxy', 'devices', 'wifi', 'gaming', 'dns', 'system'].includes(r) ? r : 'home';
}

export const route = signal<Route>(readRoute());
// The full hash: a link to another tab of the same page (#/internet?speed)
// must remount the page so it opens on that tab.
const hashKey = signal(location.hash);
const routeOrder: Route[] = ['home', 'internet', 'proxy', 'devices', 'wifi', 'gaming', 'dns', 'system'];
installRipple();
export function go(r: Route) {
  location.hash = '/' + r;
}
/** goTo opens a page's tab, also when the address already names it (the user moved to another tab since). */
function goTo(path: string) {
  if (location.hash !== '#' + path) location.hash = path;
  else hashKey.value = location.hash + ' ' + Date.now();
}

/** Shared overview, streamed live for the whole app (see live.ts). */
export { overview };
export const noPassword = signal(false);
let refreshers: (() => void)[] = [];
export function onRefresh(f: () => void) {
  refreshers.push(f);
  return () => (refreshers = refreshers.filter((x) => x !== f));
}

// ---- sections: each one is its own file, fetched in the background after login ----
const Internet = lazyPage(() => import('./pages/Internet').then((m) => m.Internet));
const Proxy = lazyPage(() => import('./pages/Proxy').then((m) => m.Proxy));
const Devices = lazyPage(() => import('./pages/Devices').then((m) => m.Devices));
const WifiPage = lazyPage(() => import('./pages/Wifi').then((m) => m.WifiPage));
const Gaming = lazyPage(() => import('./pages/Gaming').then((m) => m.Gaming));
const Dns = lazyPage(() => import('./pages/Dns').then((m) => m.Dns));
const System = lazyPage(() => import('./pages/System').then((m) => m.System));

// ---- theme ----
type Theme = 'light' | 'dark' | 'dawn' | 'green' | 'hacker';
type Preview = { bg: string; elev: string; side: string; border: string; text: string; muted: string; primary: string; second: string };
const themes: { id: Theme; name: () => string; desc: () => string; p: Preview }[] = [
  { id: 'light', name: () => L('روشن', 'Light'), desc: () => L('سبز روشن و تمیز', 'Clean, bright green'),
    p: { bg: '#f1f6f5', elev: '#ffffff', side: '#f8fbfa', border: '#d8e4e1', text: '#0b1f1c', muted: '#b6c9c5', primary: '#0a7a6b', second: '#d9560f' } },
  { id: 'dark', name: () => L('دارک', 'Dark'), desc: () => L('همان تم روشن، نسخهٔ شب', 'The light theme at night'),
    p: { bg: '#0e1012', elev: '#17191c', side: '#131517', border: '#272a2e', text: '#eef0f2', muted: '#3d4247', primary: '#2cc4a9', second: '#ff9850' } },
  { id: 'dawn', name: () => L('سپیده‌دم', 'Dawn'), desc: () => L('کاغذی گرم با نیلی و کهربایی', 'Warm paper, indigo and amber'),
    p: { bg: '#f6f1e8', elev: '#fffdf9', side: '#fbf7f0', border: '#e5ddcd', text: '#1f1a14', muted: '#d3c8b4', primary: '#5b45e0', second: '#d4760a' } },
  { id: 'green', name: () => L('سبز تیره', 'Dark green'), desc: () => L('زمینهٔ سبز نزدیک به سیاه', 'Green, almost black'),
    p: { bg: '#070f0e', elev: '#0e1918', side: '#0a1413', border: '#1a2b29', text: '#e7f3f0', muted: '#2c4541', primary: '#2fd3b5', second: '#ff9850' } },
  { id: 'hacker', name: () => L('هکری', 'Hacker'), desc: () => L('ترمینال سبز فسفری', 'Phosphor-green terminal'),
    p: { bg: '#030805', elev: '#07110b', side: '#040a06', border: '#12301c', text: '#c9f7d6', muted: '#1d4a2b', primary: '#39ff7a', second: '#2f8fe0' } },
];
function initialTheme(): Theme {
  try {
    const t = localStorage.getItem('theme') as Theme;
    if (themes.some((x) => x.id === t)) return t;
  } catch {}
  return 'dark'; // the panel's own look, until another is picked
}
const theme = signal<Theme>(initialTheme());
function applyTheme() {
  document.documentElement.dataset.theme = theme.value;
  // The phone's status and address bars take the page's colour.
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', themes.find((t) => t.id === theme.value)!.p.bg);
}
function setTheme(t: Theme) {
  theme.value = t;
  try { localStorage.setItem('theme', t); } catch {}
  applyTheme();
}
applyTheme();

// ---- sidebar: full or icon rail (desktop) ----
const rail = signal(((): boolean => { try { return localStorage.getItem('sidebar') === 'rail'; } catch { return false; } })());
function toggleRail() {
  rail.value = !rail.value;
  try { localStorage.setItem('sidebar', rail.value ? 'rail' : 'full'); } catch {}
}

function ThemePreview({ t }: { t: Preview }) {
  const v = { '--tp-bg': t.bg, '--tp-elev': t.elev, '--tp-side': t.side, '--tp-border': t.border, '--tp-text': t.text,
    '--tp-muted': t.muted, '--tp-primary': t.primary, '--tp-second': t.second } as Record<string, string>;
  return (
    <div class="tp" style={v} aria-hidden="true">
      <div class="tp-side"><i class="tp-logo" /><i class="tp-nav on" /><i class="tp-nav" /><i class="tp-nav" /><i class="tp-nav" /></div>
      <div class="tp-main">
        <div class="tp-top"><i class="tp-title" /><i class="tp-pill" /></div>
        <div class="tp-grid">
          <div class="tp-card"><i class="tp-line" /><i class="tp-big" /><i class="tp-meter"><b /></i></div>
          <div class="tp-card">
            <svg viewBox="0 0 60 26" preserveAspectRatio="none"><polyline points="0,20 10,16 20,18 30,9 40,12 50,5 60,8" fill="none" stroke={t.primary} stroke-width="2.2" stroke-linejoin="round" stroke-linecap="round" />
              <polyline points="0,24 10,22 20,23 30,18 40,20 50,15 60,17" fill="none" stroke={t.second} stroke-width="2" stroke-linejoin="round" stroke-linecap="round" /></svg>
          </div>
        </div>
      </div>
    </div>
  );
}

function ThemePicker() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Btn icon class="theme-btn" aria-label={L('تم', 'Theme')} title={L('تم', 'Theme')} onClick={() => setOpen(true)}>
        <Palette size={18} />
      </Btn>
      {open && (
        <Modal wide title={<span class="row" style="gap:10px"><Palette size={18} />{L('ظاهر پنل', 'Appearance')}</span>} onClose={() => setOpen(false)}>
          <div class="theme-grid" role="radiogroup" aria-label={L('تم', 'Theme')}>
            {themes.map((t) => (
              <button key={t.id} role="radio" aria-checked={theme.value === t.id}
                class={'theme-card' + (theme.value === t.id ? ' active' : '')} onClick={() => setTheme(t.id)}>
                <ThemePreview t={t.p} />
                <span class="theme-card-foot">
                  <span class="grow">
                    <span class="theme-name">{t.name()}</span>
                    <span class="theme-desc">{t.desc()}</span>
                  </span>
                  <span class="theme-check">{theme.value === t.id && <Check size={14} />}</span>
                </span>
              </button>
            ))}
          </div>
        </Modal>
      )}
    </>
  );
}

/** Clock shows the router's own time (its timezone, its clock), ticking
 *  every second; a dot warns when the router clock is off. */
function Clock() {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const c = overview.value?.clock;
  if (!c) return null;
  const skew = c.unixMs - fetchedAt.value;
  const router = new Date(now + (Number.isFinite(skew) ? skew : 0) + c.offsetMin * 60000);
  const p2 = (n: number) => String(n).padStart(2, '0');
  const date = router.toLocaleDateString(dateLocale(true), { timeZone: 'UTC', weekday: 'short', day: 'numeric', month: 'short' });
  const tz = `UTC${c.offsetMin >= 0 ? '+' : '-'}${p2(Math.floor(Math.abs(c.offsetMin) / 60))}:${p2(Math.abs(c.offsetMin) % 60)}`;
  const sec = router.getUTCSeconds();
  const off = Math.abs(skew) > 120000;
  return (
    <div class={'clock' + (off ? ' off' : '')} title={off
      ? L('ساعت روتر با ساعت این دستگاه بیش از ۲ دقیقه فرق دارد؛ زمان‌بندی‌ها ممکن است درست اجرا نشوند.', 'The router clock differs from this device by over 2 minutes; schedules may run at the wrong time.')
      : L('ساعت روتر', 'Router time')}>
      <div class="clock-time" dir="ltr">
        <span class="clock-hm">{p2(router.getUTCHours())}<span class="clock-sep">:</span>{p2(router.getUTCMinutes())}</span>
        <span class="clock-sec">{p2(sec)}</span>
      </div>
      <div class="clock-bar" aria-hidden="true"><i style={{ transform: `scaleX(${(sec + 1) / 60})`, transition: sec === 0 ? 'none' : undefined }} /></div>
      <div class="clock-meta">{date}<span class="clock-tz" dir="ltr">{tz}</span></div>
      {off && <span class="clock-warn" aria-hidden="true" />}
    </div>
  );
}

interface NavDef {
  id: Route;
  icon: ComponentChildren;
  label: () => string;
  sub: () => string;
}

const navs: NavDef[] = [
  { id: 'home', icon: <HomeIcon size={19} />, label: () => L('خانه', 'Home'), sub: () => L('نمای کلی و وضعیت', 'Overview and status') },
  { id: 'internet', icon: <Globe size={19} />, label: () => L('اینترنت', 'Internet'), sub: () => L('کیفیت خط و تست سرعت', 'Line quality and speed') },
  { id: 'proxy', icon: <Shield size={19} />, label: () => L('اینترنت آزاد', 'Free internet'), sub: () => L('سرورها، تفکیک ایران، محافظت', 'Servers, Iran split, protection') },
  { id: 'devices', icon: <Smartphone size={19} />, label: () => L('دستگاه‌ها', 'Devices'), sub: () => L('سرعت، محدودیت و زمان‌بندی', 'Speed, limits and schedules') },
  { id: 'wifi', icon: <Wifi size={19} />, label: () => L('وای‌فای', 'Wi-Fi'), sub: () => L('۲٫۴ و ۵ گیگاهرتز و مهمان', '2.4 / 5 GHz and guest') },
  { id: 'gaming', icon: <Gamepad2 size={19} />, label: () => L('بازی و کیفیت اتصال', 'Gaming'), sub: () => L('NAT، UPnP، تأخیر و اولویت', 'NAT, UPnP, latency, priority') },
  { id: 'dns', icon: <Lock size={19} />, label: () => L('DNS و امنیت', 'DNS & security'), sub: () => L('DNS امن و ضدتبلیغ', 'Secure DNS, ad blocking') },
  { id: 'system', icon: <Settings size={19} />, label: () => L('سیستم', 'System'), sub: () => L('سخت‌افزار، پشتیبان و رمز', 'Hardware, backup, password') },
];

const groups: { title: () => string; ids: Route[] }[] = [
  { title: () => L('اصلی', 'Main'), ids: ['home', 'internet', 'proxy'] },
  { title: () => L('شبکهٔ خانه', 'Home network'), ids: ['devices', 'wifi', 'gaming', 'dns'] },
  { title: () => L('مدیریت', 'Manage'), ids: ['system'] },
];

// Phone layout (drawer + bottom bar), mirrored from the CSS breakpoint.
const phoneQuery = typeof matchMedia === 'function' ? matchMedia('(max-width: 860px)') : null;
const phone = signal(!!phoneQuery?.matches);
phoneQuery?.addEventListener?.('change', (e) => (phone.value = e.matches));

function proxyDot(o: Overview | null): string | null {
  if (!o) return null;
  switch (o.proxy.mode) {
    case 'connected': return '';
    case 'connecting':
    case 'degraded':
    case 'waiting': return 'warn';
    case 'off': return null;
    default: return 'bad';
  }
}

function NavItem(p: { n: NavDef; active: boolean; onClick: () => void; i?: number }) {
  const o = overview.value;
  let extra: ComponentChildren = null;
  if (p.n.id === 'devices' && o) extra = <span class="nav-badge">{num(o.devices.online)}</span>;
  if (p.n.id === 'internet' && o) extra = <span class={'nav-dot' + (o.wan.up ? '' : ' bad')} />;
  if (p.n.id === 'proxy') {
    const d = proxyDot(o);
    if (d !== null) extra = <span class={'nav-dot' + (d ? ' ' + d : '')} />;
  }
  return (
    <button class={'nav-item' + (p.active ? ' active' : '')} onClick={p.onClick} aria-current={p.active ? 'page' : undefined}
      title={p.n.label()} aria-label={p.n.label()} style={{ '--i': p.i || 0 } as any}>
      <span class="nav-icon">{p.n.icon}</span>
      <span class="grow">
        <div class="nav-label">{p.n.label()}</div>
        <div class="nav-sub">{p.n.sub()}</div>
      </span>
      {extra}
    </button>
  );
}

/** SideStatus: the router at a glance, at the top of the menu. */
function SideStatus() {
  const o = overview.value;
  if (!o) return <div class="side-status skel" aria-hidden="true" />;
  const pd = proxyDot(o);
  const pTone = pd === null ? 'off' : pd === '' ? 'ok' : pd;
  const pText = o.proxy.enabled
    ? ({ connected: L('وصل', 'On'), connecting: L('اتصال…', 'Joining…'), degraded: L('ناپایدار', 'Unstable'), waiting: L('منتظر', 'Waiting'),
        fallback: L('مستقیم', 'Direct'), killswitch: L('قطع', 'Blocked'), safe: L('امن', 'Safe'), off: L('خاموش', 'Off') } as Record<string, string>)[o.proxy.mode] || ''
    : L('خاموش', 'Off');
  const cpu = o.system.cpuPercent;
  return (
    <div class="side-status" aria-label={L('وضعیت روتر', 'Router status')}>
      <div class={'ss-cell ' + (o.wan.up ? 'ok' : 'bad')}>
        <span class="ss-ic"><Globe size={15} /></span>
        <span class="ss-k">{L('اینترنت', 'Internet')}</span>
        <span class="ss-v">{o.wan.up ? L('برقرار', 'Up') : L('قطع', 'Down')}</span>
      </div>
      <div class={'ss-cell ' + pTone}>
        <span class="ss-ic"><Shield size={15} /></span>
        <span class="ss-k">{L('آزاد', 'Proxy')}</span>
        <span class="ss-v">{pText}</span>
      </div>
      <div class="ss-cell info">
        <span class="ss-ic"><Smartphone size={15} /></span>
        <span class="ss-k">{L('دستگاه', 'Devices')}</span>
        <span class="ss-v"><Tween value={o.devices.online} format={(v) => num(v)} /></span>
      </div>
      <div class={'ss-cell ' + (cpu > 85 ? 'bad' : 'violet')}>
        <span class="ss-ic"><Cpu size={15} /></span>
        <span class="ss-k">CPU</span>
        <span class="ss-v ltr"><Tween value={cpu} format={(v) => num(Math.round(v)) + '%'} /></span>
      </div>
    </div>
  );
}

/** PageBoundary keeps a crash in one page from freezing the whole panel. */
function PageBoundary(p: { children: ComponentChildren }) {
  const [error, reset] = useErrorBoundary((e) => console.error(e));
  if (error) {
    return (
      <div class="card card-pad stack" style="align-items:flex-start">
        <div class="card-title">{L('این صفحه با خطا روبه‌رو شد', 'This page hit an error')}</div>
        <div class="small muted mono">{String((error as Error).message || error)}</div>
        <div class="row">
          <Btn kind="primary" onClick={reset}>{L('تلاش دوباره', 'Try again')}</Btn>
          <Btn onClick={() => location.reload()}>{L('بارگذاری مجدد', 'Reload')}</Btn>
        </div>
      </div>
    );
  }
  return <>{p.children}</>;
}

function Events(p: { onClose: () => void }) {
  const evs = [...(overview.value?.proxy.events || [])].reverse();
  return (
    <Modal title={<span class="row" style="gap:10px"><Bell size={18} />{L('رویدادها', 'Events')}</span>} onClose={p.onClose}>
      {evs.length === 0 && <Empty icon={<Bell size={30} />} text={L('هنوز رویدادی ثبت نشده است.', 'No events yet.')} />}
      {evs.length > 0 && (
        <ol class="ev-list">
          {evs.map((e, i) => (
            <li class={'ev ' + e.kind} style={{ '--i': Math.min(i, 12) } as any}>
              <span class="ev-ic">
                {e.kind === 'error' ? <XCircle size={16} /> : e.kind === 'warn' ? <AlertTriangle size={16} /> : <Info size={16} />}
              </span>
              <div class="grow">
                <div class="ltr small" style="text-align:start">{e.msg}</div>
                <div class="tiny faint">{ago(e.at)}</div>
              </div>
            </li>
          ))}
        </ol>
      )}
    </Modal>
  );
}

/**
 * useDrawer: the phone menu. Escape closes it, the page behind it is inert
 * (no focus, no scroll), focus goes into it on open and back to the menu
 * button on close, and a swipe toward its edge closes it.
 */
function useDrawer(open: boolean, close: () => void) {
  const aside = useRef<HTMLElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  useEffect(() => {
    if (!open) return;
    // The page behind turns inert on open, which drops focus to <body>;
    // fall back to the menu button that opened the drawer.
    const a = document.activeElement as HTMLElement | null;
    opener.current = a && a !== document.body ? a : document.querySelector<HTMLElement>('.menu-btn');
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && layer.top()) close(); };
    window.addEventListener('keydown', onKey);
    const layer = openLayer();
    const t = setTimeout(() => aside.current?.querySelector<HTMLElement>('.drawer-close')?.focus({ preventScroll: true }), 60);
    return () => {
      clearTimeout(t);
      window.removeEventListener('keydown', onKey);
      layer.close();
      opener.current?.focus?.({ preventScroll: true });
    };
  }, [open]);

  // Swipe to close: the drawer follows the finger, then snaps.
  useEffect(() => {
    const el = aside.current;
    if (!el || !open) return;
    let x0 = 0, y0 = 0, dx = 0, drag = false, axis: '' | 'x' | 'y' = '';
    const sign = document.documentElement.dir === 'rtl' ? 1 : -1; // closing direction
    const down = (e: TouchEvent) => { x0 = e.touches[0].clientX; y0 = e.touches[0].clientY; dx = 0; drag = true; axis = ''; };
    const move = (e: TouchEvent) => {
      if (!drag) return;
      const mx = e.touches[0].clientX - x0, my = e.touches[0].clientY - y0;
      if (!axis && Math.abs(mx) + Math.abs(my) > 8) axis = Math.abs(mx) > Math.abs(my) ? 'x' : 'y';
      if (axis !== 'x') return;
      dx = Math.max(0, mx * sign);
      el.style.transition = 'none';
      el.style.transform = `translateX(${dx * sign}px)`;
    };
    const up = () => {
      if (!drag) return;
      drag = false;
      el.style.transition = '';
      el.style.transform = '';
      if (axis === 'x' && dx > 70) close();
    };
    el.addEventListener('touchstart', down, { passive: true });
    el.addEventListener('touchmove', move, { passive: true });
    el.addEventListener('touchend', up);
    el.addEventListener('touchcancel', up);
    return () => {
      el.removeEventListener('touchstart', down);
      el.removeEventListener('touchmove', move);
      el.removeEventListener('touchend', up);
      el.removeEventListener('touchcancel', up);
    };
  }, [open]);
  return aside;
}

/** Everything the search box can find: each section, the tabs people look
 * for by name, and the panel-wide actions. */
function paletteItems(openEvents: () => void): PaletteItem[] {
  const pages = L('بخش‌ها', 'Sections'), deep = L('میان‌بُرها', 'Shortcuts'), acts = L('کارها', 'Actions');
  const words: Partial<Record<Route, string>> = {
    home: 'home dashboard overview داشبورد',
    internet: 'internet line quality wan خط اینترنت کیفیت',
    proxy: 'vpn proxy xray v2ray vless server فیلترشکن سرور پروکسی',
    devices: 'devices clients phone limit block دستگاه گوشی محدودیت مسدود',
    wifi: 'wifi wireless ssid password وای فای وایرلس رمز',
    gaming: 'gaming nat upnp ping game بازی پینگ',
    dns: 'dns ads adblock security امنیت تبلیغ',
    system: 'system backup password reboot update firmware سیستم پشتیبان رمز ری استارت آپدیت',
  };
  const items: PaletteItem[] = navs.map((n) => ({
    id: 'go-' + n.id, label: n.label(), hint: n.sub(), icon: n.icon, keys: words[n.id], group: pages, run: () => go(n.id),
  }));
  items.push(
    { id: 'speed', label: L('تست سرعت', 'Speed test'), icon: <Gauge size={18} />, keys: 'speed test سرعت', group: deep, run: () => goTo('/internet?speed') },
    { id: 'diag', label: L('عیب‌یابی اینترنت', 'Diagnose the internet'), icon: <Stethoscope size={18} />, keys: 'diagnose fix troubleshoot مشکل رفع عیب', group: deep, run: () => goTo('/internet?diag') },
    { id: 'wpass', label: L('رمز وای‌فای', 'Wi-Fi password'), icon: <KeyRound size={18} />, keys: 'wifi password key رمز وای فای', group: deep, run: () => go('wifi') },
    { id: 'backup', label: L('پشتیبان و بازگردانی', 'Backup and restore'), icon: <HardDriveDownload size={18} />, keys: 'backup restore پشتیبان', group: deep, run: () => go('system') },
    { id: 'events', label: L('رویدادها', 'Events'), icon: <Bell size={18} />, keys: 'events log رویداد گزارش', group: acts, run: openEvents },
    { id: 'refresh', label: L('بازخوانی اطلاعات', 'Refresh data'), icon: <RefreshCw size={18} />, keys: 'refresh reload', group: acts, run: () => { refreshOverview(); refreshers.forEach((f) => f()); } },
    { id: 'lang', label: lang.value === 'fa' ? 'English' : 'فارسی', hint: L('زبان پنل', 'Panel language'), icon: <Languages size={18} />, keys: 'language زبان', group: acts, run: () => {
      const l = lang.value === 'fa' ? 'en' : 'fa';
      setLang(l);
      post('/settings', { lang: l }).catch(() => {});
    } },
    ...themes.filter((t) => t.id !== theme.value).map((t) => ({
      id: 'theme-' + t.id, label: L('پوستهٔ ', 'Theme: ') + t.name(), hint: t.desc(),
      icon: t.id === 'dark' || t.id === 'green' || t.id === 'hacker' ? <Moon size={18} /> : <Sun size={18} />, keys: 'theme dark light پوسته تم دارک تیره روشن', group: acts, run: () => setTheme(t.id),
    })),
    { id: 'logout', label: L('خروج', 'Log out'), icon: <LogOut size={18} />, keys: 'logout sign out خروج', group: acts, run: async () => {
      await post('/logout').catch(() => {});
      authed.value = false;
    } },
  );
  return items;
}

// The first contact with the router. A 401 shows the login (api.ts sets
// authed); any other failure used to leave the boot logo spinning forever.
const bootFailed = signal(false);
function probe() {
  bootFailed.value = false;
  get<{ noPassword?: boolean }>('/ping').then((d) => (noPassword.value = !!d.noPassword)).catch(() => {});
  get<Overview>('/overview')
    .then((o) => {
      overview.value = o;
      fetchedAt.value = Date.now();
      authed.value = true;
    })
    .catch(() => {
      if (authed.value === null) bootFailed.value = true;
    });
}

export function App() {
  const [menu, setMenu] = useState(false);
  const [showEvents, setShowEvents] = useState(false);
  const [palette, setPalette] = useState(false);
  const [retrying, setRetrying] = useState(false);
  const r = route.value;
  lang.value; // re-render on language change
  const aside = useDrawer(menu, () => setMenu(false));

  useEffect(() => {
    const onHash = () => {
      const next = readRoute();
      const from = routeOrder.indexOf(route.value), to = routeOrder.indexOf(next);
      setMenu(false);
      transition(() => {
        route.value = next;
        hashKey.value = location.hash;
        window.scrollTo(0, 0);
      }, to > from ? 1 : to < from ? -1 : 0);
    };
    window.addEventListener('hashchange', onHash);
    probe();
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  useEffect(() => {
    if (!authed.value) return;
    startLive();
    return stopLive;
  }, [authed.value]);

  // Ctrl+K / Cmd+K anywhere, or "/" outside a text field, opens search.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      const typing = !!t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName));
      if ((e.key === 'k' || e.key === 'K') && (e.ctrlKey || e.metaKey)) { e.preventDefault(); setPalette((v) => !v); }
      else if (e.key === '/' && !typing && !document.body.classList.contains('modal-open')) { e.preventDefault(); setPalette(true); }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  // Tell the user when the router comes back after being unreachable.
  const wasOff = useRef(false);
  useEffect(() => {
    if (live.value === 'off') wasOff.current = true;
    else if (wasOff.current) {
      wasOff.current = false;
      toast(L('ارتباط با روتر دوباره برقرار شد', 'Connected to the router again'));
    }
  }, [live.value]);

  // Leaving the phone layout closes the drawer.
  useEffect(() => { if (!phone.value) setMenu(false); }, [phone.value]);

  // Warm every page's data once logged in, so opening a section shows it at
  // once (no placeholder that jumps when the real content arrives).
  useEffect(() => {
    if (!authed.value) return;
    const t = setTimeout(() => { loadPages(); prefetch(['/proxy', '/devices', '/schedules', '/wifi', '/wifi/networks', '/dns', '/gaming', '/speedtest', '/system', '/quality?window=24h', '/incidents', '/xray', '/geo', '/balance']); }, 400);
    return () => clearTimeout(t);
  }, [authed.value]);

  if (authed.value === null) {
    return (
      <div class="login-wrap">
        {bootFailed.value ? (
          <div class="boot boot-fail" role="alert">
            <Logo size={56} still />
            <b>{L('روتر در دسترس نیست', 'The router is unreachable')}</b>
            <span class="small muted">{L('به شبکهٔ روتر وصل هستید؟ اگر روتر تازه روشن شده، چند ثانیه صبر کنید.', 'Are you on the router’s network? If it just restarted, give it a few seconds.')}</span>
            <Btn kind="primary" onClick={probe}><RefreshCw size={17} />{L('تلاش دوباره', 'Try again')}</Btn>
          </div>
        ) : (
          <div class="boot"><Logo size={64} /><span class="boot-bar" /></div>
        )}
      </div>
    );
  }
  if (!authed.value) return (<><Login /><Toasts /></>);

  const page = {
    home: <Home />,
    internet: <Internet />,
    proxy: <Proxy />,
    devices: <Devices />,
    wifi: <WifiPage />,
    gaming: <Gaming />,
    dns: <Dns />,
    system: <System />,
  }[r];
  const cur = navs.find((n) => n.id === r)!;
  const warnEvents = (overview.value?.proxy.events || []).filter((e) => e.kind !== 'info' && Date.now() / 1000 - e.at < 3600).length;
  const barIds: Route[] = ['home', 'proxy', 'devices', 'wifi'];
  const barIdx = barIds.indexOf(r);
  const hideBehind = phone.value && menu;
  let i = 0;

  return (
    <div class={'app' + (rail.value ? ' rail' : '') + (menu ? ' menu-open' : '')}>
      <div class={'scrim' + (menu ? ' show' : '')} onClick={() => setMenu(false)} aria-hidden="true" />
      <aside ref={aside} id="side-menu" class={'sidebar' + (menu ? ' open' : '')} aria-label={L('منوی اصلی', 'Main menu')}
        {...(phone.value && !menu ? { inert: true, 'aria-hidden': 'true' } : {})}>
        <button class="rail-toggle" onClick={toggleRail}
          aria-label={rail.value ? L('باز کردن منو', 'Expand menu') : L('جمع کردن منو', 'Collapse menu')}
          title={rail.value ? L('باز کردن منو', 'Expand menu') : L('جمع کردن منو', 'Collapse menu')}>
          {(lang.value === 'fa') !== rail.value ? <ChevronsRight size={16} /> : <ChevronsLeft size={16} />}
        </button>
        <div class="side-head">
          <a class="brand" href="#/home" aria-label="ToofanWrt">
            <span class="brand-logo"><Logo size={42} /></span>
            <span class="brand-text">
              <span class="brand-name">Toofan<b>Wrt</b></span>
              <span class="brand-sub">{overview.value?.system.model || L('پنل مدیریت روتر', 'Router panel')}</span>
            </span>
          </a>
          <Btn kind="ghost" icon class="drawer-close" onClick={() => setMenu(false)} aria-label={L('بستن منو', 'Close menu')}>
            <X size={20} />
          </Btn>
        </div>
        <SideStatus />
        <nav class="nav" aria-label={L('بخش‌ها', 'Sections')}>
          {groups.map((g) => (
            <div class="nav-group" key={g.ids[0]}>
              <div class="nav-group-title">{g.title()}</div>
              {g.ids.map((id) => {
                const n = navs.find((x) => x.id === id)!;
                return <NavItem key={id} n={n} i={i++} active={id === r} onClick={() => go(id)} />;
              })}
            </div>
          ))}
        </nav>
        <div class="side-foot">
          <Btn class="grow" onClick={() => {
            const l = lang.value === 'fa' ? 'en' : 'fa';
            setLang(l);
            post('/settings', { lang: l }).catch(() => {});
          }}>
            <Languages size={17} /> {lang.value === 'fa' ? 'English' : 'فارسی'}
          </Btn>
          <ThemePicker />
          <Btn icon class="logout" aria-label={L('خروج', 'Log out')} title={L('خروج', 'Log out')} onClick={async () => {
            await post('/logout').catch(() => {});
            authed.value = false;
          }}>
            <LogOut size={18} />
          </Btn>
        </div>
      </aside>
      <div class="main" {...(hideBehind ? { inert: true } : {})}>
        <header class="topbar">
          <Btn kind="ghost" icon class="mobile-only menu-btn" onClick={() => setMenu(!menu)}
            aria-label={L('منو', 'Menu')} aria-expanded={menu} aria-controls="side-menu">
            <Burger open={menu} />
          </Btn>
          <a class="topbar-logo mobile-only" href="#/home" aria-label="ToofanWrt"><Logo size={30} /></a>
          <div class="topbar-title grow">
            <span class="topbar-icon" key={r}>{cur.icon}</span>
            <span class="truncate">{cur.label()}</span>
          </div>
          <button type="button" class="search-btn" onClick={() => setPalette(true)} aria-label={L('جست‌وجو در پنل', 'Search the panel')} aria-keyshortcuts="Control+K">
            <Search size={17} aria-hidden="true" />
            <span class="search-text">{L('جست‌وجو…', 'Search…')}</span>
            <kbd class="kbd">Ctrl K</kbd>
          </button>
          <Clock />
          <Btn kind="ghost" icon class="bell-btn" aria-label={L('رویدادها', 'Events')} onClick={() => setShowEvents(true)} style="position:relative">
            <Bell size={19} class={warnEvents > 0 ? 'ringing' : undefined} />
            {warnEvents > 0 && <span class="bell-count">{num(Math.min(warnEvents, 9))}</span>}
          </Btn>
          <Btn kind="ghost" icon class="hide-sm" aria-label={L('بازخوانی', 'Refresh')} title={L('بازخوانی', 'Refresh')} onClick={() => {
            refreshOverview();
            refreshers.forEach((f) => f());
          }}>
            <RefreshCw size={18} />
          </Btn>
        </header>
        {live.value === 'off' && (
          <div class="conn-banner" role="alert">
            <span class="cb-ic"><WifiOff size={18} aria-hidden="true" /></span>
            <span class="grow">
              <b>{L('ارتباط با روتر قطع است', 'The router is unreachable')}</b>
              <span class="cb-sub">{L('پنل خودکار دوباره وصل می‌شود؛ اطلاعات روی صفحه ممکن است قدیمی باشد.', 'The panel reconnects by itself; what you see may be out of date.')}</span>
            </span>
            <Btn sm busy={retrying} onClick={async () => {
              setRetrying(true);
              await refreshOverview().catch(() => {});
              setRetrying(false);
            }}>{L('تلاش دوباره', 'Retry')}</Btn>
          </div>
        )}
        <main class="content">
          {noPassword.value && (
            <div class="callout danger" style="margin-bottom:18px">
              <div><b>{L('روتر رمز ندارد!', 'The router has no password!')}</b>
                {L('هر کسی در شبکه می‌تواند وارد پنل شود. از صفحهٔ سیستم یک رمز بگذارید.', 'Anyone on your network can open this panel. Set a password on the System page.')}{' '}
                <a href="#/system">{L('رفتن به سیستم', 'Go to System')}</a></div>
            </div>
          )}
          <PageBoundary key={hashKey.value || r}><div class="page">{page}</div></PageBoundary>
        </main>
      </div>
      <nav class="mobile-bar" aria-label={L('میان‌بُرها', 'Shortcuts')} style={{ '--idx': barIdx } as any} {...(hideBehind ? { inert: true } : {})}>
        {barIdx >= 0 && <span class="mb-ink" aria-hidden="true" />}
        {barIds.map((id) => {
          const n = navs.find((x) => x.id === id)!;
          return (
            <button class={r === id ? 'active' : ''} onClick={() => go(id)} aria-current={r === id ? 'page' : undefined}>
              <span class="mb-icon">{n.icon}</span>
              <span class="mb-label">{n.label()}</span>
            </button>
          );
        })}
        <button class={menu ? 'active' : ''} onClick={() => setMenu(true)} aria-expanded={menu} aria-controls="side-menu">
          <span class="mb-icon"><Menu size={19} /></span>
          <span class="mb-label">{L('بیشتر', 'More')}</span>
        </button>
      </nav>
      {showEvents && <Events onClose={() => setShowEvents(false)} />}
      {palette && <CmdPalette items={paletteItems(() => setShowEvents(true))} onClose={() => setPalette(false)} />}
      <Toasts />
      <ConfirmHost />
    </div>
  );
}

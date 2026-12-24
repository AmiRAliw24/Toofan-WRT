import type { ComponentChildren } from 'preact';
import {
  Activity, Gamepad2, Building2, ChevronLeft, ChevronRight, Clock, Cpu, Gauge as GaugeIcon,
  Globe, KeyRound, Power, RotateCw, Router, Server as ServerIcon, Shield, ShieldAlert, ShieldCheck,
  ShieldOff, Smartphone, Stethoscope, Users, Zap,
} from 'lucide-preact';
import { post, type IranMode, type Overview, type ProxyStatus } from '../api';
import { go, overview } from '../app';
import { live, refreshOverview, wanHist } from '../live';
import { L, duration, lang, num, pct } from '../i18n';
import { Badge, Card, CardHead, Empty, Meter, Skeleton, Spark, Tween, confirmDialog, run, Btn } from '../ui';
import { Dir, Mark, Orb, RingGauge } from '../icons';
import { NetMap } from '../netmap';
import { DeviceRow } from '../devicerow';

export function iranModeText(m: IranMode | undefined) {
  switch (m) {
    case 'tunnel': return L('سایت‌های ایرانی از تونل', 'Iranian sites via tunnel');
    case 'block': return L('سایت‌های ایرانی مسدود', 'Iranian sites blocked');
    default: return L('سایت‌های ایرانی مستقیم', 'Iranian sites direct');
  }
}


export function modeInfo(p: ProxyStatus, wanUp: boolean) {
  const name = p.server?.name || '';
  if (!wanUp) return { tone: 'bad', title: L('اینترنت قطع است', 'Internet is down'), icon: <ShieldOff size={34} /> };
  switch (p.mode) {
    case 'connected':
      return { tone: 'ok', title: L('اینترنت آزاد وصل است', 'Free internet is connected'), icon: <ShieldCheck size={34} />, server: name };
    case 'connecting':
      return { tone: 'warn', title: L('در حال اتصال…', 'Connecting…'), icon: <Shield size={34} class="pulse" /> };
    case 'degraded':
      return { tone: 'warn', title: L('اتصال ناپایدار است؛ نگهبان در حال ترمیم', 'Tunnel unstable; watchdog is recovering'), icon: <ShieldAlert size={34} /> };
    case 'fallback':
      return { tone: 'warn', title: L('سرورها در دسترس نیستند؛ اینترنت مستقیم', 'Servers unreachable; direct internet'), icon: <ShieldAlert size={34} /> };
    case 'waiting':
      return { tone: 'warn', title: L('اینترنت قطع است؛ منتظر برگشتن آن', 'Internet is down; waiting for it'), icon: <ShieldAlert size={34} class="pulse" /> };
    case 'killswitch':
      return { tone: 'bad', title: L('قطع اضطراری فعال است', 'Kill switch engaged'), icon: <ShieldOff size={34} /> };
    case 'safe':
      return { tone: 'bad', title: L('حالت امن: موتور اتصال متوقف شد', 'Safe mode: engine stopped'), icon: <ShieldAlert size={34} /> };
    default:
      return { tone: 'off', title: L('اینترنت مستقیم (فیلترشکن خاموش)', 'Direct internet (proxy off)'), icon: <Globe size={34} /> };
  }
}

/** unitFor picks one unit for a rate, so the number can glide inside it. */
function unitFor(b: number): { div: number; u: string; d: number } {
  if (b < 1000) return { div: 1, u: 'B/s', d: 0 };
  if (b < 1e6) return { div: 1000, u: 'KB/s', d: 1 };
  return { div: 1e6, u: 'MB/s', d: 1 };
}

function Rate(p: { dir: 'down' | 'up'; bps: number }) {
  const u = unitFor(Math.max(0, p.bps || 0));
  return (
    <div class={'rate ' + p.dir}>
      <div class="rate-icon"><Dir d={p.dir} size={18} live={(p.bps || 0) > 4000} /></div>
      <div>
        <div class="rate-label">{p.dir === 'down' ? L('دانلود', 'Download') : L('آپلود', 'Upload')}</div>
        <div class="rate-val ltr"><Tween value={Math.max(0, p.bps || 0)} format={(v) => num(v / u.div, u.d)} /> <span class="rate-unit">{u.u}</span></div>
      </div>
    </div>
  );
}

function Hero({ o }: { o: Overview }) {
  const m = modeInfo(o.proxy, o.wan.up);
  const sub =
    o.proxy.mode === 'connected'
      ? (
          <>
            {L('ترافیک جهانی از ', 'Global traffic goes through ')}
            <bdi style="font-weight:700">{m.server}</bdi>
            {L(' عبور می‌کند', '')}
            {' • ' + iranModeText(o.iranMode || (o.split ? 'direct' : 'tunnel'))}
          </>
        )
      : o.proxy.mode === 'waiting'
        ? L('چیزی ری‌استارت یا تست نمی‌شود؛ وقتی اینترنت برگردد، تونل خودکار وصل می‌شود', 'Nothing is restarted or tested; the tunnel reconnects by itself when the internet is back')
      : o.proxy.lastError && o.proxy.mode !== 'off'
        ? o.proxy.lastError
        : L('همهٔ دستگاه‌ها مستقیم به اینترنت وصل‌اند', 'All devices use the internet directly');
  const hist = wanHist.value;
  const lv = live.value;
  return (
    <Card class={'hero tone-' + m.tone}>
      <div class="hero-glow" aria-hidden="true" />
      <div class="hero-main">
        <Orb tone={m.tone} busy={['connecting', 'waiting', 'degraded'].includes(o.proxy.mode) && o.wan.up} icon={m.icon} label={m.title} />
        <div class="grow">
          <div class="eyebrow">
            <span class={'live-dot ' + lv} aria-hidden="true" />
            {lv === 'live' ? L('وضعیت زنده', 'Live status') : lv === 'poll' ? L('وضعیت', 'Status') : L('ارتباط با روتر قطع است', 'Router unreachable')}
          </div>
          <h2 class="hero-title">{m.title}</h2>
          <div class="hero-sub">{sub}</div>
        </div>
      </div>
      <NetMap o={o} />
      <div class="hero-live">
        <div class="rates">
          <Rate dir="down" bps={o.wan.rxBps} />
          <Rate dir="up" bps={o.wan.txBps} />
        </div>
        <div class="hero-chart">
          <Spark height={72} label={L('نمودار زندهٔ ترافیک', 'Live traffic chart')}
            series={[
              { values: hist.map((x) => x.rx), color: 'var(--chart-1)' },
              { values: hist.map((x) => x.tx), color: 'var(--chart-2)', fill: false },
            ]} />
          <div class="hero-chart-axis" aria-hidden="true"><span>{L('۲ دقیقه پیش', '2 min ago')}</span><span>{L('اکنون', 'now')}</span></div>
        </div>
      </div>
    </Card>
  );
}

function Stat(p: { icon: ComponentChildren; label: string; value: ComponentChildren; sub?: ComponentChildren; children?: ComponentChildren; tone?: string }) {
  return (
    <Card class={'stat' + (p.tone ? ' ' + p.tone : '')}>
      <div class="stat-label"><span class="stat-icon">{p.icon}</span>{p.label}</div>
      <div class="stat-value">{p.value}</div>
      {p.sub && <div class="stat-sub">{p.sub}</div>}
      {p.children}
    </Card>
  );
}

function Quick(p: { icon: ComponentChildren; label: string; onClick: () => void; tone?: string; i: number }) {
  return (
    <button class={'quick-btn' + (p.tone ? ' ' + p.tone : '')} onClick={p.onClick} style={{ '--i': p.i } as any}>
      <span class="quick-icon">{p.icon}</span>
      <span>{p.label}</span>
    </button>
  );
}

function HealthRow(p: { icon: ComponentChildren; label: string; value: string; tone: 'ok' | 'warn' | 'bad' | 'off' }) {
  return (
    <div class={'health ' + p.tone}>
      <span class="health-ic">{p.icon}</span>
      <span class="grow">{p.label}</span>
      <span class="health-v">{p.value}</span>
      {p.tone === 'off' ? <span class="dot off" /> : <Mark ok={p.tone === 'ok'} size={17} class={p.tone === 'warn' ? 'warn' : undefined} />}
    </div>
  );
}

export function Home() {
  const o = overview.value;
  lang.value;
  if (!o) {
    return (
      <div class="stack">
        <Skeleton h={230} />
        <div class="grid g4"><Skeleton /><Skeleton /><Skeleton /><Skeleton /></div>
      </div>
    );
  }
  const p = o.proxy;
  const proxyOn = p.enabled;
  const Chev = lang.value === 'fa' ? ChevronLeft : ChevronRight;

  const toggleProxy = async () => {
    if (proxyOn && !(await confirmDialog(L('اینترنت آزاد برای همهٔ دستگاه‌ها خاموش شود؟', 'Turn off the free internet for all devices?')))) return;
    await run(() => post('/proxy/settings', { enabled: !proxyOn }), proxyOn ? L('خاموش شد', 'Turned off') : L('روشن شد', 'Turned on'));
    refreshOverview();
  };

  const tunnelTone = p.mode === 'connected' ? 'ok' : p.mode === 'off' ? 'off' : p.mode === 'connecting' || p.mode === 'degraded' ? 'warn' : 'bad';
  const tunnelText = {
    connected: L('فعال', 'Active'),
    connecting: L('در حال اتصال', 'Connecting'),
    degraded: L('ناپایدار', 'Unstable'),
    fallback: L('مستقیم (پشتیبان)', 'Direct (fallback)'),
    killswitch: L('قطع اضطراری', 'Kill switch'),
    waiting: L('منتظر اینترنت', 'Waiting for internet'),
    safe: L('حالت امن', 'Safe mode'),
    off: L('خاموش', 'Off'),
  }[p.mode];

  const memPct = (1 - o.system.memAvailKb / Math.max(1, o.system.memTotalKb)) * 100;
  const memLow = o.system.memAvailKb / Math.max(1, o.system.memTotalKb) < 0.1;
  const cpu = o.system.cpuPercent;
  const cpuHist = wanHist.value.map((x) => x.cpu);
  const cpuAvg = cpuHist.length ? cpuHist.reduce((x, y) => x + y, 0) / cpuHist.length : cpu;
  const cpuColor = cpu > 85 ? 'var(--danger-strong)' : cpu > 60 ? 'var(--warn)' : 'var(--primary)';

  return (
    <div class="stack">
      <h1 class="sr-only">{L('خانه', 'Home')}</h1>
      <Hero o={o} />
      {o.fwError && (
        <div class="callout danger">
          <ShieldAlert size={20} />
          <div><b>{L('خطای فایروال', 'Firewall error')}</b><span class="mono">{o.fwError}</span></div>
        </div>
      )}

      <div class="grid g4 stats">
        <Stat icon={<Smartphone size={17} />} label={L('دستگاه متصل', 'Devices online')} tone="info"
          value={<Tween value={o.devices.online} format={(v) => num(v)} />}
          sub={L(`از ${num(o.devices.total)} دستگاه شناخته‌شده`, `of ${o.devices.total} known`)}>
          <Meter value={(o.devices.online / Math.max(1, o.devices.total)) * 100} color="var(--info)" />
        </Stat>
        <Stat icon={<Shield size={17} />} label={L('اینترنت آزاد', 'Free internet')} tone={proxyOn ? (p.mode === 'connected' ? 'ok' : 'warn') : undefined}
          value={<span class="stat-state"><span class={'live-dot ' + (proxyOn ? (p.mode === 'connected' ? 'live' : 'warn') : '')} />{proxyOn ? tunnelText : L('خاموش', 'Off')}</span>}
          sub={p.server ? <span class="truncate" dir="auto" style="display:block">{p.server.name}{p.latencyMs > 0 ? ` · ${num(p.latencyMs)}ms` : ''}</span> : '—'}>
          <button class={'stat-action' + (proxyOn ? ' on' : '')} onClick={toggleProxy} aria-label={proxyOn ? L('خاموش کردن فیلترشکن', 'Turn proxy off') : L('روشن کردن فیلترشکن', 'Turn proxy on')}>
            <Power size={15} />{proxyOn ? L('خاموش کن', 'Turn off') : L('روشن کن', 'Turn on')}
          </button>
        </Stat>
        <Stat icon={<Cpu size={17} />} label={L('بار پردازنده', 'CPU load')} tone={cpu > 85 ? 'bad' : 'violet'}
          value={<span class="ring-stat">
            <RingGauge value={cpu} size={58} stroke={6} color={cpuColor} label={L('بار پردازنده', 'CPU load')}>
              <Tween value={cpu} format={(v) => num(Math.round(v))} class="ring-num" />
            </RingGauge>
            <span class="ring-side">
              <span class="stat-value-sm">{L(`${num(o.system.cores)} هسته`, `${o.system.cores} cores`)}</span>
              <span class="stat-sub">{L(`میانگین ۲ دقیقه ${pct(cpuAvg)}`, `2-min avg ${pct(cpuAvg)}`)}</span>
            </span>
          </span>}>
          <div class="stat-spark">
            <Spark height={28} max={100} label={L('بار پردازنده در ۲ دقیقهٔ اخیر', 'CPU over the last 2 minutes')}
              series={[{ values: wanHist.value.map((x) => x.cpu), color: cpuColor }]} />
          </div>
        </Stat>
        <Stat icon={<Clock size={17} />} label={L('روشن از', 'Uptime')} tone="warmth"
          value={<span class="ring-stat">
            <RingGauge value={memPct} size={58} stroke={6} color={memLow ? 'var(--warn)' : 'var(--chart-2)'} label={L('حافظهٔ پر', 'Memory used')}>
              <span class="ring-num">{num(Math.round(memPct))}<small>%</small></span>
            </RingGauge>
            <span class="ring-side">
              <span class="stat-value-sm">{duration(o.system.uptimeSec)}</span>
              <span class="stat-sub">{L('مصرف حافظه', 'memory in use')}</span>
            </span>
          </span>} />
      </div>

      <Card class="quick-card">
        <CardHead icon={<Zap size={20} />} title={L('کارهای پرکاربرد', 'Quick actions')} sub={L('آنچه بیشتر از همه لازم می‌شود، یک کلیک دورتر', 'The things you need most, one click away')} />
        <div class="quick">
          <Quick i={0} icon={<GaugeIcon size={24} />} tone="info" label={L('تست سرعت', 'Speed test')} onClick={() => (location.hash = '/internet?speed')} />
          <Quick i={1} icon={<Power size={24} />} tone={proxyOn ? 'on' : 'ok'} label={proxyOn ? L('خاموش کردن فیلترشکن', 'Turn proxy off') : L('روشن کردن فیلترشکن', 'Turn proxy on')} onClick={toggleProxy} />
          <Quick i={2} icon={<KeyRound size={24} />} tone="warn" label={L('رمز وای‌فای', 'Wi-Fi password')} onClick={() => go('wifi')} />
          <Quick i={3} icon={<Users size={24} />} tone="violet" label={L('دستگاه‌ها', 'Devices')} onClick={() => go('devices')} />
          <Quick i={4} icon={<Gamepad2 size={24} />} label={L('بازی', 'Gaming')} onClick={() => go('gaming')} />
          <Quick i={5} icon={<Stethoscope size={24} />} tone="info" label={L('عیب‌یابی', 'Diagnose')} onClick={() => (location.hash = '/internet?diag')} />
          <Quick i={6} icon={<RotateCw size={24} />} tone="danger" label={L('راه‌اندازی مجدد', 'Restart')} onClick={async () => {
            if (await confirmDialog(L('روتر راه‌اندازی مجدد شود؟ حدود یک دقیقه اینترنت قطع می‌شود.', 'Restart the router? Internet drops for about a minute.'), true)) {
              run(() => post('/system/reboot'), L('در حال راه‌اندازی مجدد…', 'Restarting…'));
            }
          }} />
        </div>
      </Card>

      <div class="grid g2">
        <Card>
          <CardHead icon={<Smartphone size={20} />} tone="violet" title={L('پرمصرف‌ترین دستگاه‌ها', 'Top devices')}
            action={<Btn sm onClick={() => go('devices')}>{L('همه', 'All')} <Chev size={16} /></Btn>} />
          {o.top.length === 0 && <Empty icon={<Smartphone size={28} />} text={L('هنوز دستگاهی ترافیک نداشته است', 'No device traffic yet')} />}
          {o.top.map((d) => <DeviceRow d={d} compact />)}
        </Card>
        <Card>
          <CardHead icon={<Activity size={20} />} tone="ok" title={L('سلامت اتصال', 'Connection health')}
            action={<Btn sm onClick={() => go('internet')}>{L('جزئیات', 'Details')} <Chev size={16} /></Btn>} />
          <div class="card-body health-list">
            <HealthRow icon={<Router size={16} />} label={L('اتصال به اینترنت', 'Internet link')} value={o.wan.up ? L('برقرار', 'Up') : L('قطع', 'Down')} tone={o.wan.up ? 'ok' : 'bad'} />
            <HealthRow icon={<Shield size={16} />} label={L('تونل', 'Tunnel')} value={tunnelText} tone={tunnelTone} />
            <HealthRow icon={<Building2 size={16} />} label={L('شبکهٔ داخلی', 'Domestic')} value={o.quality.dom >= 0 ? num(o.quality.dom) + ' ms' : L('بدون پاسخ', 'No response')} tone={o.quality.dom >= 0 ? 'ok' : 'bad'} />
            <HealthRow icon={<Globe size={16} />} label={L('شبکهٔ خارجی', 'International')} value={o.quality.ext >= 0 ? num(o.quality.ext) + ' ms' : L('بدون پاسخ', 'No response')} tone={o.quality.ext >= 0 ? 'ok' : 'bad'} />
            <HealthRow icon={<ShieldCheck size={16} />} label={L('فایروال', 'Firewall')} value={o.fwError ? L('خطا', 'Error') : L('سالم', 'Healthy')} tone={o.fwError ? 'bad' : 'ok'} />
            <HealthRow icon={<ServerIcon size={16} />} label={L('حافظه', 'Memory')} value={pct(memPct)} tone={memLow ? 'warn' : 'ok'} />
          </div>
        </Card>
      </div>
      {p.mode === 'killswitch' && (
        <div class="callout danger"><ShieldOff size={20} /><div>
          <b>{L('قطع اضطراری', 'Kill switch')}</b>
          {L('هیچ سروری جواب نمی‌دهد و چون قطع اضطراری روشن است، ترافیک خارجی مسدود شده. سایت‌های ایرانی کار می‌کنند.', 'No server responds and the kill switch is on, so foreign traffic is blocked. Iranian sites still work.')}
        </div></div>
      )}
      <div class="tiny faint" style="text-align:center">
        <Badge>{o.system.firmware}</Badge>
      </div>
    </div>
  );
}

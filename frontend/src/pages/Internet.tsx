import { useEffect, useState } from 'preact/hooks';
import {
  Activity, CheckCircle2, CircleSlash, Flag, Gauge as GaugeIcon, Globe, History, LineChart as LineIcon, Play, Settings2, Stethoscope, Timer, Waypoints, Wrench, XCircle,
} from 'lucide-preact';
import { get, post, usePoll } from '../api';
import { UplinkCard, WanCard } from './Network';
import { BalanceCard } from './Balance';
import { SpeedTest } from './SpeedTest';
import { onRefresh, overview } from '../app';
import { L, ago, clock, lang, num, pct } from '../i18n';
import { errText } from '../errors';
import { Badge, Btn, Card, CardHead, LineChart, PageHead, Seg, Skeleton, Tabs, run } from '../ui';
import { Mark } from '../icons';

interface QualityReport {
  samples: { t: number; ext: number; dom: number }[];
  stability: number;
  domesticUp: number;
  foreignUp: number;
  avgExt: number;
  avgDom: number;
  lastExt: number;
  lastDom: number;
}

function Stat(p: { icon: any; label: string; value: string; tone?: string }) {
  return (
    <Card class="stat">
      <div class="stat-label">{p.icon}{p.label}</div>
      <div class="stat-value" style={{ color: p.tone }}>{p.value}</div>
    </Card>
  );
}

function Quality() {
  const [win, setWin] = useState<'24h' | '7d'>('24h');
  const { data, error, reload } = usePoll<QualityReport>(`/quality?window=${win}`, 60000);
  useEffect(() => onRefresh(reload), [reload]);
  const tone = (v: number) => (v >= 99 ? 'var(--ok)' : v >= 95 ? 'var(--warn)' : 'var(--danger-strong)');
  return (
    <div class="stack">
      <Card>
        <CardHead icon={<LineIcon size={20} />} title={L('کیفیت شبکه', 'Network quality')}
          sub={L('تأخیر و دسترسی، هر دقیقه توسط خود روتر ثبت می‌شود', 'Latency and reachability, measured every minute by the router itself')}
          action={<Seg value={win} onChange={setWin} items={[{ id: '24h', label: L('۲۴ ساعت', '24 h') }, { id: '7d', label: L('یک هفته', '7 days') }]} />} />
        <div class="card-body">
          {!data ? <Skeleton h={100} error={error} retry={reload} /> : (
            <div class="grid g4" style="gap:12px">
              <Stat icon={<Waypoints size={16} />} label={L('پایداری خط', 'Stability')} value={pct(data.stability, 1)} tone={tone(data.stability)} />
              <Stat icon={<Flag size={16} />} label={L('دسترسی داخلی', 'Domestic reach')} value={pct(data.domesticUp, 1)} tone={tone(data.domesticUp)} />
              <Stat icon={<Globe size={16} />} label={L('دسترسی خارجی', 'Foreign reach')} value={pct(data.foreignUp, 1)} tone={tone(data.foreignUp)} />
              <Stat icon={<Timer size={16} />} label={L('میانگین تأخیر خارجی', 'Avg. foreign latency')} value={`${num(data.avgExt)} ms`} />
            </div>
          )}
        </div>
      </Card>
      <Card class="chart-card">
        <div class="chart-head">
          <div class="card-title">{L('تأخیر خارجی', 'International latency')}</div>
          <div class="chart-val">{data && data.lastExt >= 0 ? `${num(data.lastExt)} ms` : '—'}</div>
        </div>
        <div class="tiny faint" style="margin-bottom:8px">
          {overview.value?.proxy.mode === 'connected' ? L('از داخل تونل، با درخواست واقعی', 'Through the tunnel with a real request') : L('اتصال مستقیم', 'Direct connection')}
        </div>
        <LineChart points={(data?.samples || []).map((s) => ({ t: s.t, v: s.ext }))} color="var(--chart-1)" loading={!data} />
      </Card>
      <Card class="chart-card">
        <div class="chart-head">
          <div class="card-title">{L('تأخیر داخلی', 'Domestic latency')}</div>
          <div class="chart-val">{data && data.lastDom >= 0 ? `${num(data.lastDom)} ms` : '—'}</div>
        </div>
        <div class="tiny faint" style="margin-bottom:8px">{L('آپارات، دیجی‌کالا و دیوار', 'Aparat, Digikala and Divar')}</div>
        <LineChart points={(data?.samples || []).map((s) => ({ t: s.t, v: s.dom }))} color="var(--chart-2)" loading={!data} />
      </Card>
      <div class="callout info small">
        <Activity size={18} />
        <div>{L('خطوط قرمز عمودی یعنی آن دقیقه پاسخی نیامد. اگر هر دو نمودار هم‌زمان قرمز شوند، مشکل از خط یا مودم است؛ اگر فقط خارجی قرمز شود، مشکل از سرور یا فیلترینگ است.',
          'Red vertical lines mark minutes with no response. If both charts go red together, the line or modem is at fault; if only international does, it’s the server or filtering.')}</div>
      </div>
    </div>
  );
}

interface Step { id: string; status: 'ok' | 'fail' | 'skip'; ms?: number; detail?: string; fixable?: boolean }
interface FixResult { id: string; fixed: boolean; action: string; reason?: string; detail?: string; report: DiagReport }
interface DiagReport { steps: Step[]; rootCause: string; at: number }
interface Incident { kind: string; start: number; end?: number }

const stepInfo = (id: string) => ({
  wan: { t: L('اتصال روتر به مودم', 'Router ↔ modem link'), h: L('کابل WAN یا خود مودم را بررسی کنید؛ مودم را یک بار خاموش و روشن کنید.', 'Check the WAN cable or the modem; power-cycle the modem.') },
  gateway: { t: L('پاسخ مودم', 'Modem responds'), h: L('مودم روشن است ولی جواب نمی‌دهد؛ مودم را ری‌استارت کنید.', 'The modem is up but silent; restart it.') },
  'isp-dns': { t: L('DNS اپراتور', 'ISP DNS'), h: L('DNS اپراتور جواب نمی‌دهد؛ معمولاً یعنی خط اینترنت قطع است.', 'The ISP DNS is silent; usually the line itself is down.') },
  domestic: { t: L('اینترنت داخلی', 'Domestic internet'), h: L('سایت‌های ایرانی هم باز نمی‌شوند؛ مشکل از خط یا اپراتور است.', 'Even Iranian sites fail: the line or the ISP is at fault.') },
  foreign: { t: L('اینترنت بین‌الملل (مستقیم)', 'International (direct)'), h: L('مسیر مستقیم خارجی بسته است؛ با اینترنت آزاد مشکلی نیست.', 'The direct international route is blocked; fine when the free internet works.') },
  engine: { t: L('موتور اینترنت آزاد', 'Free-internet engine'), h: L('هیچ سروری جواب نمی‌دهد؛ سرورها را آزمایش کنید یا اشتراک را به‌روز کنید.', 'No server answers; test servers or update the subscription.') },
  tunnel: { t: L('عبور ترافیک از تونل', 'Traffic through the tunnel'), h: L('تونل وصل است ولی ترافیک رد نمی‌شود؛ سرور دیگری انتخاب کنید.', 'The tunnel is up but passes no traffic; pick another server.') },
  'tunnel-dns': { t: L('DNS امن از تونل', 'Secure DNS via tunnel'), h: L('DNS داخل تونل جواب نمی‌دهد؛ DNS دیگری در صفحهٔ DNS انتخاب کنید.', 'DNS inside the tunnel fails; choose another provider on the DNS page.') },
  'lan-dns': { t: L('DNS روتر برای دستگاه‌ها', 'Router DNS for devices'), h: L('دستگاه‌ها نمی‌توانند آدرس سایت‌ها را پیدا کنند؛ پنل خودش DNS را بازیابی می‌کند. اگر ادامه داشت روتر را ری‌استارت کنید.', 'Devices can’t look up sites; the panel recovers DNS on its own. If it persists, restart the router.') },
  'iran-direct': { t: L('سایت‌های ایرانی مستقیم', 'Iranian sites direct'), h: L('یک سایت ایرانی از مسیر مستقیم باز نشد؛ جزئیات همین خط علت را می‌گوید (آدرس غیرایرانی یعنی DNS از خارج جواب داده).', 'An Iranian site did not open directly; the detail on this line says why (a non-Iranian address means DNS answered from abroad).') },
  firewall: { t: L('فایروال پنل', 'Panel firewall'), h: L('قوانین فایروال اعمال نشده؛ پنل را ری‌استارت کنید.', 'Firewall rules are not loaded; restart the panel.') },
  packages: { t: L('بسته‌های لازم پنل', 'Packages the panel needs'), h: L('بعضی بسته‌ها (مثل rpcd یا TPROXY) نصب نیستند؛ «رفع» آن‌ها را از سرور OpenWrt نصب می‌کند.', 'Some packages (like rpcd or TPROXY) are missing; “Fix” installs them from OpenWrt’s server.') },
  web: { t: L('پنل روی پورت ۸۰', 'Panel on port 80'), h: L('برنامهٔ دیگری (مثلاً LuCI) پورت ۸۰ را گرفته؛ «رفع» آن را به پورت ۸۰۸۱ می‌برد.', 'Another program (e.g. LuCI) holds port 80; “Fix” moves it to port 8081.') },
} as Record<string, { t: string; h: string }>)[id] || { t: id, h: '' };

const fixAction = (a: string) => ({
  'restart-wan': L('اتصال اینترنت روتر دوباره برقرار شد', 'The router’s internet connection was restarted'),
  'refresh-servers': L('اشتراک‌ها به‌روز و سرورها دوباره آزمایش شدند', 'Subscriptions updated and servers re-tested'),
  'switch-server': L('سرورها دوباره آزمایش و بهترین انتخاب شد', 'Servers re-tested and the best one picked'),
  'restart-engine': L('موتور اینترنت آزاد دوباره راه‌اندازی شد', 'The free-internet engine was restarted'),
  'restart-dns': L('DNS روتر دوباره راه‌اندازی شد', 'The router’s DNS was restarted'),
  'reload-iran': L('فهرست ایران و DNS دوباره بارگذاری شد', 'Iran lists and DNS reloaded'),
  'reload-firewall': L('فایروال دوباره اعمال شد', 'The firewall was re-applied'),
  'install-packages': L('بسته‌های جاافتاده نصب شد', 'Missing packages installed'),
  'free-port': L('پورت ۸۰ برای پنل آزاد شد', 'Port 80 freed for the panel'),
} as Record<string, string>)[a] || a;

const fixReason = (r?: string) => ({
  cable: L('روتر به مودم وصل نمی‌شود: کابل WAN و روشن بودن مودم را بررسی کنید.', 'The router can’t reach the modem: check the WAN cable and that the modem is on.'),
  modem: L('مشکل از مودم یا خط اینترنت است: مودم را خاموش و روشن کنید یا با اپراتور تماس بگیرید.', 'The modem or the line is at fault: power-cycle the modem or call your ISP.'),
  servers: L('هیچ سروری جواب نداد: سرور یا اشتراک جدید اضافه کنید.', 'No server answered: add a new server or subscription.'),
  'dns-provider': L('DNS انتخابی از داخل تونل جواب نمی‌دهد: در صفحهٔ DNS یکی دیگر انتخاب کنید.', 'The chosen DNS doesn’t answer through the tunnel: pick another on the DNS page.'),
  'package-server': L('روتر به سرور بسته‌های OpenWrt دسترسی ندارد؛ بعداً خودش دوباره تلاش می‌کند.', 'The router can’t reach OpenWrt’s package server; it retries later by itself.'),
  'other-program': L('برنامهٔ دیگری پورت ۸۰ را گرفته که پنل نمی‌تواند جابه‌جایش کند.', 'Another program holds port 80 and the panel can’t move it.'),
  'not-fixable': L('این مورد دست روتر نیست.', 'This is outside the router’s control.'),
} as Record<string, string>)[r || ''] || L('نتوانستم رفعش کنم.', 'I couldn’t fix it.');

/** IncidentSummary answers "how bad is it" for the last 7 days before the long list. */
function IncidentSummary({ list }: { list: Incident[] }) {
  const now = Date.now() / 1000;
  const from = now - 7 * 86400;
  const kinds = ['line', 'international', 'tunnel'].map((k) => {
    const xs = list.filter((x) => x.kind === k && (x.end || now) > from);
    return { k, n: xs.length, sec: xs.reduce((a, x) => a + (x.end || now) - Math.max(x.start, from), 0) };
  }).filter((x) => x.n > 0);
  if (!kinds.length) return null;
  return (
    <div class="card-body row wrap" style="gap:8px;padding-bottom:6px">
      <span class="small muted">{L('۷ روز گذشته:', 'Last 7 days:')}</span>
      {kinds.map((x) => <Badge key={x.k} tone={x.k === 'line' ? 'danger' : 'warn'}>{incidentLabel(x.k)}: {L(`${num(x.n)} بار، ${dur(x.sec)}`, `${x.n}×, ${dur(x.sec)}`)}</Badge>)}
    </div>
  );
}

const incidentLabel = (k: string) => ({
  line: L('قطعی کامل خط', 'Line outage'),
  international: L('قطعی اینترنت بین‌الملل', 'International outage'),
  tunnel: L('قطعی تونل', 'Tunnel outage'),
} as Record<string, string>)[k] || k;

function dur(sec: number) {
  if (sec < 60) return L(`${num(sec)} ثانیه`, `${sec}s`);
  if (sec < 3600) return L(`${num(Math.round(sec / 60))} دقیقه`, `${Math.round(sec / 60)} min`);
  return L(`${num(sec / 3600, 1)} ساعت`, `${(sec / 3600).toFixed(1)} h`);
}

function Diagnostics() {
  const [rep, setRep] = useState<DiagReport | null>(null);
  const [busy, setBusy] = useState(false);
  const [fixing, setFixing] = useState('');
  const [fixed, setFixed] = useState<Record<string, FixResult>>({});
  const inc = usePoll<Incident[]>('/incidents', 0);
  const [shown, setShown] = useState(15);
  const [diagErr, setDiagErr] = useState('');
  const fix = async (id: string) => {
    setFixing(id);
    const r = await run(() => post<FixResult>('/diag/fix', { id }));
    setFixing('');
    if (!r) return;
    setRep(r.report);
    setFixed((m) => ({ ...m, [id]: r }));
  };
  const fixBtn = (s: Step) => s.fixable && (
    <Btn sm kind={fixing === s.id ? undefined : 'primary'} busy={fixing === s.id} disabled={!!fixing && fixing !== s.id} onClick={() => fix(s.id)}>
      <Wrench size={14} />{fixing === s.id ? L('در حال رفع…', 'Fixing…') : L('رفع', 'Fix')}
    </Btn>
  );
  const runDiag = async () => {
    setBusy(true);
    setDiagErr('');
    try { setRep(await get<DiagReport>('/diag')); } catch (e: any) { setDiagErr(errText(e.message)); }
    setBusy(false);
  };
  useEffect(() => { runDiag(); }, []);
  const root = rep?.steps.find((s) => s.id === rep.rootCause);
  return (
    <div class="stack">
      <Card>
        <CardHead icon={<Stethoscope size={20} />} title={L('عیب‌یابی لایه‌به‌لایه', 'Layer-by-layer diagnosis')}
          sub={L('از کابل مودم تا DNS داخل تونل؛ اولین حلقهٔ خراب، ریشهٔ مشکل است', 'From the modem cable to DNS inside the tunnel; the first broken link is the root cause')}
          action={<Btn sm kind="primary" busy={busy} onClick={runDiag}><Play size={15} />{L('بررسی دوباره', 'Run again')}</Btn>} />
        {rep && (
          <div class="card-body" style="padding-bottom:6px">
            {root ? (
              <div class="callout danger"><XCircle size={20} /><div>
                <b>{L('ریشهٔ مشکل: ', 'Root cause: ')}{stepInfo(root.id).t}</b>
                {stepInfo(root.id).h}
                {root.detail && <div class="tiny mono" style="margin-top:4px">{root.detail}</div>}
                {root.fixable && <div style="margin-top:8px">{fixBtn(root)}</div>}
              </div></div>
            ) : (
              <div class="callout ok"><CheckCircle2 size={20} /><div><b>{L('همه چیز سالم است', 'Everything is healthy')}</b>{L('همهٔ حلقه‌های اتصال جواب دادند.', 'Every link in the chain answered.')}</div></div>
            )}
          </div>
        )}
        {!rep && <div class="card-body"><Skeleton h={200} error={diagErr} retry={runDiag} /></div>}
        {rep?.steps.map((s, i) => (
          <div class="list-item step-row" key={s.id}>
            <span class="faint small" style="width:18px">{num(i + 1)}</span>
            {s.status === 'ok' ? <CheckCircle2 size={20} style="color:var(--ok)" /> : s.status === 'fail' ? <XCircle size={20} style="color:var(--danger-strong)" /> : <CircleSlash size={20} class="faint" />}
            <div class="grow" style="min-width:0">
              <div style="font-weight:700">{stepInfo(s.id).t}</div>
              {s.detail && <div class="tiny faint ltr step-detail" style="text-align:start">{s.detail}</div>}
              {fixed[s.id] && (fixed[s.id].fixed
                ? <div class="tiny mark-line" style="color:var(--ok);margin-top:3px"><Mark ok size={14} />{L('رفع شد: ', 'Fixed: ')}{fixAction(fixed[s.id].action)}</div>
                : <div class="tiny mark-line" style="color:var(--danger-strong);margin-top:3px"><Mark ok={false} size={14} />{L('نتوانستم رفعش کنم. ', 'I couldn’t fix it. ')}{fixReason(fixed[s.id].reason)}</div>)}
            </div>
            {s.status === 'fail' && fixBtn(s)}
            {s.status === 'skip' ? <span class="tiny faint">{L('رد شد', 'skipped')}</span> : s.ms ? <span class="small mono faint">{s.ms} ms</span> : null}
          </div>
        ))}
      </Card>
      <Card>
        <CardHead icon={<History size={20} />} title={L('تاریخچهٔ مشکلات', 'Problem history')} sub={L('قطعی‌های ۶۰ روز گذشته که روتر ثبت کرده', 'Outages recorded by the router over the last 60 days')} />
        {inc.data && inc.data.length === 0 && <div class="card-body muted">{L('مشکلی ثبت نشده است.', 'No problems recorded.')}</div>}
        {!inc.data && inc.error && <Skeleton error={inc.error} retry={inc.reload} />}
        {(inc.data || []).length > 0 && <IncidentSummary list={inc.data!} />}
        {(inc.data || []).slice(0, shown).map((x) => (
          <div class="list-item" key={x.kind + x.start}>
            <span class={'dot' + (x.end ? ' warn' : ' bad pulse')} />
            <div class="grow">
              <div style="font-weight:700">{incidentLabel(x.kind)}</div>
              <div class="tiny faint">{ago(x.start)} · {clock(x.start)}</div>
            </div>
            {x.end ? <Badge>{dur(x.end - x.start)}</Badge> : <Badge tone="danger">{L('ادامه دارد', 'ongoing')}</Badge>}
          </div>
        ))}
        {(inc.data || []).length > shown && (
          <div class="card-foot"><Btn sm onClick={() => setShown(shown + 50)}>{L(`نمایش بیشتر (${num(inc.data!.length - shown)} مورد دیگر)`, `Show more (${inc.data!.length - shown} left)`)}</Btn></div>
        )}
      </Card>
    </div>
  );
}

export function Internet() {
  const initial = location.hash.includes('speed') ? 'speed' : location.hash.includes('diag') ? 'diag' : location.hash.includes('setup') ? 'setup' : 'quality';
  const [tab, setTab] = useState<'quality' | 'speed' | 'diag' | 'setup'>(initial);
  lang.value;
  return (
    <div class="stack">
      <PageHead art="internet" title={L('اینترنت', 'Internet')} sub={L('اتصال به اینترنت، سرعت واقعی خط و کیفیت آن در طول زمان', 'Your connection, real line speed and quality over time')} />
      <Tabs value={tab} onChange={setTab} items={[
        { id: 'quality', label: L('کیفیت خط', 'Line quality'), icon: <LineIcon size={17} /> },
        { id: 'speed', label: L('تست سرعت', 'Speed test'), icon: <GaugeIcon size={17} /> },
        { id: 'diag', label: L('عیب‌یابی', 'Diagnose'), icon: <Stethoscope size={17} /> },
        { id: 'setup', label: L('تنظیم اتصال', 'Connection setup'), icon: <Settings2 size={17} /> },
      ]} />
      {tab === 'quality' ? <Quality /> : tab === 'speed' ? <SpeedTest /> : tab === 'diag' ? <Diagnostics /> : <div class="stack"><BalanceCard /><WanCard /><UplinkCard /></div>}
    </div>
  );
}

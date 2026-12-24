import { useEffect, useState } from 'preact/hooks';
import { Activity, EyeOff, Globe2, Info, KeyRound, Lock, RefreshCw, ShieldBan } from 'lucide-preact';
import { post, usePoll } from '../api';
import { onRefresh } from '../app';
import { L, ago, lang, num } from '../i18n';
import { Badge, Btn, Card, CardHead, Field, PageHead, Setting, Skeleton, Toggle, run, toast } from '../ui';
import { Mark } from '../icons';

interface Provider { id: string; name: string; nameFa: string; servers: string[] | null; doh?: string; domestic: boolean; paid?: boolean; note?: string; noteFa?: string }
interface DnsResult { id: string; ok: boolean; ms: number; server?: string; bypass?: boolean; error?: string }
interface DnsCfg { provider: string; custom: string; mode: string; blockAds: boolean; blockMalware?: boolean; logSites: boolean; clientDns?: boolean }
interface DnsResp { config: DnsCfg; providers: Provider[]; tunnel: boolean; isp: string[] | null; ispIgnored?: string[] | null; lockWan: boolean; listUpdated?: number }

export function Dns() {
  const { data, error, reload } = usePoll<DnsResp>('/dns', 10000);
  const [custom, setCustom] = useState<string | null>(null);
  const [tests, setTests] = useState<Record<string, DnsResult> | null>(null);
  const [busy, setBusy] = useState<'' | 'test' | 'list'>('');
  const testAll = async () => {
    setBusy('test');
    const r = await run(() => post<DnsResult[]>('/dns/test'));
    setBusy('');
    if (r) setTests(Object.fromEntries(r.map((x) => [x.id, x])));
  };
  const updateList = async () => {
    setBusy('list');
    const r = await run(() => post<{ count: number }>('/dns/list/update'));
    setBusy('');
    if (r) { toast(L(`فهرست DNSها به‌روز شد (${num(r.count)} مورد)`, `DNS list updated (${r.count} entries)`)); reload(); }
  };
  lang.value;
  useEffect(() => onRefresh(reload), [reload]);
  if (!data) return <Card><Skeleton h={400} error={error} retry={reload} /></Card>;
  const c = data.config;
  const save = async (p: Partial<DnsCfg>) => {
    await run(() => post('/dns', { ...c, ...p }), L('ذخیره شد', 'Saved'));
    reload();
  };
  const chosen = data.providers.find((p) => p.id === c.provider);
  return (
    <div class="stack">
      <PageHead art="dns" title={L('DNS و امنیت', 'DNS & security')} sub={L('انتخاب DNS، رمزنگاری آن و مسدودسازی تبلیغات', 'Choose your DNS, encrypt it and block ads')} />
      {(() => {
        const domestic = !!chosen && chosen.domestic && chosen.id !== 'isp';
        const name = (p?: Provider) => p ? (lang.value === 'fa' ? p.nameFa : p.name) : L('دلخواه', 'Custom');
        const iran = domestic ? name(chosen) : L('DNS اپراتور', 'your ISP DNS');
        const foreign = data.tunnel ? (domestic || c.provider === 'isp' ? L('کلادفلر (DoH از داخل تونل)', 'Cloudflare (DoH through the tunnel)') : name(chosen) + L(' (DoH از داخل تونل)', ' (DoH through the tunnel)')) : '';
        return data.tunnel ? (
          <div class="callout ok"><Lock size={20} /><div>
            <b>{L('DNS هوشمند (همراه اینترنت آزاد) فعال است', 'Smart DNS (with free internet) is active')}</b>
            <div>{L('سایت‌های ایرانی: ', 'Iranian sites: ')}<b>{iran}</b>{L(' · بقیهٔ سایت‌ها: ', ' · Everything else: ')}<b>{foreign}</b></div>
            {L('اپراتور نمی‌تواند جواب سایت‌های خارجی را دست‌کاری کند.', 'The ISP can’t tamper with answers for foreign sites.')}
          </div></div>
        ) : (
          <div class="callout info"><Info size={20} /><div>
            <b>{L('همهٔ سایت‌ها با ', 'All sites are resolved by ')}{c.provider === 'isp' ? L('DNS اپراتور', 'your ISP DNS') : name(chosen)}{L(' پیدا می‌شوند', '')}</b>
            {L('بیشتر اپراتورهای ایران درخواست‌های DNS معمولی (پورت ۵۳) را می‌ربایند و خودشان جواب می‌دهند. وقتی اینترنت آزاد روشن است این مشکل وجود ندارد.',
              'Most Iranian ISPs hijack plain DNS (port 53) and answer themselves. With the free internet on, this doesn’t apply.')}
          </div></div>
        );
      })()}
      <Card>
        <CardHead icon={<Globe2 size={20} />} title="DNS"
          sub={data.tunnel
            ? L('DNSهای داخلی مثل شکن برای سایت‌های ایرانی (مستقیم) استفاده می‌شوند و بقیه رمزنگاری‌شده از تونل؛ DNSهای خارجی برای همه از داخل تونل', 'Domestic DNS like Shecan answers Iranian sites (direct) and the rest goes encrypted through the tunnel; foreign DNS answers everything through the tunnel')
            : L('تعیین می‌کند آدرس سایت‌ها چطور پیدا شوند', 'Decides how site names are looked up')}
          action={<Badge tone={data.tunnel ? 'ok' : undefined}>{data.tunnel ? 'DoH' : 'UDP 53'}</Badge>} />
        <div class="card-body">
          <div class="provider-grid">
            {data.providers.map((p) => (
              <button class={'provider' + (c.provider === p.id ? ' on' : '')} onClick={() => save({ provider: p.id })}
                title={(lang.value === 'fa' ? p.noteFa : p.note) || undefined}>
                <div class="provider-name">{lang.value === 'fa' ? p.nameFa : p.name}</div>
                <div class="provider-ips">{p.id === 'isp' ? (data.isp || []).join(' ') || '—' : (p.servers || []).join(' ')}</div>
                {p.id === 'isp' && (data.ispIgnored || []).length > 0 && (
                  <div class="tiny faint" title={L('مودم این DNS خارجی را هم داده بود. نام سایت‌های ایرانی را درست پیدا نمی‌کند، پس استفاده نمی‌شود.', 'The modem also offered this foreign DNS. It gets Iranian names wrong, so it is not used.')}>
                    {L('کنار گذاشته شد: ', 'Not used: ')}<span class="mono">{data.ispIgnored!.join(' ')}</span>
                  </div>
                )}
                {p.domestic && p.id !== 'isp' && <div class="tiny faint">{L('ضدتحریم', 'anti-sanction')}{p.paid && <> · {L('پولی', 'paid')}</>}</div>}
                {(p.noteFa || p.note) && <div class="tiny" style="color:var(--warn);margin-top:2px">{lang.value === 'fa' ? p.noteFa : p.note}</div>}
                {tests?.[p.id] && <ProviderResult r={tests[p.id]} />}
              </button>
            ))}
            <button class={'provider' + (c.provider === 'custom' ? ' on' : '')} onClick={() => setCustom(c.custom || '')}>
              <div class="provider-name">{L('دلخواه', 'Custom')}</div>
              <div class="provider-ips">{c.provider === 'custom' ? c.custom : '…'}</div>
            </button>
          </div>
          <div class="row wrap" style="margin-top:12px;gap:8px">
            <Btn sm kind="primary" busy={busy === 'test'} onClick={testAll}><Activity size={15} />{L('تست همهٔ DNSها از روی روتر', 'Test every DNS from the router')}</Btn>
            <Btn sm busy={busy === 'list'} onClick={updateList}><RefreshCw size={15} />{L('به‌روزرسانی فهرست DNSها', 'Update the DNS list')}</Btn>
            <span class="tiny faint">{data.listUpdated ? L(`فهرست: ${ago(data.listUpdated)}`, `List: ${ago(data.listUpdated)}`) : L('فهرست داخلی پنل', 'built-in list')}</span>
          </div>
          {tests && <div class="tiny muted" style="margin-top:6px">{L('«ضدتحریم کار می‌کند» یعنی یک سایت تحریم‌شده (developer.android.com) به سرور واسط داخل ایران فرستاده شد. روتر هر روز فهرست را خودش هم به‌روز می‌کند.',
            '“Anti-sanction works” means a sanctioned site (developer.android.com) was sent to the provider’s relay inside Iran. The router also refreshes the list daily by itself.')}</div>}
          {custom !== null && (() => {
            const [p1, p2 = ''] = custom.split(/[\s,]+/);
            const setPart = (i: number, v: string) => {
              const parts = [p1 || '', p2 || ''];
              parts[i] = v.trim();
              setCustom(parts.join(' ').trim() === '' ? '' : parts.join(' '));
            };
            return (
              <div class="stack" style="gap:10px;margin-top:14px">
                <div class="grid g2" style="gap:12px">
                  <Field label={L('DNS اصلی', 'Primary DNS')} hint={L('IP مثل 1.1.1.1 یا آدرس DoH', 'An IP like 1.1.1.1 or a DoH URL')}>
                    <input class="input ltr" value={p1 || ''} placeholder="1.1.1.1" onInput={(e) => setPart(0, (e.target as HTMLInputElement).value)} />
                  </Field>
                  <Field label={L('DNS دوم (اختیاری)', 'Secondary DNS (optional)')}>
                    <input class="input ltr" value={p2 || ''} placeholder="1.0.0.1" onInput={(e) => setPart(1, (e.target as HTMLInputElement).value)} />
                  </Field>
                </div>
                <div class="row">
                  <Btn kind="primary" disabled={!(p1 || '').trim()} onClick={async () => { await save({ provider: 'custom', custom: [p1, p2].filter(Boolean).join(' ') }); setCustom(null); }}>{L('ذخیره', 'Save')}</Btn>
                  <Btn onClick={() => setCustom(null)}>{L('انصراف', 'Cancel')}</Btn>
                </div>
              </div>
            );
          })()}
          {chosen && !data.tunnel && chosen.domestic && chosen.id !== 'isp' && (
            <div class="tiny muted" style="margin-top:12px">{L('DNSهای ضدتحریم فقط تحریم سایت‌ها را دور می‌زنند، نه فیلترینگ را.', 'Anti-sanction DNS only bypasses sanctions, not censorship.')}</div>
          )}
          <div style="margin-top:6px">
            <Setting title={L('همهٔ دستگاه‌ها از DNS روتر استفاده کنند', 'Make every device use the router’s DNS')}
              desc={L('اگر روی گوشی یا کامپیوتر DNS دستی (مثلاً 8.8.8.8) گذاشته شده باشد، باز هم جواب را روتر با DNS انتخابی بالا می‌دهد. «DNS امن» مرورگر (Secure DNS) و Private DNS اندروید را هم خاموش کنید، وگرنه از روتر رد می‌شوند.',
                'Even if a phone or PC has a manual DNS (e.g. 8.8.8.8), the router answers with the DNS chosen above. Also turn off the browser’s Secure DNS and Android’s Private DNS, or they skip the router.')}>
              <Toggle on={!c.clientDns} onChange={(v) => save({ clientDns: !v })} />
            </Setting>
          </div>
        </div>
      </Card>
      <Card>
        <CardHead icon={<ShieldBan size={20} />} tone="danger" title={L('فیلترینگ', 'Filtering')} />
        <div class="card-body" style="padding-block:0">
          <Setting title={L('مسدودسازی تبلیغات', 'Block ads')} desc={L('بیش از 78 هزار دامنهٔ تبلیغاتی و ردیاب، ایرانی و خارجی (فهرست category-ads-all؛ وقتی اینترنت آزاد روشن است)', '78k+ ad and tracker domains, Iranian and foreign (category-ads-all list; while the free internet is on)')}>
            <Toggle on={c.blockAds} onChange={(v) => save({ blockAds: v })} />
          </Setting>
          <Setting title={L('مسدودسازی بدافزار و فیشینگ', 'Block malware and phishing')} desc={L('سایت‌های بدافزار، فیشینگ (جعلی) و استخراج پنهان رمزارز مسدود می‌شوند (وقتی اینترنت آزاد روشن است)', 'Malware, phishing and hidden crypto-mining sites are blocked (while the free internet is on)')}>
            <Toggle on={!!c.blockMalware} onChange={(v) => save({ blockMalware: v })} />
          </Setting>
          <div class="tiny faint" style="padding:0 0 14px">{L('فهرست‌ها از فایل‌های جئو هستند؛ از «اینترنت آزاد ← هسته و جئو» به‌روز می‌شوند.', 'Lists come from the geo files; update them under “Free internet → Core & geo”.')}</div>
        </div>
      </Card>
      <Card>
        <CardHead icon={<KeyRound size={20} />} tone="warn" title={L('دسترسی', 'Access')} />
        <div class="card-body" style="padding-block:0">
          <Setting title={L('قفل پنل و SSH از سمت اینترنت', 'Lock panel and SSH from the internet')}
            desc={L('اتصال به پنل و SSH فقط از داخل شبکهٔ خانه ممکن است، حتی اگر کسی پورت را روی مودم باز کرده باشد', 'The panel and SSH are reachable only from your home network, even if a port is forwarded on the modem')}>
            <Toggle on={data.lockWan} onChange={async (v) => { await run(() => post('/security', { lockWan: v }), L('ذخیره شد', 'Saved')); reload(); }} />
          </Setting>
        </div>
      </Card>
      <Card>
        <CardHead icon={<EyeOff size={20} />} tone="info" title={L('حریم خصوصی', 'Privacy')} />
        <div class="card-body" style="padding-block:0">
          <Setting title={L('ثبت سایت‌های بازشده', 'Log visited sites')} desc={<>{L('به‌طور پیش‌فرض خاموش است و فقط در حافظهٔ موقت می‌ماند. فهرست سایت‌های هر دستگاه در ', 'Off by default and kept in RAM only. Each device’s sites are on the ')}<a class="link-inline" href="#/devices">{L('صفحهٔ دستگاه‌ها', 'Devices page')}</a>{L(' است.', '.')}</>}>
            <Toggle on={c.logSites} onChange={(v) => save({ logSites: v })} />
          </Setting>
        </div>
      </Card>
    </div>
  );
}

function ProviderResult({ r }: { r: DnsResult }) {
  if (!r.ok) return <div class="tiny mark-line" style="color:var(--danger-strong);margin-top:4px"><Mark ok={false} size={14} />{L('جواب نمی‌دهد', 'no answer')}</div>;
  return (
    <div class="tiny" style="margin-top:4px">
      <span class="mark-line" style="color:var(--ok)"><Mark ok size={14} /><bdi>{num(r.ms)} ms</bdi></span>
      {r.bypass !== undefined && (r.bypass
        ? <span style="color:var(--ok)"> · {L('ضدتحریم کار می‌کند', 'anti-sanction works')}</span>
        : <span style="color:var(--warn)"> · {L('ضدتحریم کار نکرد', 'anti-sanction failed')}</span>)}
    </div>
  );
}

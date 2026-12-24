import {
  ArrowDown, ArrowUp, Ban, Cable, Camera, Cpu, Gamepad2, HelpCircle, Laptop, Monitor,
  ShieldOff, SlidersHorizontal, Smartphone, Tablet, Tv, Users, Wifi, Zap,
} from 'lucide-preact';
import type { Device } from './api';
import { L, ago, rate } from './i18n';
import { Badge, Tween } from './ui';

export const deviceTypes = () => [
  { id: 'phone', label: L('گوشی', 'Phone'), icon: Smartphone },
  { id: 'laptop', label: L('لپ‌تاپ', 'Laptop'), icon: Laptop },
  { id: 'computer', label: L('کامپیوتر', 'Computer'), icon: Monitor },
  { id: 'tablet', label: L('تبلت', 'Tablet'), icon: Tablet },
  { id: 'tv', label: L('تلویزیون', 'TV'), icon: Tv },
  { id: 'console', label: L('کنسول بازی', 'Console'), icon: Gamepad2 },
  { id: 'camera', label: L('دوربین', 'Camera'), icon: Camera },
  { id: 'iot', label: L('اینترنت اشیا', 'Smart device'), icon: Cpu },
  { id: 'unknown', label: L('نامشخص', 'Unknown'), icon: HelpCircle },
];

export function TypeIcon({ type, size = 20 }: { type: string; size?: number }) {
  const t = deviceTypes().find((x) => x.id === type) || deviceTypes()[8];
  const I = t.icon;
  return <I size={size} />;
}

export function linkLabel(d: Device) {
  switch (d.link) {
    case 'wifi5': return { icon: <Wifi size={13} />, text: L('وای‌فای ۵ گیگاهرتز', 'Wi-Fi 5 GHz') };
    case 'wifi24': return { icon: <Wifi size={13} />, text: L('وای‌فای ۲٫۴ گیگاهرتز', 'Wi-Fi 2.4 GHz') };
    case 'lan': return { icon: <Cable size={13} />, text: L('کابل شبکه', 'Ethernet') };
    case 'guest': return { icon: <Users size={13} />, text: L('شبکهٔ مهمان', 'Guest') };
    default: return { icon: <HelpCircle size={13} />, text: L('نامشخص', 'Unknown') };
  }
}

function SpeedChip({ dir, bps }: { dir: 'down' | 'up'; bps: number }) {
  return (
    <span class={'speed-chip' + (bps < 50 ? ' idle' : '')}>
      {dir === 'down' ? <ArrowDown size={12} /> : <ArrowUp size={12} />}
      <Tween value={Math.max(0, bps || 0)} format={(v) => { const r = rate(v); return r.v + ' ' + r.u; }} />
    </span>
  );
}

export function DeviceRow({ d, compact, onEdit }: { d: Device; compact?: boolean; onEdit?: () => void }) {
  const l = linkLabel(d);
  return (
    <div class={'list-item dev-row' + (onEdit ? ' clickable' : '')} onClick={onEdit}
      role={onEdit ? 'button' : undefined} tabIndex={onEdit ? 0 : undefined}
      aria-label={onEdit ? L(`تنظیمات ${d.name || d.hostname || d.mac}`, `Settings for ${d.name || d.hostname || d.mac}`) : undefined}
      onKeyDown={onEdit ? (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onEdit(); } } : undefined}>
      <div class="dev-icon">
        <TypeIcon type={d.type} />
        <span class={'dot' + (d.blocked ? ' bad' : d.online ? '' : ' off')} />
      </div>
      <div class="grow" style="min-width:0">
        <div class="dev-name truncate" dir="auto">{d.name || d.hostname || d.mac}</div>
        <div class="chips">
          {d.ip && <span class="badge mono">{d.ip}</span>}
          {!compact && <span class="badge">{l.icon}{l.text}</span>}
          {d.blocked && <Badge tone="danger"><Ban size={12} />{L('مسدود', 'Blocked')}</Badge>}
          {d.direct && <Badge tone="ok"><ShieldOff size={12} />{L('مستقیم (بدون فیلترشکن)', 'Direct (no proxy)')}</Badge>}
          {d.priority && <Badge tone="violet"><Zap size={12} />{L('اولویت', 'Priority')}</Badge>}
          {(d.downKbps > 0 || d.upKbps > 0) && <Badge tone="info"><SlidersHorizontal size={12} />{L('محدود', 'Limited')}</Badge>}
          {!compact && d.randomMac && <Badge tone="warn" title={L('این دستگاه آدرس MAC تصادفی دارد؛ ممکن است بعد از مدتی با آدرس جدید ظاهر شود', 'Private (random) MAC: may reappear with a new address')}>{L('مک تصادفی', 'Random MAC')}</Badge>}
          {!d.online && <span class="badge">{L('آفلاین · ', 'offline · ')}{ago(d.lastSeen)}</span>}
        </div>
      </div>
      {d.online && (
        <div class="speeds">
          <SpeedChip dir="down" bps={d.downBps} />
          <SpeedChip dir="up" bps={d.upBps} />
        </div>
      )}
      {onEdit && <SlidersHorizontal size={18} class="faint hide-sm" aria-hidden="true" />}
    </div>
  );
}

import { Fragment, type ComponentChildren } from 'preact';
import { createPortal } from 'preact/compat';
import { useEffect, useMemo, useRef, useState } from 'preact/hooks';
import { CornerDownLeft, Search } from 'lucide-preact';
import { L } from './i18n';
import { LEAVE_MS, openLayer, prefersReducedMotion } from './ui';

export interface PaletteItem {
  id: string;
  label: string;
  hint?: string;
  icon: ComponentChildren;
  /** extra words that should find it (both languages) */
  keys?: string;
  group: string;
  run: () => void;
}

// Persian and Arabic forms of the same letters, and digits, compare equal.
function norm(s: string) {
  return s
    .toLowerCase()
    .replace(/[يى]/g, 'ی')
    .replace(/ك/g, 'ک')
    .replace(/[‌ً-ٟ]/g, '')
    .replace(/[۰-۹]/g, (d) => String('۰۱۲۳۴۵۶۷۸۹'.indexOf(d)));
}

/** score: 0 = no match; prefix matches of the label rank first. */
function score(it: PaletteItem, q: string) {
  if (!q) return 1;
  const label = norm(it.label);
  if (label.startsWith(q)) return 4;
  if (label.split(/\s+/).some((w) => w.startsWith(q))) return 3;
  if (label.includes(q)) return 2;
  const rest = norm((it.hint || '') + ' ' + (it.keys || ''));
  return q.split(/\s+/).every((w) => rest.includes(w) || label.includes(w)) ? 1 : 0;
}

/**
 * Palette: Ctrl+K (or /) opens a search over every section and the common
 * actions. Arrow keys move, Enter runs, Escape closes; the list is a
 * listbox the input controls, so screen readers follow the selection.
 */
export function Palette(p: { items: PaletteItem[]; onClose: () => void }) {
  const [q, setQ] = useState('');
  const [sel, setSel] = useState(0);
  const [out, setOut] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLUListElement>(null);

  const found = useMemo(() => {
    const nq = norm(q.trim());
    return p.items
      .map((it, i) => ({ it, s: score(it, nq), i }))
      .filter((x) => x.s > 0)
      .sort((a, b) => b.s - a.s || a.i - b.i)
      .map((x) => x.it);
  }, [q, p.items]);
  const cur = Math.min(sel, Math.max(0, found.length - 1));

  const close = (then?: () => void) => {
    if (out) return;
    const finish = () => { p.onClose(); then?.(); };
    if (prefersReducedMotion()) return finish();
    setOut(true);
    setTimeout(finish, LEAVE_MS);
  };

  useEffect(() => {
    const prev = document.activeElement as HTMLElement | null;
    input.current?.focus();
    const layer = openLayer();
    return () => {
      layer.close();
      prev?.focus?.({ preventScroll: true });
    };
  }, []);

  useEffect(() => {
    list.current?.querySelector<HTMLElement>('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' });
  }, [cur, found.length]);

  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'ArrowDown') { setSel((cur + 1) % Math.max(1, found.length)); e.preventDefault(); }
    else if (e.key === 'ArrowUp') { setSel((cur - 1 + found.length) % Math.max(1, found.length)); e.preventDefault(); }
    else if (e.key === 'Enter') { const it = found[cur]; if (it) close(it.run); e.preventDefault(); }
    else if (e.key === 'Escape') { close(); e.preventDefault(); }
    else if (e.key === 'Tab') e.preventDefault(); // one field: focus stays here
  };

  let lastGroup = '';
  return createPortal(
    <div class={'overlay palette-wrap' + (out ? ' leaving' : '')} onClick={(e) => e.target === e.currentTarget && close()}>
      <div class="modal palette" role="dialog" aria-modal="true" aria-label={L('جست‌وجو در پنل', 'Search the panel')}>
        <div class="pal-search">
          <Search size={18} aria-hidden="true" />
          <input
            ref={input}
            class="pal-input"
            type="search"
            role="combobox"
            aria-expanded="true"
            aria-controls="pal-list"
            aria-activedescendant={found[cur] ? 'pal-' + found[cur].id : undefined}
            autoComplete="off"
            spellcheck={false}
            placeholder={L('کجا بروم؟ مثلاً «DNS» یا «رمز وای‌فای»', 'Go to… e.g. "DNS" or "Wi-Fi password"')}
            value={q}
            onInput={(e) => { setQ((e.target as HTMLInputElement).value); setSel(0); }}
            onKeyDown={onKey}
          />
          <kbd class="kbd">Esc</kbd>
        </div>
        <ul id="pal-list" class="pal-list" role="listbox" ref={list} aria-label={L('نتیجه‌ها', 'Results')}>
          {found.length === 0 && (
            <li class="pal-empty" role="presentation">{L(`چیزی برای «${q}» پیدا نشد.`, `Nothing matches "${q}".`)}</li>
          )}
          {found.map((it, i) => {
            const head = it.group !== lastGroup && !q.trim() ? it.group : '';
            lastGroup = it.group;
            return (
              <Fragment key={it.id}>
                {head && <li class="pal-group" role="presentation">{head}</li>}
                <li
                  id={'pal-' + it.id}
                  role="option"
                  aria-selected={i === cur}
                  class={'pal-item' + (i === cur ? ' on' : '')}
                  style={{ '--i': Math.min(i, 10) } as any}
                  onMouseMove={() => i !== cur && setSel(i)}
                  onClick={() => close(it.run)}
                >
                  <span class="pal-ic" aria-hidden="true">{it.icon}</span>
                  <span class="grow" style="min-width:0">
                    <span class="pal-label">{it.label}</span>
                    {it.hint && <span class="pal-hint">{it.hint}</span>}
                  </span>
                  {i === cur && <CornerDownLeft size={15} class="pal-enter" aria-hidden="true" />}
                </li>
              </Fragment>
            );
          })}
        </ul>
        <div class="pal-foot" aria-hidden="true">
          <span><bdi dir="ltr"><kbd class="kbd">↑</kbd><kbd class="kbd">↓</kbd></bdi> {L('جابه‌جایی', 'move')}</span>
          <span><kbd class="kbd">Enter</kbd> {L('رفتن', 'open')}</span>
          <span><bdi dir="ltr"><kbd class="kbd">Ctrl</kbd>+<kbd class="kbd">K</kbd></bdi> {L('هر جا', 'anywhere')}</span>
        </div>
      </div>
    </div>,
    document.body,
  );
}

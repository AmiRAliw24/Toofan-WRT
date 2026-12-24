import type { ComponentType } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { Skeleton } from './ui';

const loaders: (() => Promise<unknown>)[] = [];

/** lazyPage shows a section whose code arrives on first use. */
export function lazyPage(load: () => Promise<ComponentType>): ComponentType {
  let page: ComponentType | null = null;
  let pending: Promise<unknown> | null = null;
  const fetchIt = () => (pending ||= load().then((c) => (page = c), (e) => { pending = null; throw e; }));
  loaders.push(fetchIt);
  return function Lazy() {
    const [err, setErr] = useState<unknown>(null);
    const [, ready] = useState(false);
    useEffect(() => {
      let on = true;
      if (!page) fetchIt().then(() => on && ready(true), (e) => on && setErr(e));
      return () => { on = false; };
    }, []);
    if (err) throw err; // PageBoundary offers another try
    const Page = page;
    return Page ? <Page /> : <Skeleton />;
  };
}

/** loadPages fetches the rest in the background, so a section opens at once
 * (and opens at all while the router is busy restarting its network). */
export const loadPages = () => loaders.forEach((f) => f().catch(() => {}));

// After an update the old files are gone: load the new panel, once.
window.addEventListener('vite:preloadError', (e) => {
  let last = 0;
  try { last = +(sessionStorage.getItem('chunk-reload') || 0); } catch {}
  if (Date.now() - last < 60000) return;
  try { sessionStorage.setItem('chunk-reload', String(Date.now())); } catch { return; }
  e.preventDefault();
  // Only when the router answers; a reload during an outage loses the page.
  fetch('/api/ping').then(() => location.reload()).catch(() => {});
});

import type { JSX, RefObject } from 'preact';
import { useEffect, useRef } from 'preact/hooks';

/** useAway marks an element while it is scrolled out of view (.away stops its motion). */
export function useAway(ref: RefObject<Element>) {
  useEffect(() => {
    if (!ref.current || typeof IntersectionObserver !== 'function') return;
    const io = new IntersectionObserver((es) => es.forEach((e) => e.target.classList.toggle('away', !e.isIntersecting)));
    io.observe(ref.current);
    return () => io.disconnect();
  }, []);
}

/**
 * PageArt: a small moving picture of what a section is about, beside its
 * title. Every part moves by transform or opacity only, and stands still
 * for people who asked for less motion (see fiber.css).
 */
const S = { fill: 'none', stroke: 'currentColor', 'stroke-width': 2.4, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' } as const;

const art: Record<string, () => JSX.Element> = {
  // A globe with a satellite passing and the line's heartbeat below.
  internet: () => (
    <>
      <circle class="pa-fill" cx="100" cy="50" r="33" />
      <g {...S}>
        <circle cx="100" cy="50" r="33" />
        <g class="pa-turn"><ellipse cx="100" cy="50" rx="14" ry="33" /></g>
        <path d="M70 38h60M70 62h60" opacity="0.55" />
      </g>
      <g class="pa-orbit" style="transform-origin:100px 50px"><circle class="pa-b" cx="100" cy="6" r="5" /></g>
      <circle {...S} cx="100" cy="50" r="44" stroke-dasharray="2 8" opacity="0.45" />
      <path {...S} class="pa-beat" pathLength="100" d="M8 52h18l6-16 9 30 7-20 4 6h10M136 52h12l6-14 8 26 6-12h24" />
    </>
  ),
  // Two ends, one closed pipe, packets inside it.
  proxy: () => (
    <>
      <rect class="pa-fill" x="40" y="34" width="120" height="32" rx="16" />
      <rect {...S} x="40" y="34" width="120" height="32" rx="16" opacity="0.6" />
      <g class="pa-run"><circle class="pa-a" cx="52" cy="45" r="4" /><circle class="pa-a k1" cx="52" cy="45" r="4" /><circle class="pa-a k2" cx="52" cy="45" r="4" /></g>
      <g class="pa-run back"><circle class="pa-b" cx="148" cy="56" r="4" /><circle class="pa-b k1" cx="148" cy="56" r="4" /><circle class="pa-b k2" cx="148" cy="56" r="4" /></g>
      <circle class="pa-node" cx="24" cy="50" r="14" /><circle class="pa-node" cx="176" cy="50" r="14" />
      <path {...S} d="M18 51l6-6 6 6M20 50v6h8v-6" />
      <g {...S}><circle cx="176" cy="50" r="7" /><path d="M169 50h14M176 43c3 4 3 10 0 14c-3-4-3-10 0-14" /></g>
      <g class="pa-pop"><path class="pa-shield" d="M100 24l19 7v15c0 13-8 22-19 27-11-5-19-14-19-27V31z" /><path {...S} class="pa-ink" d="M92 48l6 6 11-12" /></g>
    </>
  ),
  // Devices going round the router.
  devices: () => (
    <>
      <circle {...S} cx="100" cy="50" r="40" stroke-dasharray="2 8" opacity="0.5" />
      <circle class="pa-ring" cx="100" cy="50" r="18" /><circle class="pa-ring k1" cx="100" cy="50" r="18" />
      <g class="pa-orbit slow" style="transform-origin:100px 50px">
        <g transform="translate(100 10)"><g class="pa-up"><rect class="pa-node" x="-7" y="-10" width="14" height="20" rx="3.500" /><path {...S} d="M-2 6h4" /></g></g>
        <g transform="translate(135 70)"><g class="pa-up"><rect class="pa-node" x="-12" y="-8" width="24" height="15" rx="3" /><path {...S} d="M-14 10h28" /></g></g>
        <g transform="translate(65 70)"><g class="pa-up"><rect class="pa-node" x="-12" y="-9" width="24" height="16" rx="3" /><path {...S} d="M-5 11h10" /></g></g>
      </g>
      <rect class="pa-body" x="84" y="42" width="32" height="16" rx="6" />
      <circle class="pa-led" cx="93" cy="50" r="2.200" /><circle class="pa-led k1" cx="100" cy="50" r="2.200" /><circle class="pa-led k2" cx="107" cy="50" r="2.200" />
    </>
  ),
  // An access point sending rings into the room.
  wifi: () => (
    <>
      <circle class="pa-ring" cx="100" cy="66" r="18" /><circle class="pa-ring k1" cx="100" cy="66" r="18" /><circle class="pa-ring k2" cx="100" cy="66" r="18" />
      <g {...S} stroke-width="5">
        <path class="pa-sig s1" d="M87 56a19 19 0 0 1 26 0" /><path class="pa-sig s2" d="M76 44a35 35 0 0 1 48 0" /><path class="pa-sig s3" d="M65 32a51 51 0 0 1 70 0" />
      </g>
      <circle class="pa-a" cx="100" cy="69" r="6" />
      <g class="pa-up"><rect class="pa-node" x="20" y="52" width="16" height="26" rx="4" /><path {...S} d="M26 73h4" /></g>
      <g class="pa-up"><rect class="pa-node" x="162" y="56" width="28" height="18" rx="3" /><path {...S} d="M158 79h36" /></g>
    </>
  ),
  // A radar: the shortest way to the game server.
  gaming: () => (
    <>
      <circle class="pa-fill" cx="100" cy="50" r="42" />
      <g {...S} opacity="0.5"><circle cx="100" cy="50" r="42" /><circle cx="100" cy="50" r="27" /><circle cx="100" cy="50" r="12" /></g>
      <g class="pa-orbit fast" style="transform-origin:100px 50px"><path class="pa-sweep" d="M100 50V8a42 42 0 0 1 30 12z" /><path {...S} d="M100 50V8" /></g>
      <circle class="pa-blip" cx="119" cy="34" r="4" /><circle class="pa-blip k1" cx="80" cy="66" r="4" /><circle class="pa-blip k2" cx="76" cy="36" r="4" />
      <g {...S}><path class="pa-nudge" d="M22 40l-10 10 10 10" /><path class="pa-nudge r" d="M178 40l10 10-10 10" /></g>
    </>
  ),
  // A name goes in, a checked address comes out.
  dns: () => (
    <>
      <g {...S}><rect class="pa-node" x="8" y="34" width="52" height="32" rx="8" /><path d="M18 46h20M18 55h30" opacity="0.7" /></g>
      <g {...S}><rect class="pa-node" x="140" y="34" width="52" height="32" rx="8" /><path class="pa-ink" pathLength="100" d="M156 50l7 7 13-14" /></g>
      <path {...S} d="M62 50h76" stroke-dasharray="2 8" opacity="0.5" />
      <g class="pa-run"><circle class="pa-a" cx="52" cy="50" r="4" /><circle class="pa-a k1" cx="52" cy="50" r="4" /><circle class="pa-a k2" cx="52" cy="50" r="4" /></g>
      <g class="pa-pop"><rect class="pa-shield" x="80" y="42" width="40" height="32" rx="8" /><path {...S} d="M88 42v-8a12 12 0 0 1 24 0v8" stroke-width="4" /><circle class="pa-hole" cx="100" cy="57" r="4" /></g>
    </>
  ),
  // The chip, with signals running along its traces.
  system: () => (
    <>
      <g {...S} opacity="0.5"><path d="M10 26h38l14 12h12M10 50h64M10 74h38l14-12h12M190 26h-38l-14 12h-12M190 50h-64M190 74h-38l-14-12h-12" /></g>
      <g {...S} stroke-width="3"><path class="pa-trace" pathLength="100" d="M10 26h38l14 12h12" /><path class="pa-trace k1" pathLength="100" d="M190 50h-64" /><path class="pa-trace k2" pathLength="100" d="M10 74h38l14-12h12" /><path class="pa-trace k1 o" pathLength="100" d="M190 26h-38l-14 12h-12" /><path class="pa-trace o" pathLength="100" d="M10 50h64" /><path class="pa-trace k2 o" pathLength="100" d="M190 74h-38l-14-12h-12" /></g>
      <rect class="pa-body" x="74" y="24" width="52" height="52" rx="12" />
      <rect class="pa-core" x="87" y="37" width="26" height="26" rx="6" />
    </>
  ),
};

export function PageArt(p: { of: string }) {
  const a = art[p.of];
  const ref = useRef<SVGSVGElement>(null);
  useAway(ref);
  return a ? <svg ref={ref} class={'page-art ' + p.of} viewBox="0 0 200 100" aria-hidden="true" focusable="false">{a()}</svg> : null;
}

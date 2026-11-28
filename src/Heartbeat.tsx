import type { Condition } from './model';

// An ECG trace that scrolls at the player's real heart rate. Flat when dead or out of signal.
const BEAT = 'l10 0 l3 -4 l3 4 l4 0 l3 6 l4 -26 l4 30 l3 -10 l6 0 l5 -5 l5 5 l10 0'; // one beat, 60 units wide
const ONE = 60;

export function Heartbeat({ bpm, condition, width = 180 }: { bpm: number | undefined; condition: Condition; width?: number }) {
  const flat = condition === 'dead' || condition === 'stale' || !bpm || bpm <= 0;
  const beats = Math.ceil(width / ONE) + 2;
  const d = flat ? `M0 20 h${beats * ONE}` : `M0 20 ${Array.from({ length: beats }, () => BEAT).join(' ')}`;
  // one beat scrolls past every 60/bpm seconds
  const dur = flat ? 0 : 60 / Math.min(Math.max(bpm!, 20), 240);
  return (
    <svg className={`cl-ecg ${condition}`} viewBox={`0 0 ${width} 40`} width="100%" height="40" role="img" aria-label={flat ? 'No heartbeat' : `Heart rate ${Math.round(bpm!)} beats per minute`}>
      <g className={flat ? '' : 'cl-ecg-run'} style={flat ? undefined : { animationDuration: `${dur}s` }}>
        <path d={d} fill="none" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />
      </g>
    </svg>
  );
}

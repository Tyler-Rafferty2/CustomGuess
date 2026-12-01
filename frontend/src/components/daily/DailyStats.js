"use client";
import { useEffect, useState } from "react";
import Link from "next/link";
import { motion, useReducedMotion } from "framer-motion";
import { DAILY_MAX_QUESTIONS, distributionKeys, fetchDailyStats, localStats } from "@/lib/daily";

const EASE_OUT = [0.0, 0.0, 0.2, 1];

/**
 * Stats block for the result modal. Signed-in players read server stats;
 * guests read localStorage (the caller has already recorded today's result).
 */
export default function DailyStats({ isGuest, number, todayKey, max = DAILY_MAX_QUESTIONS }) {
  const ROWS = distributionKeys(max);
  const reduceMotion = useReducedMotion();
  const [stats, setStats] = useState(null);
  const [error, setError] = useState("");

  useEffect(() => {
    if (isGuest) {
      setStats(localStats(number, max));
      setError("");
      return;
    }
    let cancelled = false;
    fetchDailyStats().then((res) => {
      if (cancelled) return;
      if (res.ok && res.data) {
        setStats(res.data);
        setError("");
      } else {
        setError(res.data?.error || "Couldn't load your stats.");
      }
    });
    return () => { cancelled = true; };
  }, [isGuest, number, max]);

  const dist = stats?.distribution || {};
  const maxCount = Math.max(1, ...ROWS.map((k) => dist[k] || 0));
  const winPct = stats && stats.played > 0 ? Math.round((stats.wins / stats.played) * 100) : 0;

  const cells = [
    { label: "Played", value: stats?.played ?? 0 },
    { label: "Win %", value: winPct },
    { label: "Current streak", value: stats?.currentStreak ?? 0 },
    { label: "Max streak", value: stats?.maxStreak ?? 0 },
  ];

  return (
    <div className="dstats">
      <style>{`
        .dstats { display: flex; flex-direction: column; gap: 16px; }
        .dstats__heading {
          font-family: 'DM Sans', sans-serif; font-size: 11px; font-weight: 600; letter-spacing: 0.08em;
          text-transform: uppercase; color: var(--text-600); margin: 0;
        }
        .dstats__cells { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
        .dstats__cell {
          display: flex; flex-direction: column; align-items: center; gap: 2px; padding: 8px 4px;
          background: var(--surface-1); border: 1px solid var(--border); border-radius: var(--r); text-align: center;
        }
        .dstats__value {
          font-family: 'Fraunces', serif; font-size: 26px; font-weight: 700; line-height: 1.1;
          color: var(--text-900); font-variant-numeric: tabular-nums;
        }
        .dstats__label { font-family: 'DM Sans', sans-serif; font-size: 12px; font-weight: 500; line-height: 1.3; color: var(--text-600); }
        .dstats__msg { font-family: 'DM Sans', sans-serif; font-size: 12px; font-weight: 500; line-height: 1.5; color: var(--text-400); margin: 0; }
        .dstats__msg a { color: var(--accent); font-weight: 600; text-decoration: none; }
        .dstats__msg a:hover { color: var(--accent-dim); text-decoration: underline; }
        .dstats__msg a:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: var(--r); }
        .dstats__error { color: var(--state-out); }

        .ddist { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 4px; }
        .ddist__row { display: flex; align-items: center; gap: 8px; }
        .ddist__key {
          width: 12px; flex-shrink: 0; text-align: center;
          font-family: 'DM Sans', sans-serif; font-size: 12px; font-weight: 600; color: var(--text-600);
          font-variant-numeric: tabular-nums;
        }
        .ddist__track { flex: 1; min-width: 0; }
        .ddist__bar {
          min-width: 24px; height: 20px; padding: 0 8px; border-radius: var(--r);
          display: flex; align-items: center; justify-content: flex-end;
          background: var(--surface-2); color: var(--text-900);
          font-family: 'DM Sans', sans-serif; font-size: 12px; font-weight: 600; font-variant-numeric: tabular-nums;
        }
        .ddist__row--today .ddist__bar { background: var(--accent); color: var(--surface-0); }
        .ddist__row--today .ddist__key { color: var(--accent-dim); }
      `}</style>

      <div>
        <h3 className="dstats__heading" style={{ marginBottom: 8 }}>Your stats</h3>
        <ul className="dstats__cells">
          {cells.map((c) => (
            <li key={c.label} className="dstats__cell">
              <span className="dstats__value">{c.value}</span>
              <span className="dstats__label">{c.label}</span>
            </li>
          ))}
        </ul>
      </div>

      {error && <p className="dstats__msg dstats__error" role="alert">{error}</p>}
      {isGuest && (
        <p className="dstats__msg">
          Stats are saved in this browser. <Link href="/signup">Sign up</Link> to keep your streak on every device.
        </p>
      )}

      <div>
        <h3 id="ddist-title" className="dstats__heading" style={{ marginBottom: 8 }}>Questions used</h3>
        <ol className="ddist" aria-labelledby="ddist-title">
          {ROWS.map((k) => {
            const count = dist[k] || 0;
            const pct = (count / maxCount) * 100;
            const isToday = k === todayKey;
            const label = k === "X" ? "Missed" : `${k} ${k === "1" ? "question" : "questions"}`;
            return (
              <li key={k} className={`ddist__row${isToday ? " ddist__row--today" : ""}`}>
                <span className="ddist__key" aria-hidden="true">{k}</span>
                <span className="sr-only">{`${label}: ${count}${isToday ? " (today)" : ""}`}</span>
                <span className="ddist__track" aria-hidden="true">
                  <motion.span
                    className="ddist__bar"
                    initial={{ width: 0 }}
                    animate={{ width: `${pct}%` }}
                    transition={{ duration: reduceMotion ? 0 : 0.4, ease: EASE_OUT }}
                  >
                    {count}
                  </motion.span>
                </span>
              </li>
            );
          })}
        </ol>
      </div>
    </div>
  );
}

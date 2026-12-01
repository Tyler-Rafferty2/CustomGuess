"use client";

import Link from "next/link";
import { useContext, useEffect, useState } from "react";
import { UserContext } from "@/context/UserContext";
import { dailyMax, fetchDaily } from "@/lib/daily";

function formatCountdown(target, now) {
  const ms = new Date(target).getTime() - now;
  if (!Number.isFinite(ms) || ms <= 0) return null;
  const totalMin = Math.ceil(ms / 60000);
  const h = Math.floor(totalMin / 60);
  const m = totalMin % 60;
  return h > 0 ? `${h}h ${m}m` : `${m}m`;
}

// Homepage entry card for the daily puzzle. Renders nothing until the puzzle
// loads and hides itself silently if the request fails.
export default function DailyCard() {
  const { isLoading } = useContext(UserContext);
  const [daily, setDaily] = useState(null);
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    if (isLoading) return;
    let cancelled = false;
    fetchDaily().then((res) => {
      if (cancelled || !res.ok || !res.data || typeof res.data.number !== "number") return;
      setDaily(res.data);
    });
    return () => {
      cancelled = true;
    };
  }, [isLoading]);

  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 60000);
    return () => clearInterval(id);
  }, []);

  if (!daily) return null;

  const won = daily.status === "won";
  const lost = daily.status === "lost";
  const finished = won || lost;
  const countdown = finished ? formatCountdown(daily.nextRollover, now) : null;

  const max = dailyMax(daily);
  let headline = `One hidden character. ${max} questions.`;
  if (won) headline = `Solved in ${daily.score}/${max}`;
  else if (lost) headline = "Better luck tomorrow";

  let cta = "Play today's";
  if (daily.status === "in_progress") cta = "Continue";
  else if (finished) cta = "View result";

  return (
    <div className="daily-card">
      <style>{`
        .daily-card {
          display: flex; align-items: center; justify-content: space-between; gap: 16px;
          padding: 16px; background: var(--surface-0);
          border: 1px solid var(--border); border-radius: var(--r);
          font-family: 'DM Sans', sans-serif;
        }
        .daily-card__label {
          font-size: 11px; font-weight: 600; letter-spacing: 0.08em;
          text-transform: uppercase; color: var(--accent); margin-bottom: 4px;
        }
        .daily-card__title {
          font-family: 'Fraunces', serif; font-size: 20px; font-weight: 700;
          line-height: 1.2; color: var(--text-900); letter-spacing: -0.02em;
        }
        .daily-card__meta {
          font-size: 13px; line-height: 1.5; color: var(--text-600); margin-top: 4px;
          font-variant-numeric: tabular-nums;
        }
        .daily-card__btn {
          display: inline-flex; align-items: center; justify-content: center;
          flex-shrink: 0; min-height: 44px; padding: 0 20px;
          background: var(--accent); border: 1px solid var(--accent);
          border-radius: var(--r); color: #FFFFFF; text-decoration: none;
          font-size: 14px; font-weight: 600; letter-spacing: 0.02em; white-space: nowrap;
          transition: background 150ms, border-color 150ms;
        }
        .daily-card__btn:hover { background: var(--accent-dim); border-color: var(--accent-dim); }
        .daily-card__btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
        .daily-card__btn--ghost {
          background: transparent; border-color: var(--border); color: var(--text-600);
        }
        .daily-card__btn--ghost:hover {
          background: var(--surface-1); border-color: var(--border-strong); color: var(--text-900);
        }
        @media (max-width: 480px) {
          .daily-card { flex-direction: column; align-items: stretch; }
        }
      `}</style>
      <div>
        <p className="daily-card__label">Daily Puzzle #{daily.number}</p>
        <p className="daily-card__title">{headline}</p>
        {countdown && <p className="daily-card__meta">Next puzzle in {countdown}</p>}
      </div>
      <Link href="/daily" className={`daily-card__btn${finished ? " daily-card__btn--ghost" : ""}`}>
        {cta}
      </Link>
    </div>
  );
}

"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { X } from "lucide-react";

// Bump the key to show the strip again for a future announcement.
const DISMISS_KEY = "announce-daily-launch-dismissed";
// Players who have finished a daily already know about it (see lib/daily.js).
const HISTORY_KEY = "daily-history-v1";
// Stop announcing after the launch window, even if never dismissed.
const SHOW_UNTIL = new Date("2027-01-15T00:00:00Z").getTime();

// Homepage "what's new" strip announcing the daily puzzle. Rendered only after
// mount, because whether it shows depends on localStorage.
export default function DailyAnnouncement() {
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    if (Date.now() > SHOW_UNTIL) return;
    try {
      if (localStorage.getItem(DISMISS_KEY) || localStorage.getItem(HISTORY_KEY)) return;
    } catch {
      // Storage blocked: show it anyway, it just won't stay dismissed.
    }
    setVisible(true);
  }, []);

  const dismiss = () => {
    setVisible(false);
    try {
      localStorage.setItem(DISMISS_KEY, "1");
    } catch {}
  };

  if (!visible) return null;

  return (
    <aside className="announce" aria-label="What's new">
      <style>{`
        .announce {
          display: flex; align-items: center; gap: 12px;
          max-width: 1080px; width: calc(100% - 48px); margin: 16px auto 0;
          padding: 4px 4px 4px 16px;
          background: var(--surface-0); border: 1px solid var(--border);
          border-left: 3px solid var(--accent); border-radius: var(--r);
          font-family: 'DM Sans', sans-serif;
          animation: announce-in 250ms cubic-bezier(0.0, 0.0, 0.2, 1);
        }
        @keyframes announce-in {
          from { opacity: 0; transform: translateY(-8px); }
          to   { opacity: 1; transform: translateY(0); }
        }
        .announce__badge {
          flex-shrink: 0; padding: 2px 8px;
          background: var(--accent-light); border-radius: var(--r);
          font-size: 11px; font-weight: 600; line-height: 1.4;
          letter-spacing: 0.08em; text-transform: uppercase; color: var(--accent-dim);
        }
        .announce__text {
          flex: 1; min-width: 0; margin: 0;
          font-size: 14px; line-height: 1.5; color: var(--text-600);
        }
        .announce__text strong { font-weight: 600; color: var(--text-900); }
        .announce__link {
          display: inline-flex; align-items: center; flex-shrink: 0;
          min-height: 44px; padding: 0 12px;
          border-radius: var(--r); color: var(--accent); text-decoration: none;
          font-size: 14px; font-weight: 600; white-space: nowrap;
          transition: background 150ms, color 150ms;
        }
        .announce__link:hover { background: var(--surface-1); color: var(--accent-dim); }
        .announce__link:active { background: var(--surface-2); }
        .announce__close {
          display: inline-flex; align-items: center; justify-content: center;
          flex-shrink: 0; width: 44px; height: 44px; padding: 0;
          background: transparent; border: none; border-radius: var(--r);
          color: var(--text-400); cursor: pointer;
          transition: background 150ms, color 150ms;
        }
        .announce__close:hover { background: var(--surface-1); color: var(--text-900); }
        .announce__close:active { background: var(--surface-2); }
        .announce__link:focus-visible,
        .announce__close:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
        @media (max-width: 640px) {
          .announce {
            width: calc(100% - 32px); flex-wrap: wrap; row-gap: 0;
            padding: 12px 4px 4px 12px; position: relative;
          }
          .announce__text { flex-basis: calc(100% - 96px); }
          .announce__close { position: absolute; top: 0; right: 0; }
          .announce__link { margin-left: -12px; }
        }
        @media (prefers-reduced-motion: reduce) {
          .announce { animation: none; }
        }
      `}</style>
      <span className="announce__badge">New</span>
      <p className="announce__text">
        <strong>Daily Puzzle is here.</strong> One hidden character, six questions, a new board every day.
      </p>
      <Link href="/daily" className="announce__link">Play today&apos;s puzzle →</Link>
      <button type="button" className="announce__close" onClick={dismiss} aria-label="Dismiss announcement">
        <X size={16} strokeWidth={2} />
      </button>
    </aside>
  );
}

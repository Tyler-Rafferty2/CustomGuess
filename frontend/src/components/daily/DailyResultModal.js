"use client";
import { useEffect, useRef, useState } from "react";
import { AnimatePresence, motion, useReducedMotion } from "framer-motion";
import { Check, Copy, X } from "lucide-react";
import { buildShareText, dailyMax } from "@/lib/daily";
import { imgUrl } from "@/lib/imgUrl";
import DailyStats from "./DailyStats";

/* Motion tokens — designSchema v3.0 §7 */
const DUR_SLOW = 0.4;
const EASE_OUT = [0.0, 0.0, 0.2, 1];
const EASE_IN = [0.4, 0.0, 1.0, 1];

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

function track(name, data) {
  if (typeof window !== "undefined" && window.umami) window.umami.track(name, data);
}

function useCountdown(target) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);
  const t = Date.parse(target);
  return Number.isFinite(t) ? Math.max(0, t - now) : null;
}

function formatCountdown(ms) {
  const total = Math.floor(ms / 1000);
  const pad = (n) => String(n).padStart(2, "0");
  return `${pad(Math.floor(total / 3600))}:${pad(Math.floor((total % 3600) / 60))}:${pad(total % 60)}`;
}

export default function DailyResultModal({ open, onClose, puzzle, isGuest }) {
  return (
    <AnimatePresence>
      {open && puzzle && <ResultDialog key="daily-result" onClose={onClose} puzzle={puzzle} isGuest={isGuest} />}
    </AnimatePresence>
  );
}

function ResultDialog({ onClose, puzzle, isGuest }) {
  const reduceMotion = useReducedMotion();
  const dialogRef = useRef(null);
  const closeRef = useRef(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  const [copyState, setCopyState] = useState("idle"); // idle | copied | failed
  const remaining = useCountdown(puzzle.nextRollover);

  const won = puzzle.status === "won";
  const max = dailyMax(puzzle);
  const scoreLabel = won ? puzzle.score : "X";
  const hidden = puzzle.hidden;
  const hiddenSrc = hidden ? imgUrl(hidden.image) : null;

  const shareText = buildShareText({
    number: puzzle.number,
    questions: puzzle.questions,
    status: puzzle.status,
    score: puzzle.score,
    max,
    origin: typeof window !== "undefined" ? window.location.origin : "https://customguess.com",
  });
  const canWebShare = typeof navigator !== "undefined" && typeof navigator.share === "function";

  // Focus trap, Escape to close, scroll lock, and focus restore.
  useEffect(() => {
    const previouslyFocused = document.activeElement;
    closeRef.current?.focus();

    const onKeyDown = (e) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onCloseRef.current();
        return;
      }
      if (e.key !== "Tab" || !dialogRef.current) return;
      const nodes = Array.from(dialogRef.current.querySelectorAll(FOCUSABLE));
      if (!nodes.length) return;
      const first = nodes[0];
      const last = nodes[nodes.length - 1];
      const active = document.activeElement;
      if (!dialogRef.current.contains(active)) {
        e.preventDefault();
        first.focus();
      } else if (e.shiftKey && active === first) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && active === last) {
        e.preventDefault();
        first.focus();
      }
    };
    document.addEventListener("keydown", onKeyDown);
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      document.body.style.overflow = prevOverflow;
      if (previouslyFocused && typeof previouslyFocused.focus === "function") previouslyFocused.focus();
    };
  }, []);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(shareText);
      setCopyState("copied");
      track("share_completed", { context: "daily", method: "copy" });
    } catch {
      setCopyState("failed");
    }
    setTimeout(() => setCopyState("idle"), 2000);
  };

  const handleWebShare = async () => {
    try {
      await navigator.share({ text: shareText });
      track("share_completed", { context: "daily", method: "web_share" });
    } catch {
      // User cancelled or the share sheet was rejected — nothing to do.
    }
  };

  const panelMotion = reduceMotion
    ? { initial: { opacity: 0 }, animate: { opacity: 1 }, exit: { opacity: 0 }, transition: { duration: 0 } }
    : {
        initial: { opacity: 0, y: 16 },
        animate: { opacity: 1, y: 0, transition: { duration: DUR_SLOW, ease: EASE_OUT } },
        exit: { opacity: 0, y: 16, transition: { duration: DUR_SLOW, ease: EASE_IN } },
      };

  return (
    <motion.div
      className="dresult__backdrop"
      onClick={onClose}
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: reduceMotion ? 0 : DUR_SLOW }}
    >
      <style>{`
        .dresult__backdrop {
          position: fixed; inset: 0; z-index: 300;
          background: rgba(247, 243, 238, 0.75); /* --bg at 75% (designSchema Modal) */
          display: flex; align-items: center; justify-content: center; padding: 16px;
        }
        .dresult {
          width: 100%; max-width: 480px; max-height: calc(100dvh - 32px); overflow-y: auto;
          background: var(--surface-0); border: 1px solid var(--border); border-radius: var(--r);
          display: flex; flex-direction: column;
        }
        .dresult__head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; padding: 20px 20px 0; }
        .dresult__eyebrow {
          font-family: 'DM Sans', sans-serif; font-size: 11px; font-weight: 600; letter-spacing: 0.08em;
          text-transform: uppercase; color: var(--accent); margin: 0 0 4px;
        }
        .dresult__title {
          font-family: 'Fraunces', serif; font-weight: 900; font-size: clamp(32px, 9vw, 42px);
          line-height: 1; letter-spacing: -0.03em; color: var(--text-900); margin: 0;
        }
        .dresult__close {
          flex-shrink: 0; width: 44px; height: 44px; margin: -8px -8px 0 0;
          display: flex; align-items: center; justify-content: center;
          background: transparent; border: none; border-radius: var(--r);
          color: var(--text-400); cursor: pointer; transition: color 150ms, background 150ms;
        }
        .dresult__close:hover { color: var(--text-900); background: var(--surface-1); }
        .dresult__close:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
        .dresult__body { display: flex; flex-direction: column; gap: 24px; padding: 20px; }

        .dresult__reveal { display: flex; align-items: center; gap: 16px; padding: 12px; background: var(--surface-1); border: 1px solid var(--border); border-radius: var(--r); }
        .dresult__face {
          width: 88px; height: 88px; flex-shrink: 0; border-radius: var(--r); overflow: hidden;
          background: var(--surface-2); border: 2px solid ${won ? "var(--state-live)" : "var(--state-out)"};
        }
        .dresult__face img { width: 100%; height: 100%; object-fit: cover; display: block; }
        .dresult__reveal-text { flex: 1; min-width: 0; }
        .dresult__meta { font-family: 'DM Sans', sans-serif; font-size: 12px; font-weight: 500; line-height: 1.5; color: var(--text-600); margin: 0; }
        .dresult__name {
          font-family: 'Fraunces', serif; font-size: 20px; font-weight: 700; line-height: 1.2; letter-spacing: -0.02em;
          color: var(--text-900); margin: 2px 0 0; overflow-wrap: anywhere;
        }
        .dresult__score { flex-shrink: 0; text-align: right; }
        .dresult__score-value {
          display: block; font-family: 'Fraunces', serif; font-size: 26px; font-weight: 700; line-height: 1.1;
          color: var(--text-900); font-variant-numeric: tabular-nums;
        }

        .dresult__share-text {
          margin: 0 0 12px; padding: 12px 16px; white-space: pre-wrap; overflow-wrap: anywhere;
          background: var(--surface-1); border: 1px solid var(--border); border-radius: var(--r);
          font-family: 'DM Sans', sans-serif; font-size: 14px; line-height: 1.6; color: var(--text-900);
        }
        .dresult__actions { display: flex; gap: 8px; }
        .dresult__actions .daily-btn { flex: 1; }
        .dresult__foot {
          display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap;
          padding: 16px 20px; border-top: 1px solid var(--border);
        }
        .dresult__countdown { font-family: 'DM Sans', sans-serif; font-size: 14px; color: var(--text-600); margin: 0; }
        .dresult__countdown strong { font-weight: 600; color: var(--text-900); font-variant-numeric: tabular-nums; }
      `}</style>

      <motion.div
        ref={dialogRef}
        className="dresult"
        role="dialog"
        aria-modal="true"
        aria-labelledby="dresult-title"
        onClick={(e) => e.stopPropagation()}
        {...panelMotion}
      >
        <div className="dresult__head">
          <div>
            <p className="dresult__eyebrow">Daily #{puzzle.number}</p>
            <h2 id="dresult-title" className="dresult__title">{won ? "You got it!" : "Not this time"}</h2>
          </div>
          <button ref={closeRef} type="button" className="dresult__close" onClick={onClose} aria-label="Close results">
            <X size={20} strokeWidth={2} />
          </button>
        </div>

        <div className="dresult__body">
          <div className="dresult__reveal">
            <div className="dresult__face">
              {/* eslint-disable-next-line @next/next/no-img-element */}
              {hiddenSrc && <img src={hiddenSrc} alt={hidden?.name || "Hidden character"} />}
            </div>
            <div className="dresult__reveal-text">
              <p className="dresult__meta">The hidden character was</p>
              <p className="dresult__name">{hidden?.name || "—"}</p>
            </div>
            <div className="dresult__score">
              <span className="sr-only">{won ? `Score: ${puzzle.score} out of ${max}` : `Score: X out of ${max}`}</span>
              <span className="dresult__score-value" aria-hidden="true">{scoreLabel}/{max}</span>
              <span className="dresult__meta" aria-hidden="true">{won ? "questions" : "missed"}</span>
            </div>
          </div>

          <div>
            <p className="dresult__share-text" aria-label="Share text">{shareText}</p>
            <div className="dresult__actions">
              <button
                type="button"
                className={`daily-btn ${canWebShare ? "daily-btn--secondary" : "daily-btn--primary"}`}
                onClick={handleCopy}
              >
                {copyState === "copied" ? <Check size={16} aria-hidden="true" /> : <Copy size={16} aria-hidden="true" />}
                {copyState === "copied" ? "Copied" : copyState === "failed" ? "Couldn't copy" : "Copy result"}
              </button>
              {canWebShare && (
                <button type="button" className="daily-btn daily-btn--primary" onClick={handleWebShare}>
                  Share
                </button>
              )}
            </div>
          </div>

          <DailyStats isGuest={isGuest} number={puzzle.number} max={max} todayKey={won ? String(Math.min(Math.max(puzzle.score || 1, 1), max)) : "X"} />
        </div>

        <div className="dresult__foot">
          <p className="dresult__countdown" role="timer" aria-live="off">
            {remaining === null ? (
              "A new puzzle drops at midnight Eastern."
            ) : remaining > 0 ? (
              <>Next puzzle in <strong>{formatCountdown(remaining)}</strong></>
            ) : (
              <>A new puzzle is ready — refresh to play.</>
            )}
          </p>
          <button type="button" className="daily-btn daily-btn--ghost" onClick={onClose}>
            Close
          </button>
        </div>
      </motion.div>
    </motion.div>
  );
}

"use client";
import { motion, useReducedMotion } from "framer-motion";

const EASE_OUT = [0.0, 0.0, 0.2, 1];

/**
 * Confirm bar for guess mode. Sticks to the bottom of the viewport under the
 * board so the confirm button is reachable from any row (important on phones,
 * where the question panel sits above the board).
 */
export default function GuessBar({ forced, selected, guessing, error, onConfirm, onCancel }) {
  const reduceMotion = useReducedMotion();

  return (
    <motion.div
      className="dguess"
      role="region"
      aria-label="Make your guess"
      initial={reduceMotion ? { opacity: 0 } : { opacity: 0, y: 8 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: reduceMotion ? 0 : 0.25, ease: EASE_OUT }}
    >
      <style>{`
        .dguess {
          position: sticky; bottom: 16px; z-index: 20; margin-top: 16px;
          display: flex; flex-wrap: wrap; align-items: center; gap: 12px;
          padding: 12px 16px; background: var(--surface-0);
          border: 1px solid var(--accent); border-left-width: 3px; border-radius: var(--r);
        }
        /* Clear the fixed mobile bottom tab bar (navbar.js, shown at <=768px). */
        @media (max-width: 768px) {
          .dguess { bottom: calc(56px + env(safe-area-inset-bottom) + 12px); }
        }
        .dguess__text { flex: 1 1 180px; min-width: 0; }
        .dguess__label {
          font-family: 'DM Sans', sans-serif; font-size: 11px; font-weight: 600; letter-spacing: 0.08em;
          text-transform: uppercase; color: var(--accent-dim); margin: 0 0 2px;
        }
        .dguess__pick {
          font-family: 'Fraunces', serif; font-size: 16px; font-weight: 700; line-height: 1.3;
          color: var(--text-900); margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
        }
        .dguess__pick--empty { font-family: 'DM Sans', sans-serif; font-weight: 500; font-size: 14px; color: var(--text-600); }
        .dguess__error { flex-basis: 100%; font-family: 'DM Sans', sans-serif; font-size: 12px; font-weight: 500; color: var(--state-out); margin: 0; }
        .dguess__actions { display: flex; gap: 8px; margin-left: auto; }
      `}</style>

      <div className="dguess__text" aria-live="polite">
        <p className="dguess__label">{forced ? "Out of questions — make your guess." : "Guess mode"}</p>
        {selected ? (
          <p className="dguess__pick">{selected.name}</p>
        ) : (
          <p className="dguess__pick dguess__pick--empty">Tap a face to choose who it is.</p>
        )}
      </div>

      <div className="dguess__actions">
        {!forced && (
          <button type="button" className="daily-btn daily-btn--ghost" onClick={onCancel} disabled={guessing}>
            Cancel
          </button>
        )}
        <button
          type="button"
          className="daily-btn daily-btn--primary"
          onClick={onConfirm}
          disabled={!selected || guessing}
          aria-busy={guessing || undefined}
          aria-label={guessing ? "Submitting guess" : undefined}
        >
          {guessing ? <span className="daily-spinner" aria-hidden="true" /> : "Confirm guess"}
        </button>
      </div>

      {error && <p className="dguess__error" role="alert">{error}</p>}
    </motion.div>
  );
}

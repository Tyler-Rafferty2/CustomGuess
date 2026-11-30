"use client";
import { useState } from "react";

const MAX_QUESTION = 120;

const CHIP = {
  yes: { label: "Yes", mod: "yes" },
  no: { label: "No", mod: "no" },
  unclear: { label: "Can't tell", mod: "unclear" },
  invalid: { label: "Not a yes/no question", mod: "invalid" },
};

/**
 * Question input, question history with verdict chips, and the entry point
 * to guess mode. The board-side confirm controls live in GuessBar.
 *
 * onAsk(question) must resolve to true on success (the input is cleared) or
 * false on error (the input keeps its text; the parent shows `error`).
 */
export default function QuestionPanel({
  questions,
  used,
  max,
  finished,
  asking,
  error,
  notice,
  onAsk,
  guessMode,
  forcedGuess,
  onEnterGuess,
  onSeeResults,
}) {
  const [text, setText] = useState("");
  const outOfQuestions = used >= max;
  const askDisabled = asking || outOfQuestions || finished;
  const canSubmit = !askDisabled && text.trim().length > 0;

  const submit = async (e) => {
    e.preventDefault();
    if (!canSubmit) return;
    const ok = await onAsk(text.trim());
    if (ok) setText("");
  };

  // Counted questions are numbered 1..max; free (invalid) ones get a dash.
  const numbers = [];
  questions.reduce((n, q) => {
    const next = q.counted ? n + 1 : n;
    numbers.push(q.counted ? next : null);
    return next;
  }, 0);

  return (
    <section className="dq" aria-labelledby="dq-title">
      <style>{`
        .dq {
          background: var(--surface-0); border: 1px solid var(--border); border-radius: var(--r);
          padding: 16px; display: flex; flex-direction: column; gap: 16px;
        }
        @media (min-width: 640px) { .dq { padding: 20px; } }
        .dq__title {
          font-family: 'Fraunces', serif; font-size: 20px; font-weight: 700;
          line-height: 1.2; letter-spacing: -0.02em; color: var(--text-900); margin: 0;
        }
        .dq__form { display: flex; flex-direction: column; gap: 8px; }
        .dq__row { display: flex; gap: 8px; }
        .dq__input {
          flex: 1; min-width: 0; height: 44px; padding: 0 12px;
          background: var(--surface-0); border: 1px solid var(--border); border-radius: var(--r);
          font-family: 'DM Sans', sans-serif; font-size: 16px; color: var(--text-900);
          outline: none; transition: border-color 150ms;
        }
        @media (min-width: 640px) { .dq__input { font-size: 14px; } }
        .dq__input::placeholder { color: var(--text-400); }
        .dq__input:hover:not(:disabled) { border-color: var(--border-strong); }
        .dq__input:focus { border-color: var(--accent); outline: 2px solid var(--accent-light); outline-offset: 0; }
        .dq__input:disabled { opacity: 0.38; cursor: not-allowed; background: var(--surface-1); }
        .dq__meta-row { display: flex; justify-content: space-between; align-items: flex-start; gap: 8px; }
        .dq__meta {
          font-family: 'DM Sans', sans-serif; font-size: 12px; font-weight: 500; line-height: 1.5;
          color: var(--text-400); font-variant-numeric: tabular-nums; margin: 0;
        }
        .dq__error { font-family: 'DM Sans', sans-serif; font-size: 12px; font-weight: 500; line-height: 1.5; color: var(--state-out); margin: 0; }
        .dq__notice { font-family: 'DM Sans', sans-serif; font-size: 12px; font-weight: 500; line-height: 1.5; color: var(--text-600); margin: 0; }

        .dq__log { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 1px; background: var(--border); border: 1px solid var(--border); border-radius: var(--r); overflow: hidden; }
        .dq__item { display: flex; align-items: center; gap: 12px; padding: 8px 12px; background: var(--surface-0); }
        .dq__num {
          flex-shrink: 0; width: 16px; font-family: 'DM Sans', sans-serif; font-size: 12px; font-weight: 600;
          color: var(--text-400); font-variant-numeric: tabular-nums;
        }
        .dq__q { flex: 1; min-width: 0; font-family: 'DM Sans', sans-serif; font-size: 14px; line-height: 1.5; color: var(--text-900); overflow-wrap: anywhere; }
        .dq__item--invalid .dq__q { color: var(--text-400); }
        .dq__chipwrap { flex-shrink: 0; display: flex; flex-direction: column; align-items: flex-end; gap: 2px; }
        .dq__chip {
          display: inline-block; padding: 2px 8px; border: 1px solid currentColor; border-radius: var(--r);
          font-family: 'DM Sans', sans-serif; font-size: 11px; font-weight: 600; line-height: 1.4;
          letter-spacing: 0.08em; text-transform: uppercase; white-space: nowrap;
        }
        .dq__chip--yes { color: var(--state-live); }
        .dq__chip--no { color: var(--state-out); }
        .dq__chip--unclear { color: var(--text-600); border-color: var(--border-strong); background: var(--surface-1); }
        .dq__chip--invalid {
          color: var(--text-400); border-color: var(--border); letter-spacing: 0.02em; text-transform: none;
          white-space: normal; text-align: right; max-width: 120px;
        }
        .dq__free { font-family: 'DM Sans', sans-serif; font-size: 11px; font-weight: 500; color: var(--text-400); }
        .dq__empty { font-family: 'DM Sans', sans-serif; font-size: 14px; line-height: 1.6; color: var(--text-600); margin: 0; }

        .dq__guess { display: flex; flex-direction: column; gap: 8px; padding-top: 16px; border-top: 1px solid var(--border); }
        .dq__guess-copy { font-family: 'DM Sans', sans-serif; font-size: 14px; font-weight: 600; line-height: 1.5; color: var(--text-900); margin: 0; }
        .dq__guess-copy--forced { color: var(--accent-dim); }
      `}</style>

      <h2 id="dq-title" className="dq__title">Ask a question</h2>

      <form className="dq__form" onSubmit={submit}>
        <div className="dq__row">
          <input
            className="dq__input"
            type="text"
            value={text}
            onChange={(e) => setText(e.target.value.slice(0, MAX_QUESTION))}
            maxLength={MAX_QUESTION}
            placeholder={outOfQuestions || finished ? "No questions left" : "Are they wearing glasses?"}
            aria-label="Your yes/no question"
            aria-describedby="dq-note"
            disabled={outOfQuestions || finished}
            readOnly={asking}
            autoComplete="off"
            enterKeyHint="send"
          />
          <button type="submit" className="daily-btn daily-btn--primary" disabled={!canSubmit} aria-busy={asking || undefined} aria-label={asking ? "Asking" : undefined}>
            {asking ? <span className="daily-spinner" aria-hidden="true" /> : "Ask"}
          </button>
        </div>
        <div className="dq__meta-row">
          <p id="dq-note" className="dq__meta">Answers are generated by AI from the character&apos;s picture.</p>
          {!finished && !outOfQuestions && <span className="dq__meta" aria-hidden="true">{text.length}/{MAX_QUESTION}</span>}
        </div>
        <div role="alert">
          {error && <p className="dq__error">{error}</p>}
        </div>
        {notice && !error && <p className="dq__notice" role="status">{notice}</p>}
      </form>

      <div aria-live="polite">
        {questions.length === 0 ? (
          <p className="dq__empty">
            No questions yet. Ask about what you can see: hair, glasses, hats, smiles.
          </p>
        ) : (
          <ol className="dq__log" aria-label="Questions asked">
            {questions.map((q, i) => {
              const chip = CHIP[q.verdict] || CHIP.unclear;
              const isFree = !q.counted;
              return (
                <li key={i} className={`dq__item${isFree ? " dq__item--invalid" : ""}`}>
                  <span className="dq__num" aria-hidden="true">{isFree ? "–" : numbers[i]}</span>
                  <span className="dq__q">{q.question}</span>
                  <span className="dq__chipwrap">
                    <span className={`dq__chip dq__chip--${chip.mod}`}>{chip.label}</span>
                    {isFree && <span className="dq__free">Free, not counted</span>}
                  </span>
                </li>
              );
            })}
          </ol>
        )}
      </div>

      <div className="dq__guess">
        {finished ? (
          <button type="button" className="daily-btn daily-btn--primary daily-btn--block" onClick={onSeeResults}>
            See results
          </button>
        ) : forcedGuess ? (
          <p className="dq__guess-copy dq__guess-copy--forced">Out of questions — make your guess.</p>
        ) : guessMode ? (
          <p className="dq__guess-copy">Tap a face on the board, then confirm your guess.</p>
        ) : (
          <button type="button" className="daily-btn daily-btn--secondary daily-btn--block" onClick={onEnterGuess}>
            Make your guess
          </button>
        )}
      </div>
    </section>
  );
}

/**
 * Page layout styles for /daily plus the shared .daily-btn / .daily-spinner
 * classes used by every component under components/daily/.
 * Tokens come from globals.css (designSchema v3.0).
 */
export default function DailyPageStyles() {
  return (
    <style>{`
        /* Page shell: site Navbar + content. The mobile tab bar's space is
           reserved by the global body padding-bottom (globals.css); below
           1024px the pinned question dock's height comes from
           --daily-dock-h (QuestionPanel). */
        .daily-page { min-height: 100vh; background: var(--bg); display: flex; flex-direction: column; }
        .daily {
          flex: 1; width: 100%; box-sizing: border-box;
          max-width: 1280px; margin: 0 auto;
          padding: 12px 8px calc(var(--daily-dock-h, 0px) + 24px);
          font-family: 'DM Sans', sans-serif; color: var(--text-900);
        }
        @media (min-width: 640px) { .daily { padding-top: 24px; } }
        @media (min-width: 768px) { .daily { padding-left: 24px; padding-right: 24px; } }
        @media (min-width: 1024px) { .daily { padding: 32px 24px 64px; } }

        /* Kept compact: every pixel here comes out of the board's fit height. */
        .daily__header { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; margin-bottom: 12px; flex-wrap: wrap; }
        @media (min-width: 640px) { .daily__header { margin-bottom: 16px; } }
        .daily__eyebrow {
          font-size: 11px; font-weight: 600; letter-spacing: 0.08em; text-transform: uppercase;
          color: var(--accent); margin: 0 0 4px;
        }
        .daily__title {
          font-family: 'Fraunces', serif; font-weight: 700; font-size: 26px; line-height: 1.1;
          letter-spacing: -0.02em; margin: 0;
        }
        @media (min-width: 768px) { .daily__title { font-size: 32px; } }
        .daily__sub { font-size: 14px; line-height: 1.6; color: var(--text-600); margin: 4px 0 0; overflow-wrap: anywhere; }
        .daily__sub a { color: var(--text-900); font-weight: 600; text-decoration: none; }
        .daily__sub a:hover { color: var(--accent); text-decoration: underline; }
        .daily__sub a:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: var(--r); }
        .daily__counter { text-align: right; }
        .daily__counter-value {
          display: block; font-family: 'Fraunces', serif; font-weight: 700; font-size: 26px; line-height: 1.1;
          font-variant-numeric: tabular-nums;
        }
        .daily__counter-label { font-size: 12px; font-weight: 500; color: var(--text-400); }

        .daily__notice {
          margin: 0 0 16px; padding: 12px 16px;
          background: var(--surface-0); border: 1px solid var(--border); border-left: 3px solid var(--accent);
          border-radius: var(--r); font-size: 14px; line-height: 1.6; color: var(--text-600);
        }

        .daily__layout { display: flex; flex-direction: column; gap: 16px; }
        /* Below desktop the board comes first; the input is pinned in the dock
           and the question log follows the board. */
        @media (max-width: 1023px) { .daily__panel { order: 1; } }
        @media (min-width: 1024px) {
          .daily__layout { display: grid; grid-template-columns: minmax(0, 1fr) 320px; grid-template-areas: "board panel"; align-items: start; }
          /* Sticky so the input stays in reach while flipping; scrolls itself if the log gets long. */
          .daily__panel { grid-area: panel; position: sticky; top: 24px; max-height: calc(100vh - 48px); overflow-y: auto; }
          .daily__board { grid-area: board; }
        }
        /* No padding or border around the board, so faces get every pixel.
           Guess mode is shown with an outline, which takes no layout space. */
        .daily__board {
          padding: 0; border: none; border-radius: var(--r);
          outline: 2px solid transparent; outline-offset: 3px;
          transition: outline-color 250ms;
        }
        .daily__board--guess { outline-color: var(--accent); }

        .daily__state {
          max-width: 480px; margin: 48px auto; padding: 32px 24px; text-align: center;
          background: var(--surface-0); border: 1px solid var(--border); border-radius: var(--r);
        }
        .daily__state h1 { font-family: 'Fraunces', serif; font-weight: 700; font-size: 26px; line-height: 1.1; letter-spacing: -0.02em; margin: 0 0 8px; }
        .daily__state p { font-size: 14px; line-height: 1.6; color: var(--text-600); margin: 0 0 24px; }
        .daily__state-actions { display: flex; gap: 8px; justify-content: center; flex-wrap: wrap; }
        .daily__loading { display: flex; align-items: center; justify-content: center; gap: 12px; padding: 96px 0; color: var(--text-600); font-size: 14px; }

        /* Shared buttons for the daily page — designSchema <Button /> */
        .daily-btn {
          height: 44px; padding: 0 20px; flex-shrink: 0;
          display: inline-flex; align-items: center; justify-content: center; gap: 8px;
          border-radius: var(--r); border: 1px solid transparent;
          font-family: 'DM Sans', sans-serif; font-size: 14px; font-weight: 600; letter-spacing: 0.02em;
          cursor: pointer; text-decoration: none; white-space: nowrap;
          transition: background 150ms, border-color 150ms, color 150ms, transform 80ms;
        }
        .daily-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
        .daily-btn:active:not(:disabled) { transform: scale(0.98); }
        .daily-btn:disabled { opacity: 0.38; cursor: not-allowed; }
        .daily-btn--block { width: 100%; }
        .daily-btn--primary { background: var(--accent); border-color: var(--accent); color: var(--surface-0); }
        .daily-btn--primary:hover:not(:disabled) { background: var(--accent-dim); border-color: var(--accent-dim); }
        .daily-btn--secondary { background: var(--surface-1); border-color: var(--border); color: var(--text-900); }
        .daily-btn--secondary:hover:not(:disabled) { border-color: var(--border-strong); background: var(--surface-2); }
        .daily-btn--ghost { background: transparent; border-color: var(--border); color: var(--text-900); }
        .daily-btn--ghost:hover:not(:disabled) { border-color: var(--border-strong); background: var(--surface-1); }
        .daily-spinner {
          width: 16px; height: 16px; border: 2px solid currentColor; border-right-color: transparent;
          border-radius: 50%; /* circular spinner — explicit radius exception */
          animation: gw-spin 0.8s linear infinite;
        }
    `}</style>
  );
}

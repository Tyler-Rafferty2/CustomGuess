"use client";
import { useRef } from "react";
import { motion, useReducedMotion } from "framer-motion";
import { imgUrl } from "@/lib/imgUrl";

/* Motion tokens — designSchema v3.0 §7 */
const DUR_SCENE = 0.6;
const EASE_SNAP = [0.34, 1.56, 0.64, 1];

const ARROW_DELTA = { ArrowLeft: "left", ArrowRight: "right", ArrowUp: "up", ArrowDown: "down" };

function initials(name) {
  return (name || "?")
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0].toUpperCase())
    .join("");
}

function Face({ character, decorative }) {
  const src = imgUrl(character.image);
  if (!src) {
    return (
      <span className="dcard__initials" aria-hidden={decorative || undefined}>
        {initials(character.name)}
      </span>
    );
  }
  return (
    // eslint-disable-next-line @next/next/no-img-element -- remote user uploads, sized by the grid
    <img
      src={src}
      alt={decorative ? "" : character.name}
      loading="lazy"
      draggable={false}
    />
  );
}

function DailyCard({ character, flipped, selected, guessMode, finished, mark, reduceMotion, onActivate }) {
  let label = character.name;
  if (mark === "answer") label += ", the hidden character";
  else if (mark === "guess") label += ", your guess";
  if (flipped) label += ", eliminated";
  if (guessMode) label = `Guess ${label}${selected ? ", selected" : ""}`;

  const cls = [
    "dcard",
    selected && "dcard--selected",
    mark && `dcard--${mark}`,
    guessMode && "dcard--guessing",
  ].filter(Boolean).join(" ");

  return (
    <li className="dboard__cell">
      <button
        type="button"
        data-card=""
        className={cls}
        onClick={onActivate}
        disabled={finished}
        aria-label={label}
        aria-pressed={finished ? undefined : guessMode ? selected : flipped}
      >
        <motion.span
          className="dcard__inner"
          initial={false}
          animate={{ rotateY: flipped ? 180 : 0 }}
          transition={reduceMotion ? { duration: 0 } : { duration: DUR_SCENE, ease: EASE_SNAP }}
        >
          <span className="dcard__face dcard__front">
            <span className="dcard__img"><Face character={character} /></span>
            <span className="dcard__name">{character.name}</span>
          </span>
          <span className="dcard__face dcard__back" aria-hidden="true">
            <span className="dcard__img dcard__img--out">
              <Face character={character} decorative />
              <svg className="dcard__strike" viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
                <line x1="6" y1="94" x2="94" y2="6" vectorEffect="non-scaling-stroke" />
              </svg>
            </span>
            <span className="dcard__name">{character.name}</span>
          </span>
        </motion.span>
        {mark && (
          <span className={`dcard__badge dcard__badge--${mark}`} aria-hidden="true">
            {mark === "answer" ? "Answer" : "Guess"}
          </span>
        )}
      </button>
    </li>
  );
}

/**
 * Grid of today's faces. Tapping flips a face down/up; in guess mode a tap
 * selects it instead. When the puzzle is finished the hidden character is
 * marked (and always shown face up) and the cards are inert.
 */
export default function DailyBoard({
  board,
  flips,
  onToggleFlip,
  guessMode,
  selectedId,
  onSelect,
  finished,
  hiddenId,
  guessId,
}) {
  const reduceMotion = useReducedMotion();
  const gridRef = useRef(null);

  // Arrow-key navigation between cards (Tab still works as usual).
  const onKeyDown = (e) => {
    const dir = ARROW_DELTA[e.key];
    const grid = gridRef.current;
    if (!dir || !grid) return;
    const buttons = Array.from(grid.querySelectorAll("button[data-card]:not(:disabled)"));
    const i = buttons.indexOf(document.activeElement);
    if (i < 0) return;
    const cols = getComputedStyle(grid).gridTemplateColumns.split(" ").filter(Boolean).length || 1;
    const delta = dir === "left" ? -1 : dir === "right" ? 1 : dir === "up" ? -cols : cols;
    const target = buttons[i + delta];
    if (target) {
      e.preventDefault();
      target.focus();
    }
  };

  return (
    <>
      <style>{`
        .dboard {
          list-style: none; margin: 0; padding: 0;
          display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px;
        }
        @media (min-width: 640px) {
          .dboard { grid-template-columns: repeat(6, minmax(0, 1fr)); gap: 12px; }
        }
        .dboard__cell { min-width: 0; }

        .dcard {
          position: relative; display: block; width: 100%;
          padding: 0; margin: 0; background: none; border: none;
          border-radius: var(--r); cursor: pointer; perspective: 800px;
          font: inherit; color: inherit; text-align: center;
          -webkit-tap-highlight-color: transparent;
          transition: transform 80ms;
        }
        .dcard:disabled { cursor: default; }
        .dcard:active:not(:disabled) { transform: scale(0.98); }
        .dcard:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }

        .dcard__inner {
          position: relative; display: block;
          transform-style: preserve-3d; -webkit-transform-style: preserve-3d;
        }
        .dcard__face {
          display: flex; flex-direction: column; gap: 4px; padding: 4px;
          background: var(--surface-0); border: 1px solid var(--border); border-radius: var(--r);
          backface-visibility: hidden; -webkit-backface-visibility: hidden;
          transition: border-color 150ms, background 150ms, box-shadow 150ms;
        }
        .dcard__back {
          position: absolute; inset: 0;
          transform: rotateY(180deg);
          background: var(--surface-2); border-color: var(--border-strong);
        }
        @media (hover: hover) {
          .dcard:hover:not(:disabled) .dcard__front { border-color: var(--border-strong); background: var(--surface-1); }
        }

        .dcard__img {
          position: relative; display: block; width: 100%; aspect-ratio: 1 / 1;
          border-radius: var(--r); overflow: hidden; background: var(--surface-1);
        }
        .dcard__img img { width: 100%; height: 100%; object-fit: cover; display: block; user-select: none; }
        .dcard__img--out img { filter: grayscale(1); opacity: 0.35; }
        .dcard__initials {
          width: 100%; height: 100%; display: flex; align-items: center; justify-content: center;
          font-family: 'Fraunces', serif; font-weight: 700; font-size: 20px; color: var(--text-600);
        }
        .dcard__img--out .dcard__initials { opacity: 0.35; }
        .dcard__strike { position: absolute; inset: 0; width: 100%; height: 100%; }
        .dcard__strike line { stroke: var(--state-out); stroke-width: 2px; }

        .dcard__name {
          display: block; padding: 0 2px 2px;
          font-family: 'Fraunces', serif; font-weight: 700; font-size: 12px; line-height: 1.3;
          color: var(--text-900); white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
        }
        @media (min-width: 640px) { .dcard__name { font-size: 13px; } }
        .dcard__back .dcard__name { color: var(--text-400); text-decoration: line-through; }

        /* Guess mode: selection is an accent border + ring (designSchema: selected state) */
        .dcard--selected .dcard__face,
        .dcard--selected:hover .dcard__face { border-color: var(--accent); box-shadow: 0 0 0 1px var(--accent); }

        /* Finished: the answer is marked "live", a wrong guess "out". */
        .dcard--answer .dcard__face { border-color: var(--state-live); box-shadow: 0 0 0 1px var(--state-live); }
        .dcard--guess .dcard__face { border-color: var(--state-out); box-shadow: 0 0 0 1px var(--state-out); }

        .dcard__badge {
          position: absolute; top: 8px; left: 50%; transform: translateX(-50%); z-index: 2;
          padding: 2px 6px; border-radius: var(--r); white-space: nowrap;
          font-family: 'DM Sans', sans-serif; font-size: 11px; font-weight: 600;
          letter-spacing: 0.08em; text-transform: uppercase; line-height: 1.4;
          color: var(--surface-0);
        }
        .dcard__badge--answer { background: var(--state-live); }
        .dcard__badge--guess { background: var(--state-out); }
      `}</style>

      <ol
        ref={gridRef}
        className="dboard"
        aria-label={guessMode ? "Board — choose your guess" : "Board — tap a face to flip it down"}
        onKeyDown={onKeyDown}
      >
        {board.map((c) => {
          let mark = null;
          if (finished && c.id === hiddenId) mark = "answer";
          else if (finished && guessId && c.id === guessId) mark = "guess";
          // Once finished, the answer is always shown face up.
          const flipped = flips.has(c.id) && mark !== "answer";
          return (
            <DailyCard
              key={c.id}
              character={c}
              flipped={flipped}
              selected={guessMode && selectedId === c.id}
              guessMode={guessMode}
              finished={finished}
              mark={mark}
              reduceMotion={reduceMotion}
              onActivate={() => (guessMode ? onSelect(c.id) : onToggleFlip(c.id))}
            />
          );
        })}
      </ol>
    </>
  );
}

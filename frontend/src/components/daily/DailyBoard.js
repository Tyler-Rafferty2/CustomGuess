"use client";
import { useEffect, useRef } from "react";
import { motion, useReducedMotion } from "framer-motion";
import { imgUrl } from "@/lib/imgUrl";
import { useFaceZoom } from "./FaceZoom";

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

function DailyCard({ character, flipped, selected, guessMode, finished, mark, reduceMotion, onActivate, zoom }) {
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

  // Finished cards use aria-disabled rather than `disabled` so they still get
  // pointer events and focus, which the zoom needs.
  return (
    <li className="dboard__cell">
      <button
        type="button"
        data-card=""
        className={cls}
        {...zoom.bind(character)}
        onClick={() => {
          // A long-press opened the zoom: don't also flip/select.
          if (zoom.consumeClick() || finished) return;
          onActivate();
        }}
        aria-disabled={finished || undefined}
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
            <span className="dcard__img"><Face character={character} decorative /></span>
            <span className="dcard__name" aria-hidden="true">{character.name}</span>
          </span>
          <span className="dcard__face dcard__back" aria-hidden="true">
            <span className="dcard__img dcard__img--out">
              <Face character={character} decorative />
              <svg className="dcard__strike" viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
                <line x1="6" y1="94" x2="94" y2="6" vectorEffect="non-scaling-stroke" />
              </svg>
            </span>
            <span className="dcard__name" aria-hidden="true">{character.name}</span>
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
 * Grid of today's 12 faces, sized to fit the viewport. Tapping flips a face
 * down/up; in guess mode a tap selects it instead. Hover (mouse) or
 * long-press (touch) enlarges a face — see FaceZoom. When the puzzle is
 * finished the hidden character is marked (and always shown face up) and the
 * cards can no longer be flipped, though they can still be zoomed.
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
  const zoom = useFaceZoom();
  const count = board?.length || 0;

  // Size the board to the space actually left on screen, measured rather than
  // guessed: from the grid's top edge to the bottom of the viewport, minus the
  // page's bottom padding (which includes the pinned mobile dock) and the
  // body's bottom padding (the mobile tab bar). Faces are square, so the
  // widest grid whose rows all fit is cols*face + gaps. CSS caps still apply.
  useEffect(() => {
    const grid = gridRef.current;
    if (!grid || typeof window === "undefined") return;
    const main = grid.closest(".daily");
    let raf = 0;
    const fit = () => {
      cancelAnimationFrame(raf);
      raf = requestAnimationFrame(() => {
        const cs = getComputedStyle(grid);
        const cols = cs.gridTemplateColumns.split(" ").filter(Boolean).length || 1;
        const rows = Math.max(1, Math.ceil(count / cols));
        const gap = parseFloat(cs.columnGap) || 0;
        const top = grid.getBoundingClientRect().top + window.scrollY;
        const padMain = main ? parseFloat(getComputedStyle(main).paddingBottom) || 0 : 0;
        const padBody = parseFloat(getComputedStyle(document.body).paddingBottom) || 0;
        const avail = window.innerHeight - top - padMain - padBody;
        const face = (avail - (rows - 1) * gap) / rows;
        const width = Math.floor(cols * face + (cols - 1) * gap);
        grid.style.setProperty("--fit-w", `${Math.max(0, width)}px`);
      });
    };
    fit();
    window.addEventListener("resize", fit);
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(fit) : null;
    if (ro && main) ro.observe(main);
    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener("resize", fit);
      if (ro) ro.disconnect();
    };
  }, [count]);

  // Arrow-key navigation between cards (Tab still works as usual).
  const onKeyDown = (e) => {
    const dir = ARROW_DELTA[e.key];
    const grid = gridRef.current;
    if (!dir || !grid) return;
    const buttons = Array.from(grid.querySelectorAll("button[data-card]"));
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
        /* 12 faces: 3 columns on phones (4 rows), 4 columns from 640px (3 rows).
           The grid's max-width comes from --fit-w, measured in JS (see the
           effect above) so all rows fit on screen. --fit-h is only a CSS
           fallback before measurement: the height left for the board once the
           navbar, header, pinned question dock and bottom tab bar are taken
           out. A card is ~square, so width = fit-h * cols / rows. Faces never
           shrink below ~80px (240px grid) and cap at 240px on big screens. */
        .dboard {
          --fit-h: calc(100dvh - 284px - env(safe-area-inset-bottom));
          list-style: none; margin: 0 auto; padding: 0; width: 100%;
          max-width: max(240px, min(100%, var(--fit-w, calc(var(--fit-h) * 3 / 4))));
          display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 4px;
        }
        @media (min-width: 640px) {
          .dboard {
            --fit-h: calc(100dvh - 288px - env(safe-area-inset-bottom));
            max-width: max(320px, min(100%, 996px, var(--fit-w, calc(var(--fit-h) * 4 / 3))));
            grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 6px;
          }
        }
        /* No bottom tab bar above 768px (navbar.js). */
        @media (min-width: 769px) { .dboard { --fit-h: calc(100dvh - 238px); } }
        /* Desktop: question panel is a side column, no pinned dock. */
        @media (min-width: 1024px) { .dboard { --fit-h: calc(100dvh - 190px); } }
        .dboard__cell { min-width: 0; }

        .dcard {
          position: relative; display: block; width: 100%;
          padding: 0; margin: 0; background: none; border: none;
          border-radius: var(--r); cursor: pointer; perspective: 800px;
          font: inherit; color: inherit; text-align: left;
          -webkit-tap-highlight-color: transparent;
          -webkit-touch-callout: none; user-select: none; -webkit-user-select: none;
          transition: transform 80ms;
        }
        .dcard[aria-disabled="true"] { cursor: default; }
        .dcard:active:not([aria-disabled="true"]) { transform: scale(0.98); }
        .dcard:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }

        .dcard__inner {
          position: relative; display: block;
          transform-style: preserve-3d; -webkit-transform-style: preserve-3d;
        }
        .dcard__face {
          position: relative; display: block; overflow: hidden;
          background: var(--surface-0); border: none; border-radius: var(--r);
          backface-visibility: hidden; -webkit-backface-visibility: hidden;
          /* No resting border: the picture runs edge to edge. States use an
             inset outline, which draws over the image and takes no space. */
          outline: 3px solid transparent; outline-offset: -3px;
          transition: outline-color 150ms, background 150ms;
        }
        .dcard__back {
          position: absolute; inset: 0;
          transform: rotateY(180deg);
          background: var(--surface-2);
        }
        @media (hover: hover) {
          .dcard:hover:not([aria-disabled="true"]) .dcard__front { outline-color: var(--border-strong); }
        }

        .dcard__img {
          position: relative; display: block; width: 100%; aspect-ratio: 1 / 1;
          overflow: hidden; background: var(--surface-1);
        }
        .dcard__img img {
          width: 100%; height: 100%; object-fit: cover; display: block;
          user-select: none; -webkit-user-select: none; -webkit-touch-callout: none;
        }
        .dcard__back .dcard__img { background: var(--surface-2); }
        .dcard__img--out img { filter: grayscale(1); opacity: 0.35; }
        .dcard__initials {
          width: 100%; height: 100%; display: flex; align-items: center; justify-content: center;
          padding-bottom: 20px; box-sizing: border-box;
          font-family: 'Fraunces', serif; font-weight: 700; font-size: 20px; color: var(--text-600);
        }
        .dcard__img--out .dcard__initials { opacity: 0.35; }
        .dcard__strike { position: absolute; inset: 0; width: 100%; height: 100%; }
        .dcard__strike line { stroke: var(--state-out); stroke-width: 2px; }

        /* Name overlaid on the bottom of the picture: a near-opaque surface
           band so text-900 stays well above 4.5:1 over any photo. */
        .dcard__name {
          position: absolute; left: 0; right: 0; bottom: 0; z-index: 1;
          display: block; padding: 2px 6px;
          background: color-mix(in srgb, var(--surface-0) 88%, transparent);
          border-top: 1px solid color-mix(in srgb, var(--border) 80%, transparent);
          font-family: 'Fraunces', serif; font-weight: 700; font-size: 12px; line-height: 1.4;
          color: var(--text-900); white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
        }
        @media (min-width: 640px) { .dcard__name { font-size: 13px; padding: 4px 8px; } }
        @media (min-width: 1024px) { .dcard__name { font-size: 14px; } }
        /* Eliminated: muted band, struck-through name (text-600 keeps it readable). */
        .dcard__back .dcard__name {
          background: color-mix(in srgb, var(--surface-2) 92%, transparent);
          border-top-color: var(--border-strong);
          color: var(--text-600); text-decoration: line-through; text-decoration-color: var(--state-out);
        }

        /* Guess mode: selection is an accent inset outline (designSchema: selected state) */
        .dcard--selected .dcard__face,
        .dcard--selected:hover .dcard__face { outline-color: var(--accent); }

        /* Finished: the answer is marked "live", a wrong guess "out". */
        .dcard--answer .dcard__face { outline-color: var(--state-live); }
        .dcard--guess .dcard__face { outline-color: var(--state-out); }

        .dcard__badge {
          position: absolute; top: 6px; left: 50%; transform: translateX(-50%); z-index: 2;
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
        aria-label={guessMode ? "Board — choose your guess" : "Board — tap a face to flip it down, press Z to enlarge"}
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
              zoom={zoom}
            />
          );
        })}
      </ol>
      {zoom.layer}
    </>
  );
}

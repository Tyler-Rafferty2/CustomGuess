"use client";
import { useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { AnimatePresence, motion, useReducedMotion } from "framer-motion";
import { X } from "lucide-react";
import { imgUrl } from "@/lib/imgUrl";

/* Motion tokens — designSchema v3.0 §7 */
const DUR_DEFAULT = 0.25;
const DUR_SLOW = 0.4;
const EASE_OUT = [0.0, 0.0, 0.2, 1];
const EASE_IN = [0.4, 0.0, 1.0, 1];

const HOVER_DELAY_MS = 300;
const LONG_PRESS_MS = 450;
const MOVE_TOLERANCE_PX = 10;
const PREVIEW_SCALE = 2.5;
const PREVIEW_MAX_PX = 420;
const PREVIEW_NAME_PX = 36;
const EDGE_PX = 16;

function canHover() {
  return typeof window !== "undefined" && !!window.matchMedia?.("(hover: hover) and (pointer: fine)").matches;
}

function initials(name) {
  return (name || "?")
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0].toUpperCase())
    .join("");
}

function ZoomImage({ character }) {
  const src = imgUrl(character.image);
  if (!src) return <span className="fzoom__initials" aria-hidden="true">{initials(character.name)}</span>;
  // eslint-disable-next-line @next/next/no-img-element -- remote user uploads
  return <img src={src} alt="" draggable={false} />;
}

/**
 * Enlarged face views for the daily board.
 *
 * - Mouse (hover-capable pointers): resting on a card for 300ms shows a
 *   floating preview beside it. The preview ignores pointer events, so it
 *   never blocks clicking.
 * - Touch/pen: a 450ms long-press opens a full-screen lightbox. Moving or
 *   scrolling cancels the press, and the click that follows a long-press is
 *   swallowed so the card doesn't also flip.
 * - Keyboard: "z" on a focused card opens the lightbox; Escape closes it and
 *   focus returns to the card.
 *
 * Usage: spread bind(character) on each card button, call consumeClick() at
 * the top of the card's click handler (returns true when the click should be
 * ignored), and render `layer` once.
 */
export function useFaceZoom() {
  const [hover, setHover] = useState(null); // { character, rect }
  const [lightbox, setLightbox] = useState(null); // { character, returnFocus }
  const [mounted, setMounted] = useState(false);
  const hoverTimer = useRef(null);
  const pressTimer = useRef(null);
  const pressStart = useRef(null);
  const suppressClick = useRef(false);

  useEffect(() => {
    setMounted(true);
    return () => {
      clearTimeout(hoverTimer.current);
      clearTimeout(pressTimer.current);
    };
  }, []);

  const clearHover = useCallback(() => {
    clearTimeout(hoverTimer.current);
    hoverTimer.current = null;
    setHover(null);
  }, []);

  const clearPress = useCallback(() => {
    clearTimeout(pressTimer.current);
    pressTimer.current = null;
    pressStart.current = null;
  }, []);

  // The preview is positioned from the card's rect, so drop it when the page moves.
  useEffect(() => {
    if (!hover) return;
    const close = () => setHover(null);
    window.addEventListener("scroll", close, { passive: true, capture: true });
    window.addEventListener("resize", close);
    return () => {
      window.removeEventListener("scroll", close, { capture: true });
      window.removeEventListener("resize", close);
    };
  }, [hover]);

  const openLightbox = useCallback((character, el) => {
    clearHover();
    clearPress();
    setLightbox({ character, returnFocus: el || null });
  }, [clearHover, clearPress]);

  const lightboxRef = useRef(null);
  lightboxRef.current = lightbox;

  const closeLightbox = useCallback(() => {
    const el = lightboxRef.current?.returnFocus;
    setLightbox(null);
    suppressClick.current = false;
    if (el && el.isConnected) {
      // After this render commits, so focus lands on the card, not the dialog.
      setTimeout(() => el.focus({ preventScroll: true }), 0);
    }
  }, []);

  const consumeClick = useCallback(() => {
    if (!suppressClick.current) return false;
    suppressClick.current = false;
    return true;
  }, []);

  const bind = (character) => ({
    onPointerEnter: (e) => {
      if (e.pointerType !== "mouse" || !canHover()) return;
      const el = e.currentTarget;
      clearTimeout(hoverTimer.current);
      hoverTimer.current = setTimeout(() => {
        hoverTimer.current = null;
        if (el.isConnected) setHover({ character, rect: el.getBoundingClientRect() });
      }, HOVER_DELAY_MS);
    },
    onPointerLeave: (e) => {
      if (e.pointerType === "mouse") clearHover();
      else clearPress();
    },
    onPointerDown: (e) => {
      suppressClick.current = false;
      if (e.pointerType === "mouse") return;
      const el = e.currentTarget;
      pressStart.current = { x: e.clientX, y: e.clientY, id: e.pointerId };
      clearTimeout(pressTimer.current);
      pressTimer.current = setTimeout(() => {
        pressTimer.current = null;
        pressStart.current = null;
        suppressClick.current = true;
        openLightbox(character, el);
      }, LONG_PRESS_MS);
    },
    onPointerMove: (e) => {
      const s = pressStart.current;
      if (!s || e.pointerId !== s.id) return;
      if (Math.hypot(e.clientX - s.x, e.clientY - s.y) > MOVE_TOLERANCE_PX) clearPress();
    },
    onPointerUp: clearPress,
    onPointerCancel: clearPress, // fires when the browser takes the touch for scrolling
    onContextMenu: (e) => {
      // Stop the OS long-press menu (save image, etc.) from fighting the zoom.
      // Mouse right-clicks never set these, so the normal menu still works.
      if (pressStart.current || suppressClick.current) e.preventDefault();
    },
    onKeyDown: (e) => {
      if ((e.key === "z" || e.key === "Z") && !e.altKey && !e.ctrlKey && !e.metaKey) {
        e.preventDefault();
        openLightbox(character, e.currentTarget);
      }
    },
    "aria-keyshortcuts": "z",
  });

  const layer = mounted
    ? createPortal(
        <>
          <FaceZoomStyles />
          <AnimatePresence>
            {hover && !lightbox && (
              <HoverPreview key={`hover-${hover.character.id}`} character={hover.character} rect={hover.rect} />
            )}
          </AnimatePresence>
          <AnimatePresence>
            {lightbox && <Lightbox key="lightbox" character={lightbox.character} onClose={closeLightbox} />}
          </AnimatePresence>
        </>,
        document.body,
      )
    : null;

  return { bind, consumeClick, layer };
}

function HoverPreview({ character, rect }) {
  const reduceMotion = useReducedMotion();
  const vw = window.innerWidth;
  const vh = window.innerHeight;
  const size = Math.max(
    0,
    Math.round(Math.min(rect.width * PREVIEW_SCALE, PREVIEW_MAX_PX, vw - EDGE_PX * 2, vh - EDGE_PX * 2 - PREVIEW_NAME_PX)),
  );
  const h = size + PREVIEW_NAME_PX;

  // Prefer the right of the card, then the left, then centred over it.
  let left = rect.right + 12;
  if (left + size > vw - EDGE_PX) left = rect.left - 12 - size;
  if (left < EDGE_PX) left = Math.min(vw - EDGE_PX - size, Math.max(EDGE_PX, rect.left + rect.width / 2 - size / 2));
  const top = Math.min(vh - EDGE_PX - h, Math.max(EDGE_PX, rect.top + rect.height / 2 - h / 2));

  return (
    <motion.div
      className="fzoom-preview"
      aria-hidden="true"
      style={{ left, top, width: size }}
      initial={reduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.96 }}
      animate={{ opacity: 1, scale: 1, transition: { duration: reduceMotion ? 0 : DUR_DEFAULT, ease: EASE_OUT } }}
      exit={{ opacity: 0, transition: { duration: reduceMotion ? 0 : 0.15, ease: EASE_IN } }}
    >
      <span className="fzoom__img" style={{ height: size }}>
        <ZoomImage character={character} />
      </span>
      <span className="fzoom-preview__name">{character.name}</span>
    </motion.div>
  );
}

function Lightbox({ character, onClose }) {
  const reduceMotion = useReducedMotion();
  const closeRef = useRef(null);
  const downInside = useRef(false);

  useEffect(() => {
    closeRef.current?.focus({ preventScroll: true });
    const onKey = (e) => {
      if (e.key === "Escape" || e.key === "z" || e.key === "Z") {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      } else if (e.key === "Tab") {
        // The close button is the only focusable element: keep focus in the dialog.
        e.preventDefault();
        closeRef.current?.focus();
      }
    };
    document.addEventListener("keydown", onKey, true);
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey, true);
      document.body.style.overflow = prevOverflow;
    };
  }, [onClose]);

  // Only a tap that started inside the lightbox closes it. The click the
  // browser synthesises when the long-press finger lifts started on the card,
  // so it can't close the lightbox the instant it opens.
  const onPointerDown = () => { downInside.current = true; };
  const onClick = (e) => {
    if (downInside.current || e.detail === 0) onClose();
    downInside.current = false;
  };

  return (
    <motion.div
      className="fzoom-backdrop"
      onPointerDown={onPointerDown}
      onClick={onClick}
      initial={{ opacity: 0 }}
      animate={{ opacity: 1, transition: { duration: reduceMotion ? 0 : DUR_SLOW, ease: EASE_OUT } }}
      exit={{ opacity: 0, transition: { duration: reduceMotion ? 0 : DUR_DEFAULT, ease: EASE_IN } }}
    >
      <motion.div
        className="fzoom-panel"
        role="dialog"
        aria-modal="true"
        aria-label={`${character.name}, enlarged`}
        initial={reduceMotion ? { opacity: 0 } : { opacity: 0, y: 16 }}
        animate={{ opacity: 1, y: 0, transition: { duration: reduceMotion ? 0 : DUR_SLOW, ease: EASE_OUT } }}
        exit={reduceMotion ? { opacity: 0, transition: { duration: 0 } } : { opacity: 0, y: 16, transition: { duration: DUR_DEFAULT, ease: EASE_IN } }}
      >
        <div className="fzoom-panel__head">
          <p className="fzoom-panel__name">{character.name}</p>
          <button
            ref={closeRef}
            type="button"
            className="fzoom-panel__close"
            aria-label="Close enlarged view"
            onClick={(e) => {
              e.stopPropagation();
              if (downInside.current || e.detail === 0) onClose();
              downInside.current = false;
            }}
          >
            <X size={20} aria-hidden="true" />
          </button>
        </div>
        <span className="fzoom__img fzoom-panel__img">
          <ZoomImage character={character} />
        </span>
        <p className="fzoom-panel__hint">Tap anywhere to close</p>
      </motion.div>
    </motion.div>
  );
}

function FaceZoomStyles() {
  return (
    <style>{`
      .fzoom__img {
        position: relative; display: block; width: 100%;
        background: var(--surface-1); border-radius: var(--r); overflow: hidden;
      }
      .fzoom__img img {
        width: 100%; height: 100%; display: block;
        object-fit: contain; /* never crop the enlarged face */
        user-select: none; -webkit-user-select: none; -webkit-touch-callout: none;
      }
      .fzoom__initials {
        width: 100%; height: 100%; display: flex; align-items: center; justify-content: center;
        font-family: 'Fraunces', serif; font-weight: 700; font-size: 48px; color: var(--text-600);
      }

      /* Hover preview (mouse only) — never intercepts clicks. */
      .fzoom-preview {
        position: fixed; z-index: 250; pointer-events: none;
        display: flex; flex-direction: column; gap: 0; padding: 6px 6px 0;
        background: var(--surface-0); border: 1px solid var(--border-strong); border-radius: var(--r);
        transform-origin: center;
      }
      .fzoom-preview__name {
        display: block; height: ${PREVIEW_NAME_PX - 6}px; line-height: ${PREVIEW_NAME_PX - 6}px; padding: 0 4px;
        font-family: 'Fraunces', serif; font-weight: 700; font-size: 16px; color: var(--text-900);
        white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
      }

      /* Lightbox (long-press / keyboard) */
      .fzoom-backdrop {
        position: fixed; inset: 0; z-index: 400;
        display: flex; align-items: center; justify-content: center; padding: 16px;
        background: color-mix(in srgb, var(--bg) 75%, transparent); /* --bg at 75% (designSchema Modal) */
        -webkit-tap-highlight-color: transparent;
      }
      .fzoom-panel {
        display: flex; flex-direction: column; gap: 12px; padding: 12px;
        width: min(560px, 100%);
        background: var(--surface-0); border: 1px solid var(--border); border-radius: var(--r);
      }
      .fzoom-panel__head { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
      .fzoom-panel__name {
        flex: 1; min-width: 0; margin: 0 0 0 4px;
        font-family: 'Fraunces', serif; font-weight: 700; font-size: 20px; line-height: 1.2;
        letter-spacing: -0.02em; color: var(--text-900); overflow-wrap: anywhere;
      }
      .fzoom-panel__close {
        flex-shrink: 0; width: 44px; height: 44px;
        display: flex; align-items: center; justify-content: center;
        background: transparent; border: none; border-radius: var(--r);
        color: var(--text-600); cursor: pointer; transition: color 150ms, background 150ms;
      }
      .fzoom-panel__close:hover { color: var(--text-900); background: var(--surface-1); }
      .fzoom-panel__close:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
      .fzoom-panel__img {
        /* Square, as large as fits: header (44) + hint (18) + gaps/padding (~70). */
        width: min(100%, calc(100dvh - 32px - 132px));
        aspect-ratio: 1 / 1; margin: 0 auto;
      }
      .fzoom-panel__hint {
        margin: 0; text-align: center;
        font-family: 'DM Sans', sans-serif; font-size: 12px; font-weight: 500; line-height: 1.5; color: var(--text-600);
      }
      @media (hover: hover) and (pointer: fine) {
        .fzoom-panel__hint::after { content: " · Esc"; }
      }
    `}</style>
  );
}

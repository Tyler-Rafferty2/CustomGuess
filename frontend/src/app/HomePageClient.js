"use client";
import { apiFetch } from '@/lib/api';
import Link from "next/link";

import Navbar from "../components/navbar";
import Footer from "../components/footer";
import DailyCard from "../components/DailyCard";
import DailyAnnouncement from "../components/DailyAnnouncement";
import { AdBanner } from "../components/ads/AdSlot";
import { useContext, useState } from "react";
import { UserContext } from "@/context/UserContext";
import { motion } from "framer-motion";
import { useRouter } from "next/navigation";
import { Plus, Search } from "lucide-react";
import { setGalleryPath } from "@/lib/slug";
import { CATEGORY_PAGES } from "@/lib/gallery";
import CategoryLinks from "@/components/CategoryLinks";

/* ─────────────────────────────────────────────
   Design tokens — v3.0 schema
───────────────────────────────────────────── */
const T = {
  bg: "#F7F3EE",
  surface0: "#FFFFFF",
  surface1: "#F2EDE7",
  surface2: "#E8E0D8",
  accent: "#D9572B",
  accentLight: "#F2C5B4",
  accentDim: "#B84422",
  text900: "#1A1510",
  text600: "#5C5047",
  text400: "#A0937F",
  border: "#DDD5CA",
  borderStrong: "#C4B8A8",
  stateOut: "#C0392B",
  stateLive: "#2A7A56",
};

/* Placeholder character data */
const CHARACTERS = [
  { id: "1", name: "Alice", state: "active", hue: 28 },
  { id: "2", name: "Bernard", state: "eliminated", hue: 195 },
  { id: "3", name: "Clara", state: "active", hue: 340 },
  { id: "4", name: "David", state: "active", hue: 60 },
  { id: "5", name: "Elena", state: "active", hue: 150 },
  { id: "6", name: "Frank", state: "eliminated", hue: 270 },
  { id: "7", name: "Grace", state: "active", hue: 10 },
  { id: "8", name: "Henry", state: "active", hue: 220 },
  { id: "9", name: "Irene", state: "eliminated", hue: 85 },
  { id: "10", name: "James", state: "active", hue: 310 },
  { id: "11", name: "Karen", state: "active", hue: 165 },
  { id: "12", name: "Leo", state: "active", hue: 45 },
];

/* Warm-tinted flat face placeholder */
function FaceSVG({ hue, eliminated }) {
  const faceColor = eliminated ? "#E8E0D8" : `hsl(${hue}, 38%, 82%)`;
  const skinColor = eliminated ? "#DDD5CA" : `hsl(${hue}, 32%, 74%)`;
  const featureCol = eliminated ? "#C4B8A8" : `hsl(${hue}, 20%, 52%)`;
  return (
    <svg viewBox="0 0 48 56" width="100%" height="100%" xmlns="http://www.w3.org/2000/svg">
      <rect width="48" height="56" fill={faceColor} />
      <circle cx="24" cy="22" r="13" fill={skinColor} />
      <ellipse cx="24" cy="45" rx="14" ry="9" fill={skinColor} />
      {!eliminated && (
        <>
          <circle cx="19" cy="20" r="2" fill={featureCol} opacity="0.9" />
          <circle cx="29" cy="20" r="2" fill={featureCol} opacity="0.9" />
          <path d="M19 27 Q24 31 29 27" stroke={featureCol} strokeWidth="1.5" fill="none" strokeLinecap="round" opacity="0.8" />
        </>
      )}
    </svg>
  );
}

function CharacterCard({ char, index }) {
  const isEliminated = char.state === "eliminated";
  return (
    <div
      style={{
        position: "relative",
        background: T.surface0,
        border: `1px solid ${T.border}`,
        borderRadius: "6px",
        overflow: "hidden",
        opacity: isEliminated ? 0.35 : 1,
        filter: isEliminated ? "saturate(0)" : "none",
        aspectRatio: "3 / 4",
        transition: "opacity 250ms",
      }}
    >
      {/* Face area — 78% height */}
      <div style={{ width: "100%", height: "78%" }}>
        <FaceSVG hue={char.hue} eliminated={isEliminated} />
      </div>

      {/* Name strip */}
      <div style={{
        height: "22%",
        display: "flex", alignItems: "center", justifyContent: "center",
        borderTop: `1px solid ${T.border}`,
        background: isEliminated ? T.surface1 : T.surface0,
        padding: "0 4px",
      }}>
        <span style={{
          fontFamily: "'DM Sans', sans-serif",
          fontSize: 9, fontWeight: 600,
          color: isEliminated ? T.text400 : T.text600,
          letterSpacing: "0.08em",
          textTransform: "uppercase",
          textAlign: "center",
          lineHeight: 1.2,
        }}>
          {char.name}
        </span>
      </div>

      {/* Elimination diagonal strike */}
      {isEliminated && (
        <div style={{ position: "absolute", inset: 0, pointerEvents: "none" }}>
          <svg viewBox="0 0 48 56" width="100%" height="100%"
            style={{ position: "absolute", top: 0, left: 0 }}>
            <line x1="4" y1="4" x2="44" y2="52"
              stroke={T.stateOut} strokeWidth="1.5" strokeLinecap="round" opacity="0.5" />
          </svg>
        </div>
      )}
    </div>
  );
}

/* ─────────────────────────────────────────────
   Page
───────────────────────────────────────────── */
export default function HomePageClient({ popularSets = [], faq = [] }) {
  const { user, isLoading } = useContext(UserContext);
  const router = useRouter();
  const [lobbyCode, setLobbyCode] = useState("");
  const [error, setError] = useState(null);
  const [joining, setJoining] = useState(false);

  const joinLobby = async (e) => {
    e.preventDefault();
    setError(null);
    setJoining(true);
    try {
      const res = await apiFetch(`/lobby/join`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ code: lobbyCode }),
      });
      let data;
      try { data = await res.json(); } catch { data = null; }
      if (!res.ok) { setError(data?.error || "Could not find game"); return; }
      router.push(`/lobby/${data.id}`);
    } catch {
      setError("Network error");
    } finally {
      setJoining(false);
    }
  };

  return (
    <div className="home-root" style={{ minHeight: "100vh", background: T.bg, display: "flex", flexDirection: "column" }}>
      <style>{`
*, *::before, *::after { box-sizing: border-box; margin: 0; padding: 0; }

        .primary-btn {
          display: flex; align-items: center; justify-content: center; gap: 10px;
          width: 100%; height: 48px; padding: 0 24px;
          background: ${T.accent}; border: 1px solid ${T.accent};
          border-radius: 6px; color: #FFFFFF;
          font-family: 'DM Sans', sans-serif; font-size: 14px; font-weight: 600;
          letter-spacing: 0.02em;
          cursor: pointer; outline: none;
          transition: background 150ms, border-color 150ms;
        }
        .primary-btn:hover  { background: ${T.accentDim}; border-color: ${T.accentDim}; }
        .primary-btn:active { transform: scale(0.98); }
        .primary-btn:focus-visible { outline: 2px solid ${T.accent}; outline-offset: 2px; }

        .ghost-btn {
          display: flex; align-items: center; justify-content: center; gap: 10px;
          width: 100%; height: 48px; padding: 0 24px;
          background: transparent; border: 1px solid ${T.border};
          border-radius: 6px; color: ${T.text600};
          font-family: 'DM Sans', sans-serif; font-size: 14px; font-weight: 500;
          letter-spacing: 0.02em;
          cursor: pointer; outline: none;
          transition: border-color 150ms, color 150ms, background 150ms;
        }
        .ghost-btn:hover  { border-color: ${T.borderStrong}; color: ${T.text900}; background: ${T.surface1}; }
        .ghost-btn:active { transform: scale(0.98); }
        .ghost-btn:focus-visible { outline: 2px solid ${T.accent}; outline-offset: 2px; }

        .code-input {
          flex: 1; height: 44px; padding: 0 16px;
          background: ${T.surface0}; border: 1px solid ${T.border};
          border-right: none;
          border-radius: 6px 0 0 6px;
          color: ${T.text900}; font-family: 'DM Sans', sans-serif;
          font-size: 16px; font-weight: 600; letter-spacing: 0.25em; text-align: center;
          text-transform: uppercase; outline: none;
          transition: border-color 150ms;
        }
        .code-input::placeholder { color: ${T.text400}; letter-spacing: 0.1em; font-weight: 400; }
        .code-input:focus { border-color: ${T.accent}; }
        .code-input:focus + .code-submit { border-left-color: ${T.accent}; }

        .code-submit {
          height: 44px; padding: 0 20px;
          background: ${T.surface1}; border: 1px solid ${T.border};
          border-radius: 0 6px 6px 0;
          color: ${T.accent}; font-family: 'DM Sans', sans-serif;
          font-size: 13px; font-weight: 600; letter-spacing: 0.04em;
          cursor: pointer; outline: none;
          transition: background 150ms, color 150ms, border-color 150ms;
          white-space: nowrap;
        }
        .code-submit:hover:not(:disabled) { background: ${T.accent}; color: #fff; border-color: ${T.accent}; }
        .code-submit:active:not(:disabled) { transform: scale(0.97); }
        .code-submit:disabled { opacity: 0.38; cursor: not-allowed; }

        @media (max-width: 1024px) {
          .board-col { display: none !important; }
          .content-col { max-width: 520px !important; }
          .home-row { flex-direction: column; align-items: center !important; gap: 32px !important; }
        }

        .home-link-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
        .home-set-link {
          display: flex; text-decoration: none; min-height: 44px;
          background: var(--surface-0); border: 1px solid var(--border); border-radius: var(--r);
          font-family: 'DM Sans', sans-serif; transition: border-color 150ms;
        }
        .home-set-link { flex-direction: column; justify-content: center; gap: 2px; padding: 8px 12px; }
        .home-set-link__name { font-size: 14px; font-weight: 600; color: var(--text-900); }
        .home-set-link__meta { font-size: 12px; color: var(--text-400); font-variant-numeric: tabular-nums; }
        .home-set-link:hover { border-color: var(--border-strong); }
        .home-set-link:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }

        @media (max-width: 640px) {
          .hero-title { font-size: 32px !important; }
          .hero-sub { font-size: 13px !important; }
        }

        @media (max-width: 768px) {
          .home-root { min-height: 100vh; min-height: 100dvh; }
          .home-main { padding: 24px 20px !important; }
          .seo-section { padding: 32px 20px !important; }
          .seo-grid { grid-template-columns: 1fr !important; }
          .home-link-grid { grid-template-columns: 1fr !important; }
        }

        @media (prefers-reduced-motion: reduce) {
          * { animation-duration: 0.01ms !important; transition-duration: 0.01ms !important; }
        }
      `}</style>

      <Navbar />

      <DailyAnnouncement />

      <main className="home-main" style={{
        flex: 1,
        display: "flex", alignItems: "center", justifyContent: "center",
        padding: "48px 24px",
      }}>
        <div className="home-row" style={{
          width: "100%", margin: "0 auto",
          display: "flex", justifyContent: "center", alignItems: "center",
          gap: 48,
        }}>

          {/* RIGHT — Actions */}
          <div
            className="content-col"
            style={{ width: "100%", maxWidth: 440, display: "flex", flexDirection: "column", gap: 28 }}
          >
            {/* Headline */}
            <div>
              <p className="hero-sub" style={{
                fontFamily: "'DM Sans', sans-serif",
                fontSize: 11, fontWeight: 600, letterSpacing: "0.1em",
                textTransform: "uppercase", color: T.accent,
                marginBottom: 10,
              }}>
                Multiplayer · Real-time
              </p>
              <h1 className="hero-title" style={{
                fontFamily: "'Fraunces', serif",
                fontSize: 52, fontWeight: 900, lineHeight: 1.0,
                color: T.text900, letterSpacing: "-0.03em",
              }}>
                Custom Guess
              </h1>
              <p style={{
                fontFamily: "'DM Sans', sans-serif",
                fontSize: 15, fontWeight: 400, lineHeight: 1.6,
                color: T.text600, marginTop: 12,
              }}>
                Make your own Guess Who and play online free with a friend. Ask questions, eliminate suspects, and find their hidden character before they find yours.
              </p>
            </div>

            <DailyCard />

            <div style={{ height: 1, background: T.border }} />

            {/* CTAs */}
            <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
              <motion.button
                className="primary-btn"
                onClick={() => router.push("/create")}
                whileTap={{ scale: 0.98 }}
              >
                <Plus size={16} strokeWidth={2.5} />
                Create Game
              </motion.button>

              <motion.button
                className="ghost-btn"
                onClick={() => router.push("/lobby")}
                whileTap={{ scale: 0.98 }}
              >
                <Search size={15} strokeWidth={1.8} />
                Browse Public Games
              </motion.button>
            </div>

            {/* Join with code */}
            <div>
              <p style={{
                fontFamily: "'DM Sans', sans-serif",
                fontSize: 11, fontWeight: 600, letterSpacing: "0.08em",
                textTransform: "uppercase", color: T.text400, marginBottom: 8,
              }}>
                Join with code
              </p>
              <form onSubmit={joinLobby} style={{ display: "flex" }}>
                <input
                  className="code-input"
                  type="text"
                  value={lobbyCode}
                  onChange={(e) => setLobbyCode(e.target.value.toUpperCase())}
                  placeholder="XXXX"
                  maxLength={4}
                  aria-label="Lobby code"
                />
                <button
                  type="submit"
                  className="code-submit"
                  disabled={joining || lobbyCode.length < 4}
                  aria-label="Join lobby"
                >
                  {joining ? "…" : "Join →"}
                </button>
              </form>
              {error && (
                <motion.p
                  initial={{ opacity: 0, y: -4 }}
                  animate={{ opacity: 1, y: 0 }}
                  style={{
                    fontFamily: "'DM Sans', sans-serif",
                    fontSize: 12, color: T.stateOut, marginTop: 8,
                  }}
                >
                  {error}
                </motion.p>
              )}
            </div>

            <div style={{ height: 1, background: T.border }} />

          </div>

        </div>
      </main>
      <div style={{ padding: "0 24px" }}>
        <AdBanner />
      </div>
      {/* SEO content — real, crawlable content describing the game */}
      <section className="seo-section" style={{
        background: T.surface1,
        borderTop: `1px solid ${T.border}`,
        padding: "48px 24px",
      }}>
        <div style={{ maxWidth: 720, margin: "0 auto" }}>
          <h2 style={{
            fontFamily: "'Fraunces', serif",
            fontSize: 26, fontWeight: 900, color: T.text900,
            letterSpacing: "-0.02em", marginBottom: 12,
          }}>
            How to Play Custom Guess Who Online
          </h2>
          <p style={{
            fontFamily: "'DM Sans', sans-serif",
            fontSize: 15, lineHeight: 1.7, color: T.text600, marginBottom: 28,
          }}>
            CustomGuess is a free online version of custom Guess Who that lets you play with your own photos and characters. Create a game, pick a secret character, and challenge a friend to find yours using only yes/no questions, just like the classic board game, but fully customizable.
          </p>

          <div className="seo-grid" style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 24 }}>
            <div>
              <h3 style={{
                fontFamily: "'DM Sans', sans-serif",
                fontSize: 13, fontWeight: 700, letterSpacing: "0.06em",
                textTransform: "uppercase", color: T.accent, marginBottom: 8,
              }}>
                Create Your Own Characters
              </h3>
              <p style={{
                fontFamily: "'DM Sans', sans-serif",
                fontSize: 14, lineHeight: 1.65, color: T.text600,
              }}>
                Upload any photos to build a fully custom Guess Who character set. Share the set with anyone to start a game instantly.
              </p>
            </div>
            <div>
              <h3 style={{
                fontFamily: "'DM Sans', sans-serif",
                fontSize: 13, fontWeight: 700, letterSpacing: "0.06em",
                textTransform: "uppercase", color: T.accent, marginBottom: 8,
              }}>
                Play for Free, No Download
              </h3>
              <p style={{
                fontFamily: "'DM Sans', sans-serif",
                fontSize: 14, lineHeight: 1.65, color: T.text600,
              }}>
                No app, no account required. Play custom Guess Who directly in your browser with real-time multiplayer. One player creates the game, shares a code, and both players are live in seconds.
              </p>
            </div>
          </div>

          {faq.length > 0 && (
            <div style={{ marginTop: 40 }}>
              <h2 style={{
                fontFamily: "'Fraunces', serif",
                fontSize: 20, fontWeight: 700, color: T.text900,
                letterSpacing: "-0.02em", marginBottom: 16,
              }}>
                Frequently Asked Questions
              </h2>
              <dl style={{ margin: 0, display: "grid", gap: 20 }}>
                {faq.map(({ q, a }) => (
                  <div key={q}>
                    <dt>
                      <h3 style={{
                        fontFamily: "'DM Sans', sans-serif",
                        fontSize: 16, fontWeight: 600, lineHeight: 1.4,
                        color: T.text900, marginBottom: 4,
                      }}>
                        {q}
                      </h3>
                    </dt>
                    <dd style={{
                      margin: 0,
                      fontFamily: "'DM Sans', sans-serif",
                      fontSize: 14, lineHeight: 1.65, color: T.text600,
                    }}>
                      {a}
                    </dd>
                  </div>
                ))}
              </dl>
            </div>
          )}

          {popularSets.length > 0 && (
            <div style={{ marginTop: 32 }}>
              <h3 style={{
                fontFamily: "'DM Sans', sans-serif",
                fontSize: 13, fontWeight: 700, letterSpacing: "0.06em",
                textTransform: "uppercase", color: T.accent, marginBottom: 12,
              }}>
                Popular Character Sets
              </h3>
              <ul className="home-link-grid" style={{ listStyle: "none", padding: 0, margin: 0 }}>
                {popularSets.map((set) => (
                  <li key={set.id}>
                    <Link href={setGalleryPath(set.id, set.name)} className="home-set-link">
                      <span className="home-set-link__name">{set.name}</span>
                      <span className="home-set-link__meta">{set.characterCount} characters · {set.playCount} plays</span>
                    </Link>
                  </li>
                ))}
              </ul>
            </div>
          )}

          <div style={{ marginTop: 28 }}>
            <h3 style={{
              fontFamily: "'DM Sans', sans-serif",
              fontSize: 13, fontWeight: 700, letterSpacing: "0.06em",
              textTransform: "uppercase", color: T.accent, marginBottom: 12,
            }}>
              Browse by Category
            </h3>
            <CategoryLinks categories={CATEGORY_PAGES} label="Browse by category" />
          </div>

          <div style={{ display: "flex", flexWrap: "wrap", gap: 20, marginTop: 28 }}>
            <Link href="/how-to-play" style={{
              fontFamily: "'DM Sans', sans-serif",
              fontSize: 14, fontWeight: 600, color: T.accent,
              textDecoration: "none",
            }}>
              Read the full rules and strategy tips →
            </Link>
            <Link href="/gallery" style={{
              fontFamily: "'DM Sans', sans-serif",
              fontSize: 14, fontWeight: 600, color: T.accent,
              textDecoration: "none",
            }}>
              Browse community character sets →
            </Link>
          </div>
        </div>
      </section>

      <Footer />
    </div>
  );
}
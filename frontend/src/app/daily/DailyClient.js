"use client";
import { useContext, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { UserContext } from "@/context/UserContext";
import { askDaily, fetchDaily, guessDaily, loadFlips, recordLocalResult, saveFlips } from "@/lib/daily";
import { userProfilePath } from "@/lib/slug";
import DailyBoard from "@/components/daily/DailyBoard";
import QuestionPanel from "@/components/daily/QuestionPanel";
import GuessBar from "@/components/daily/GuessBar";
import DailyResultModal from "@/components/daily/DailyResultModal";
import DailyPageStyles from "@/components/daily/DailyPageStyles";

const DEFAULT_MAX = 8;
const REVEAL_DELAY_MS = 700; // let the board settle (600ms flip) before the modal opens

const isFinished = (status) => status === "won" || status === "lost";

function formatPuzzleDate(date) {
  if (!date) return "";
  const d = new Date(`${date}T00:00:00Z`);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric", timeZone: "UTC" });
}

export default function DailyClient() {
  const { user, isLoading } = useContext(UserContext);
  const isGuest = !user || !!user.isGuest;

  const [phase, setPhase] = useState("loading"); // loading | ready | unavailable | error
  const [loadError, setLoadError] = useState("");
  const [reloadKey, setReloadKey] = useState(0);

  const [puzzle, setPuzzle] = useState(null);
  const [flips, setFlips] = useState(() => new Set());

  const [asking, setAsking] = useState(false);
  const [askError, setAskError] = useState("");
  const [askNotice, setAskNotice] = useState("");

  const [guessMode, setGuessMode] = useState(false);
  const [selectedId, setSelectedId] = useState(null);
  const [guessing, setGuessing] = useState(false);
  const [guessError, setGuessError] = useState("");

  const [resultOpen, setResultOpen] = useState(false);
  const revealTimer = useRef(null);

  useEffect(() => {
    const timer = revealTimer;
    return () => clearTimeout(timer.current);
  }, []);

  // Applies a finished state: guests get today's result in local history
  // (idempotent, so a refresh after finishing keeps streaks right).
  const recordIfFinished = (state) => {
    if (isGuest && state && isFinished(state.status)) {
      recordLocalResult(state.number, state.status, state.score);
    }
  };

  // Initial load — waits for the session so the cookie exists.
  useEffect(() => {
    if (isLoading) return;
    let cancelled = false;
    setPhase("loading");
    fetchDaily().then((res) => {
      if (cancelled) return;
      if (res.ok && res.data && Array.isArray(res.data.board)) {
        const state = res.data;
        setPuzzle(state);
        setFlips(loadFlips(state.number));
        recordIfFinished(state);
        setResultOpen(isFinished(state.status));
        setPhase("ready");
      } else if (res.status === 503) {
        setLoadError(res.data?.error || "Today's puzzle isn't ready yet.");
        setPhase("unavailable");
      } else {
        setLoadError(res.data?.error || "Couldn't load today's puzzle.");
        setPhase("error");
      }
    });
    return () => { cancelled = true; };
    // recordIfFinished only depends on isGuest, which is listed.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isLoading, user?.id, isGuest, reloadKey]);

  // Moves the page into the finished state and opens the results.
  const finish = (state) => {
    setPuzzle(state);
    recordIfFinished(state);
    setGuessMode(false);
    setSelectedId(null);
    clearTimeout(revealTimer.current);
    revealTimer.current = setTimeout(() => setResultOpen(true), REVEAL_DELAY_MS);
  };

  // Re-syncs with the server after a conflict (e.g. finished in another tab).
  const resync = async () => {
    const res = await fetchDaily();
    if (!res.ok || !res.data) return;
    if (isFinished(res.data.status)) finish(res.data);
    else setPuzzle(res.data);
  };

  const handleAsk = async (question) => {
    if (asking) return false;
    setAsking(true);
    setAskError("");
    setAskNotice("");
    try {
      const res = await askDaily(question);
      if (res.ok && res.data?.state) {
        setPuzzle(res.data.state);
        if (!res.data.counted && res.data.message) setAskNotice(res.data.message);
        return true;
      }
      setAskError(res.data?.error || "Something went wrong. Please try again.");
      if (res.status === 409) resync();
      return false;
    } finally {
      setAsking(false);
    }
  };

  const handleConfirmGuess = async () => {
    if (!selectedId || guessing) return;
    setGuessing(true);
    setGuessError("");
    try {
      const res = await guessDaily(selectedId);
      if (res.ok && res.data) {
        finish(res.data);
        return;
      }
      setGuessError(res.data?.error || "Couldn't submit your guess. Please try again.");
      if (res.status === 409) resync();
    } finally {
      setGuessing(false);
    }
  };

  const toggleFlip = (id) => {
    if (!puzzle) return;
    const next = new Set(flips);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    setFlips(next);
    saveFlips(puzzle.number, next);
  };

  const cancelGuess = () => {
    setGuessMode(false);
    setSelectedId(null);
    setGuessError("");
  };

  const max = puzzle?.max || DEFAULT_MAX;
  const used = puzzle?.used || 0;
  const finished = !!puzzle && isFinished(puzzle.status);
  const forcedGuess = !!puzzle && !finished && used >= max;
  const inGuessMode = !finished && (guessMode || forcedGuess);
  const selectedChar = inGuessMode && puzzle ? puzzle.board.find((c) => c.id === selectedId) || null : null;

  return (
    <main className="daily">
      <DailyPageStyles />

      {phase === "loading" && (
        <div className="daily__loading" role="status">
          <span className="daily-spinner" aria-hidden="true" />
          Loading today&apos;s puzzle…
        </div>
      )}

      {phase === "unavailable" && (
        <div className="daily__state">
          <h1>{loadError}</h1>
          <p>A fresh board drops every day at midnight Eastern. Check back in a little while, or play a game with a friend in the meantime.</p>
          <div className="daily__state-actions">
            <Link href="/" className="daily-btn daily-btn--primary">Play with a friend</Link>
            <Link href="/gallery" className="daily-btn daily-btn--ghost">Browse sets</Link>
          </div>
        </div>
      )}

      {phase === "error" && (
        <div className="daily__state">
          <h1>Couldn&apos;t load the daily puzzle</h1>
          <p>{loadError}</p>
          <div className="daily__state-actions">
            <button type="button" className="daily-btn daily-btn--primary" onClick={() => setReloadKey((k) => k + 1)}>
              Try again
            </button>
          </div>
        </div>
      )}

      {phase === "ready" && puzzle && (
        <>
          <header className="daily__header">
            <div>
              <p className="daily__eyebrow">Daily puzzle{puzzle.date ? ` · ${formatPuzzleDate(puzzle.date)}` : ""}</p>
              <h1 className="daily__title">Daily #{puzzle.number}</h1>
              <p className="daily__sub">
                {puzzle.setName}
                {puzzle.creatorName && (
                  <>
                    {" · by "}
                    {puzzle.creatorUserId ? (
                      <Link href={userProfilePath(puzzle.creatorUserId, puzzle.creatorName)}>@{puzzle.creatorName}</Link>
                    ) : (
                      <>@{puzzle.creatorName}</>
                    )}
                  </>
                )}
              </p>
            </div>
            <div className="daily__counter">
              <span className="sr-only" aria-live="polite">{`${used} of ${max} questions used`}</span>
              <span className="daily__counter-value" aria-hidden="true">{used}/{max}</span>
              <span className="daily__counter-label" aria-hidden="true">questions used</span>
            </div>
          </header>

          <div className="daily__layout">
            <div className="daily__panel">
              <QuestionPanel
                questions={puzzle.questions || []}
                used={used}
                max={max}
                finished={finished}
                asking={asking}
                error={askError}
                notice={askNotice}
                onAsk={handleAsk}
                guessMode={inGuessMode}
                forcedGuess={forcedGuess}
                onEnterGuess={() => { setGuessMode(true); setGuessError(""); }}
                onSeeResults={() => setResultOpen(true)}
              />
            </div>

            <section className={`daily__board${inGuessMode ? " daily__board--guess" : ""}`} aria-label="Today's board">
              <DailyBoard
                board={puzzle.board}
                flips={flips}
                onToggleFlip={toggleFlip}
                guessMode={inGuessMode}
                selectedId={selectedId}
                onSelect={(id) => setSelectedId((prev) => (prev === id ? null : id))}
                finished={finished}
                hiddenId={puzzle.hidden?.id}
                guessId={puzzle.guessCharacterId}
              />
              {inGuessMode && (
                <GuessBar
                  forced={forcedGuess}
                  selected={selectedChar}
                  guessing={guessing}
                  error={guessError}
                  onConfirm={handleConfirmGuess}
                  onCancel={cancelGuess}
                />
              )}
            </section>
          </div>

          <DailyResultModal
            open={resultOpen && finished}
            onClose={() => setResultOpen(false)}
            puzzle={puzzle}
            isGuest={isGuest}
          />
        </>
      )}
    </main>
  );
}

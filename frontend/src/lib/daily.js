import { apiFetch } from '@/lib/api';

const HISTORY_KEY = 'daily-history-v1';
const FLIPS_PREFIX = 'daily-flips-';

// Questions per daily puzzle. The server's `max` is authoritative; this is the
// fallback when a response doesn't carry it. Keep in sync with the backend's
// DailyMaxQuestions.
export const DAILY_MAX_QUESTIONS = 6;

// Returns the question limit from a puzzle/state object, falling back to 6.
export function dailyMax(source) {
    const n = Number(source?.max);
    return Number.isInteger(n) && n > 0 ? n : DAILY_MAX_QUESTIONS;
}

// Distribution keys "1".."max" plus "X", in display order.
export function distributionKeys(max = DAILY_MAX_QUESTIONS) {
    const keys = [];
    for (let i = 1; i <= max; i++) keys.push(String(i));
    keys.push('X');
    return keys;
}

// ---------------------------------------------------------------------------
// API
// ---------------------------------------------------------------------------

// Performs a request and normalizes the result to {ok, status, data}.
// Daily handlers return JSON errors, but auth middleware 401s are plain text,
// so the body is parsed defensively. On failure, data.error is always a string.
async function request(path, options) {
    let res;
    try {
        res = await apiFetch(path, options);
    } catch {
        return { ok: false, status: 0, data: { error: 'Network error. Please try again.' } };
    }

    let text = '';
    try {
        text = await res.text();
    } catch {
        text = '';
    }

    let data = null;
    if (text) {
        try {
            data = JSON.parse(text);
        } catch {
            data = null;
        }
    }

    if (!res.ok) {
        const message =
            data && typeof data.error === 'string' && data.error
                ? data.error
                : text.trim() || `Request failed (${res.status})`;
        return { ok: false, status: res.status, data: { ...(data && typeof data === 'object' ? data : {}), error: message } };
    }

    return { ok: true, status: res.status, data };
}

function postJSON(path, body) {
    return request(path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
    });
}

export function fetchDaily() {
    return request('/daily');
}

// puzzleId is the puzzle on screen; the server answers 409 if it is no
// longer today's (rollover or replaced) without recording anything.
export function askDaily(question, puzzleId) {
    return postJSON('/daily/question', { question, puzzleId });
}

export function guessDaily(characterId, puzzleId) {
    return postJSON('/daily/guess', { characterId, puzzleId });
}

export function fetchDailyStats() {
    return request('/daily/stats');
}

// ---------------------------------------------------------------------------
// Share text
// ---------------------------------------------------------------------------

const VERDICT_EMOJI = { yes: '🟩', no: '🟥', unclear: '⬜' };

export function buildShareText({ number, questions, status, score, origin, max = DAILY_MAX_QUESTIONS }) {
    const won = status === 'won';
    const scoreLabel = won ? score : 'X';
    const squares = (questions || [])
        .filter((q) => q && q.counted && VERDICT_EMOJI[q.verdict])
        .map((q) => VERDICT_EMOJI[q.verdict])
        .join('');
    const result = won ? '✅' : '❌';
    const base = (origin || '').replace(/\/+$/, '');
    return [
        `CustomGuess Daily #${number} — ${scoreLabel}/${max}`,
        `${squares} ${result}`.trim(),
        `${base}/daily`,
    ].join('\n');
}

// ---------------------------------------------------------------------------
// Guest stats (localStorage)
// ---------------------------------------------------------------------------

function readHistory() {
    try {
        const raw = localStorage.getItem(HISTORY_KEY);
        if (!raw) return {};
        const parsed = JSON.parse(raw);
        return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : {};
    } catch {
        return {};
    }
}

function writeHistory(history) {
    try {
        localStorage.setItem(HISTORY_KEY, JSON.stringify(history));
    } catch {
        // Private mode or storage full: stats just won't persist.
    }
}

// History keys are "<number>:<puzzleId>", so a puzzle replaced mid-day can be
// played and recorded again. Older entries are keyed by number only.
function historyKey(number, puzzleId) {
    return puzzleId ? `${number}:${puzzleId}` : String(number);
}

// Idempotent per puzzle (number + id): the first recorded result wins.
export function recordLocalResult(number, status, score, puzzleId) {
    if (status !== 'won' && status !== 'lost') return;
    const history = readHistory();
    const key = historyKey(number, puzzleId);
    if (history[key]) return;
    history[key] = { number: Number(number), puzzleId: puzzleId || null, status, score: status === 'won' ? score : 0, at: Date.now() };
    writeHistory(history);
}

// Collapses history to one entry per puzzle number: the latest recorded
// result wins (legacy number-only entries count as oldest).
function historyByNumber() {
    const byNumber = {};
    for (const [key, entry] of Object.entries(readHistory())) {
        if (!entry || typeof entry !== 'object') continue;
        const n = Number(entry.number ?? key.split(':')[0]);
        if (!Number.isFinite(n)) continue;
        const at = Number(entry.at) || 0;
        const prev = byNumber[n];
        if (!prev || at >= (Number(prev.at) || 0)) byNumber[n] = entry;
    }
    return byNumber;
}

/**
 * Guest stats from localStorage, same shape as DailyStatsView.
 * Task 11 must pass todayNumber (the current puzzle number) so a missed day
 * resets the current streak; without it the streak ends at the latest result.
 */
export function localStats(todayNumber, max = DAILY_MAX_QUESTIONS) {
    const history = historyByNumber();
    const distribution = {};
    for (const k of distributionKeys(max)) distribution[k] = 0;
    const numbers = Object.keys(history)
        .map(Number)
        .filter((n) => Number.isFinite(n))
        .sort((a, b) => a - b);

    let wins = 0;
    let maxStreak = 0;
    let run = 0;
    let prev = null;

    for (const n of numbers) {
        const entry = history[n];
        const won = entry.status === 'won';
        if (won) {
            wins++;
            // Clamp like the server: 0 buckets with 1, and anything above the
            // limit (e.g. results saved under an older, larger limit) with max.
            const score = Math.min(Math.max(Number(entry.score) || 1, 1), max);
            distribution[String(score)]++;
        } else {
            distribution.X++;
        }

        if (won) {
            run = prev !== null && n === prev + 1 && run > 0 ? run + 1 : 1;
            if (run > maxStreak) maxStreak = run;
        } else {
            run = 0;
        }
        prev = n;
    }

    let currentStreak = run;
    if (todayNumber !== undefined && todayNumber !== null) {
        // Streak ends at today if today is recorded, otherwise at yesterday.
        let n = history[todayNumber] ? Number(todayNumber) : Number(todayNumber) - 1;
        currentStreak = 0;
        while (history[n] && history[n].status === 'won') {
            currentStreak++;
            n--;
        }
    }

    return {
        played: numbers.length,
        wins,
        currentStreak,
        maxStreak,
        distribution,
    };
}

// ---------------------------------------------------------------------------
// Flip state (localStorage)
// ---------------------------------------------------------------------------

// Keyed by puzzle id, so flips from a replaced board don't carry over.
export function loadFlips(puzzleId) {
    if (!puzzleId) return new Set();
    try {
        const raw = localStorage.getItem(`${FLIPS_PREFIX}${puzzleId}`);
        if (!raw) return new Set();
        const parsed = JSON.parse(raw);
        return new Set(Array.isArray(parsed) ? parsed : []);
    } catch {
        return new Set();
    }
}

export function saveFlips(puzzleId, set) {
    if (!puzzleId) return;
    try {
        localStorage.setItem(`${FLIPS_PREFIX}${puzzleId}`, JSON.stringify([...set]));
    } catch {
        // Ignore storage failures.
    }
}

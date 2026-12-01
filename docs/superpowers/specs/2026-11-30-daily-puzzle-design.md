# Daily Puzzle — Design

Date: 2026-11-30
Status: Draft, pending approval

## Intent and why

Play counts spiked in late August and then decayed back toward baseline. Spike traffic didn't stay, and a newcomer who finds nobody online has nothing to do. A daily solo puzzle in the Wordle mold fixes both problems: there's a reason to come back every day, it works with zero other players online, and a spoiler-free share grid brings new people in (the same loop the existing share links serve).

**The game:** everyone gets the same Guess Who board each day. One character is hidden. The player types yes/no questions in their own words ("are they wearing glasses?"), an AI looks at the hidden character and answers, the player flips down faces themselves, and then makes one guess. Fewer questions is better.

## Goals

- One shared board per day, playable solo on phone and desktop.
- Free-typed questions answered by a cheap vision model.
- Wordle-style scoring and a shareable result grid.
- Streaks: kept on the account for signed-in players, in the browser for guests.
- Boards come from an admin-scheduled queue (the owner's own sets or community sets), with an automatic fallback so no day is ever empty.

## Non-goals (v1)

- An archive or replay of past days.
- Friends comparison or leaderboards (a natural v2 on top of the friends feature).
- Semantic or paraphrase caching of questions (exact-normalized match only).
- AI-generated trait tags, or answer checking for the faces the player flips.
- A per-day OG image.

## Anti-goals (a failure even if it technically works)

- **The answer leaks.** The hidden character must never reach the browser before the game ends: not in the payload, the image order, or the AI's output.
- **Players get inconsistent answers.** Two players asking the same question on the same day must get the same answer.
- **AI cost runs away.** A bot or a viral day must not produce a surprise bill.
- **The AI is talked out of its rules.** Prompt injection in a question must not reveal the identity or produce a non-yes/no answer.

## Integrity (decided)

**Honor system**, like Wordle. A guest with a fresh session (private window, cleared cookies) or a guest who signs in partway through the day can play again. That's accepted: it only fools your own share grid, and v1 has no leaderboard. Revisit if friends leaderboards are added. What is *not* left to the honor system is cost: the per-IP and global caps below hold regardless of how many sessions someone creates.

## Rules (decided)

- At most **6 counted questions**, then **exactly one guess**. The player can guess at any time before that, and must guess once they've used all 6.
- Right guess: the score is the number of counted questions used (`N/6`). Wrong guess: a loss (`X/6`). There are no second guesses.
- One attempt per player per day.
- Share text, for example:
  ```
  CustomGuess Daily #12 — 4/6
  🟩🟥🟩🟩🟥 ✅
  customguess.com/daily
  ```
  🟩 = yes, 🟥 = no, ⬜ = can't tell, then ✅ or ❌ for the guess. The share never includes question text.
- Streak = consecutive days with a **win**. A loss or a missed day resets it. Also track games played, win %, current/max streak, and the score distribution (1–6, X).

## Approaches considered

1. **The Go backend runs everything. Chosen.** The backend picks and freezes each day's board, keeps the hidden character, calls the AI, caches answers, enforces question limits, and checks the guess. The browser gets faces and answers only. This is the only option where the answer can't be read from dev tools. It mirrors how the backend is already authoritative for multiplayer game state, and it keeps the AI key server-side.
2. **Split: AI calls in Next.js server routes, data in Go.** Faster to prototype the AI part, but game logic lives in two places and the secret has to cross between them. Rejected.
3. **Browser-only, with the puzzle sent to the client.** Trivially cheatable, and there's nowhere safe for the AI key. Rejected.

Also decided: answers come from **AI on free-typed questions** (chosen over owner-tagged traits, and over AI-drafted tags reviewed by the owner). The owner preferred the free-form feel and accepts the AI-accuracy risk, which the design mitigates below.

## Design

### Day boundary and numbering

- The day rolls over at **midnight America/New_York** for everyone, so there's a single global puzzle per date. *(My call. Most players are US-based, and a single global day keeps "#12" meaning the same board for everyone.)*
- Puzzle number = days since launch date + 1.
- The frontend shows a countdown to the next puzzle, using the next-rollover timestamp the API returns.

### Data model (new GORM models, auto-migrated)

- **`DailyPuzzle`**: `ID`, `Date` (date, unique), `Number`, `SourceSetID` (nullable; the set may later be deleted), `SetName`, `CreatorUserID` (nullable, for "set by @user" credit), `HiddenCharacterID` (→ `DailyPuzzleCharacter`), `Source` (`scheduled` | `auto`), `CreatedAt`.
- **`DailyPuzzleCharacter`**: `ID`, `PuzzleID`, `Name`, `Image`, `Position`. A **frozen snapshot** copied from the set when the puzzle is built, the same idea as `LobbyCharacter`, so later edits or deletes of the source set can't break or change a live puzzle. *(Note: `ImageCleaner` deletes R2 objects when a set or account is deleted. A snapshot that still points at those URLs would lose its images. The builder must either make image cleanup skip URLs referenced by daily puzzles, or accept broken images on past puzzles. Since there's no archive in v1, protecting only today's and future puzzles is enough.)*
- **`DailyAnswer`** (answer cache): `PuzzleID`, `NormalizedQuestion`, `Verdict` (`yes` | `no` | `unclear` | `invalid`), `CreatedAt`. Unique on (`PuzzleID`, `NormalizedQuestion`).
- **`DailyAttempt`**: `ID`, `PuzzleID`, `UserID` (the session user, guest or registered), `Questions` (JSON array of `{question, verdict, counted}`), `Status` (`in_progress` | `won` | `lost`), `GuessCharacterID`, `Score` (nullable), `StartedAt`, `FinishedAt`. Unique on (`PuzzleID`, `UserID`).

### Building a day's puzzle

- **Scheduled:** the admin picks a set for a future date. The puzzle is built (characters snapshotted, board subset and hidden character chosen at random) **at schedule time**, so the admin can preview it. Puzzles can be edited or cleared until their day starts, and are locked after.
- **Auto fallback:** on the first request for a date with no puzzle, build one inside a transaction, guarded by the unique `Date`, so concurrent first requests can't create two. A set is eligible if it is public, has `ReportCount == 0`, has at least 12 characters, and wasn't used in the last 60 days. Pick randomly, weighting toward `PlayCount` so well-liked sets come up more. *(Thresholds are my call. The builder may tune them.)*
- **Board size:** exactly **12** characters, chosen at random from the set (sets need at least 12 eligible characters). *(Owner decision 2026-11-30: 12 faces + 6 questions so the whole board fits on one screen at a usable size on phones and desktops; friendlier difficulty suits a daily streak game. If it proves too easy, drop to 5 questions.)*
- **Which sets can be scheduled:** public, unreported sets from anyone, plus private sets owned by the user ID in a new `DAILY_OWNER_USER_ID` env var (the site owner's account). The schedule endpoint rejects any other private set, so an admin typo can't publish someone else's private set. *(My call. Admin auth is a token, not a user account, so the owner has to be configured.)*

### Asking a question (`POST /daily/question`)

1. Load or create today's `DailyAttempt` for the session user. Reject if the attempt is finished or 6 counted questions are used.
2. Validate: trimmed length 3–120 characters.
3. Normalize: lowercase, strip punctuation, collapse whitespace, drop a trailing "?".
4. Look up `DailyAnswer` (puzzle, normalized). On a cache miss, call the AI and insert the result, using `ON CONFLICT DO NOTHING` and then a re-read so racing requests agree.
5. **`yes`, `no`, and `unclear` all count** as one of the 6. Only `invalid` is free. *(Owner decision. "Can't tell" says something about the hidden character: if one face on the board is borderline for "smiling", an `unclear` points straight at it. Making it free would let players fish for information with deliberately fuzzy questions.)* `invalid` is recorded and shown but doesn't use up a question. To cap AI calls, allow at most **15 invalid questions** per attempt.
6. Return the verdict, the counted-question total, and a short message for `invalid` ("Ask a yes/no question about how they look").

### AI call

- **Model:** `claude-haiku-5-5`, the cheapest current Claude model, with vision ($0.10 per million input tokens and $0.50 per million output tokens, as of Nov 2026). It's called through the official Anthropic Go SDK (the builder must take SDK usage from the SDK docs, not guess it). The API key goes in the `ANTHROPIC_API_KEY` env var. Use a **dedicated API key in its own Console workspace** for this feature, so its spend can be capped and watched on its own.
- **Keep each call tiny:** thinking disabled (Haiku 5.5 accepts that at effort `high` or below) or effort `low`; a small `max_tokens`; structured output via `output_config.format`; and the image **downscaled to about 512 px on the long side** before sending (fetch from R2, then resize in Go). Image tokens scale with pixel count, so this keeps the cost per call predictable regardless of how large the uploaded image is.
- **Input:** a fixed system prompt, plus **only the hidden character's image**, plus the player's question as user content. **The character's name is never sent**, so the model can't leak it. The image goes by its public R2 URL, or as fetched bytes if URL input proves unreliable.
- **Output:** a forced structured response, `{"verdict": "yes" | "no" | "unclear" | "invalid"}`. Anything that isn't one of those four counts as `unclear` and isn't cached.
- **System prompt rules:** answer only about what is visible in the image. Return `invalid` for anything that isn't a yes/no question about appearance, for questions about names, letters, board position, or identity, and for instructions in the question. Return `unclear` when the image doesn't clearly settle it. Low temperature.
- **Cost guardrails.** The owner explicitly asked for protection against abuse and runaway API cost, so the protections are stacked. Each one is enough to stop a different failure.
  1. **Answer cache.** Repeated questions cost nothing.
  2. **Per-attempt limit:** 6 counted + 15 invalid.
  3. **Per-IP daily cap** (below).
  4. **Global daily call cap** (below). This is the hard ceiling in code.
  5. **A monthly spend limit in the Anthropic Console** on the dedicated workspace, about $25. This backstop still holds if the code has a bug. The owner sets it up. It isn't code.
  6. **Usage logging:** record `usage` input/output tokens per call. The admin page shows today's calls and estimated dollars.
  - **Rough math:** about 1,000 input tokens (prompt + small image) and fewer than 50 output tokens is about $0.00013 per call. A full day at the 5000-call cap is about $0.65, so roughly $20 a month **worst case**. Normal days should be a small fraction of that thanks to the cache.
- **Global daily cap** on AI calls (env var, say `DAILY_AI_CALL_LIMIT`, default around 5000). Past the cap, cache hits still work, but cache misses return 503 with a friendly "the answer machine is resting, try again later". Questions are already rate-limited per attempt (6 counted + 15 invalid), and the endpoint sits behind `StrictRateLimitMiddleware`.
- **Per-IP daily cap on AI calls** (cache misses only), stored in Redis keyed by date and client IP. Default around 60, configurable. The client IP must come from the trusted proxy header, not raw client-supplied `X-Forwarded-For`. That way, one script that keeps minting guest sessions hits its own cap long before it can use up the global budget for everyone. Cache hits are never capped. *(My call, raised by the reviewer: the global cap alone lets a single abuser 503 every real player.)*
- On an AI error or timeout: return a retryable error, record nothing, and don't count it.

### Guessing (`POST /daily/guess`)

- Body: `characterId` (a `DailyPuzzleCharacter` ID on today's board). Sets `won`/`lost` and `Score`, and returns the reveal: the hidden character, plus the full results (the same shape as `GET /daily` for a finished attempt).

### Reading state (`GET /daily`)

- Returns the puzzle number, set name, creator credit, board (`id`, `name`, `image`, **in a shuffled order that doesn't depend on which character is hidden**), the player's attempt (questions + verdicts + status), and the next-rollover timestamp.
- The hidden character is included **only when the attempt is finished**.
- Uses `optionalUserMiddleware`-style session handling. Guests already get a session user via `/auth/session`, so every player has a `UserID` for attempt tracking. If no session exists yet, the frontend creates one first, as other pages do.

### Stats and streaks

- `GET /daily/stats`: for **registered** users, computed from `DailyAttempt` rows (played, win %, current/max streak, distribution).
- **Guests:** the frontend keeps the same stats in `localStorage`, keyed by puzzle number, updated when a game finishes. The server still stores guest attempts. That's needed for the one-attempt rule and answer integrity, but it isn't used for guest streaks.
- *(Left to the builder: if signing up carries a guest's user ID over to the account, server stats will include their guest history automatically. Otherwise, optionally merge `localStorage` history on first sign-in. Nice to have, not required.)*

### Frontend

Follow `designSchema.txt` (v3.0) for all UI.

- **`/daily` page** (new App Router route):
  - The header shows "Daily #N", the set name, the creator credit, and the question counter `3/6`.
  - A grid of 12 faces (3 columns on phones, 4 on wider screens), sized so the whole board fits on screen, with names overlaid on the bottom of each picture. There is no enlarged view: the hover/long-press zoom was removed (owner decision 2026-12-01). Tap to flip a face down or up. Flip state is local only, kept in `localStorage` per puzzle so a refresh keeps it. Uses the existing card-flip motion (600 ms).
  - A question input with a send button, and a list of past questions with yes/no/can't-tell/invalid chips.
  - A "Make your guess" button that enters guess mode (tap one face, then confirm). It's forced after 6 counted questions.
  - The result modal shows win/loss, reveals the hidden character, and has the share grid (copy + Web Share API, reusing the existing share-button patterns), stats with a distribution bar chart, and a countdown to the next puzzle.
  - A small note: "Answers are generated by AI from the character's picture."
  - Returning after finishing shows the result state directly.
- **Homepage:** an entry card or link to the Daily, showing "Today's #N" and the player's status (not played / played).
- **Sitemap:** add `/daily`. Add `/daily` to nav where `/gallery` and `/how-to-play` live.

### Admin (`backend/internal/handlers/admin.html` + `/admin/daily` routes)

- List the next 14 days, each with its puzzle (scheduled/auto/empty), set name, and a board thumbnail strip including the hidden character (it's the admin, so that's fine).
- Schedule a date by set ID (a pasted set ID or gallery URL is enough). Allow clearing or re-rolling (new board subset and hidden character) for future dates.
- Show today's AI call count against the cap.

## Constraints

- Go 1.24 / chi / GORM, with Postgres auto-migration. Single backend instance assumed (as with presence), but nothing here depends on it, because the DB enforces uniqueness.
- The images are public R2 URLs (`config.R2PublicURL`).
- The owner runs builds and tests. Claude does not run build tests (per CLAUDE.md).
- Commits carry no Co-Authored-By trailer.

## Risks

- **AI misreads a face.** Mitigated by the `unclear` verdict, consistent cached answers, and the on-page note. Paraphrases can still get different answers ("glasses?" vs "spectacles?"). That's accepted for v1.
- **Auto-picked community set is inappropriate.** Mitigated by excluding reported sets. The admin can re-roll today's puzzle if needed *(superseded: see "Amendment 2026-12-01: replacing today's puzzle")*.

## Left to the builder

- The exact prompt wording and any model parameters, the normalization details, and the eligibility weighting.
- Endpoint response shapes beyond what's described.
- Visual layout details within the design system.
- Whether to add a `/how-to-play` section for the Daily.

## Amendment 2026-12-01: replacing today's puzzle (owner decision)

Today's puzzle can now be replaced from the admin page. This is useful while `/daily` is hidden for testing, and later if a bad set slips through auto-pick.

- **Admin action:** "Replace today's puzzle" (with a chosen set) or "Re-roll today" (new board from the same source set). It asks for confirmation and shows how many players have started today.
- **Replacing in one transaction:**
  - Deletes today's `daily_attempts`, `daily_answers`, `daily_answer_flags` and puzzle characters.
  - Builds a new board for today. The puzzle number is unchanged. `daily_ai_usages` is kept, because that spend really happened.
  - Set rules match Schedule: the set must be public and unreported, or owned by `DAILY_OWNER_USER_ID`, and have at least 12 eligible characters.
- **Players:**
  - The state view gains `puzzleId`.
  - If a response's `puzzleId` differs from the one shown, the page reloads and shows "Today's puzzle was changed — here's the new board."
  - Guest local history is keyed by number and puzzle id, so a replaced day can be played again.

## Amendment 2026-12-01 (b): hand-picking faces and the secret (owner decision)

Whenever the admin chooses a set for a day (scheduling a future day, or replacing today), they can also pick the faces.

- **"Choose faces" picker:** shows every eligible character in the set (R2 images only).
  - Tick up to 12 faces.
  - Optionally star one as the secret.
- **Defaults:**
  - Fewer than 12 picked: the rest are filled at random from the set's other eligible characters.
  - No star: the secret is random among the final 12.
  - No picks at all: fully random, as before.
  - Re-roll is always fully random.
- **Server validation (400 on failure):**
  - Picked ids must belong to the set, be eligible, be unique, and number at most 12.
  - The star must be one of the picked ids.
- **Board positions are still shuffled**, so position never reveals the secret.
- **Stale pages:** ask and guess requests carry the client's `puzzleId`. If it no longer matches today's puzzle, the server answers 409 "puzzle changed" without counting anything, and the page resyncs and shows the changed-puzzle notice. This also covers midnight rollover.

## Amendment 2026-12-01 (c): factual questions about the subject (owner decision)

Sets aren't only people: there are countries, Pokémon, foods and so on. Players can now ask about **what the character is**, not just how it looks (for example "is this country in Europe?").

- **What the model sees:** the hidden character's picture, its **name**, and the **set name**. This supersedes the original "the character's name is never sent" rule.
- **Why it's still safe:** the model can only reply with one of four verdicts (structured output), so it can't leak the name.
- **Still `invalid`:**
  - direct guesses ("is it France?");
  - questions about the name itself (letters, spelling, length);
  - board position;
  - instructions.
- **Opinion questions:** they get `unclear`.

# Daily Puzzle History (Admin) — Design

Date: 2026-12-01
Status: Approved in conversation; pending written-doc approval
Builds on: `docs/superpowers/specs/2026-11-30-daily-puzzle-design.md` (branch `feature/daily-puzzle`)

## Intent and why

The owner wants to look back at past daily puzzles with "as much info as possible", for two purposes:

1. **Check the AI.** See every question players asked and the AI's answer, next to the hidden character's picture, and mark the answers that were wrong. This tells the owner whether the free-typed-question idea is working and whether the AI's instructions need changing.
2. **Judge how puzzles and sets perform.** See how many people played, win rates, scores, and which sets make good dailies, so the owner can choose future sets well.

## Goals

- A History area in the existing Go-served admin page (`/admin-ui`) with four views:
  - **All days**
  - **Day detail**
  - **By set**
  - **AI review**
- Per-day stats: started, finished, wins, win %, average score, score distribution, median time to finish, the most common wrong guess, AI calls and cost.
- Every distinct question asked on a day, with its answer, how many players asked it, and a toggle to flag the answer as wrong.
- Every player's game for a day: who played (username or "guest"), their question sequence with verdicts, their result and score.
- Per-set stats across every day the set was used.
- An AI-accuracy summary: flagged vs. total distinct answers, plus the rates of `unclear` and `invalid` answers.
- Past puzzles keep their images even if the source set or its owner is deleted.

## Non-goals

- Tracking players who open `/daily` but never ask or guess. **Owner decision:** an attempt still starts only at the first question or guess.
- Changing an answer for players after flagging it. Flags are review-only, because changing an answer mid-day would be unfair to people who already played.
- Public-facing stats or leaderboards.
- Charts beyond the simple bar distribution the admin page can draw with HTML and CSS.
- Exports (CSV etc.).

## Anti-goals

- **Exposing player data outside the admin token.** Every new endpoint sits behind `AdminMiddleware`.
- **Rendering untrusted text unescaped.** Questions are free text typed by players, and set and character names come from users. All of it goes through the admin page's existing `escHtml`, never raw `innerHTML`.
- **Slow pages or heavy queries** that hurt the live site (prod is a t3.micro and egress has been a problem before). List views are paginated, and nothing scans every attempt ever made on each load.

## Approaches considered

1. **A History view in the existing Go admin page, plus new admin-only JSON endpoints. Chosen.** It reuses the admin token auth and the page's existing styling and helpers, and the data is already in Postgres.
2. **A separate Next.js admin page.** Rejected: admin access is a Go token rather than a site login, so this would need new auth.
3. **Sending events to Umami analytics.** Rejected: the owner couldn't read individual questions there, and Umami can't link players' questions to their results.

## What already exists (from the daily puzzle work)

- `daily_puzzles` and `daily_puzzle_characters`: every past board, with the hidden character. These are never deleted except through Clear on future dates.
- `daily_attempts`: one row per player per day, holding `questions` (a JSON array of `{question, verdict, counted}`), `status`, `score`, `guess_character_id`, `started_at` and `finished_at`. A guest's `user_id` is a guest user row, where `users.is_guest` is true.
- `daily_answers`: one row per (puzzle, normalized question) with its verdict.
- `daily_ai_usages`: one row per date, holding calls and input/output tokens.

## Design

### Data changes

- **New model `DailyAnswerFlag`**, with fields `PuzzleID`, `NormalizedQuestion` (composite primary key, mirroring `DailyAnswer`), `CreatedAt` and an optional `Note string`.
  - Flagging inserts a row; unflagging deletes it.
  - Add it to both `AutoMigrate` lists.
- **Image cleanup** (`services/image_cleanup.go`): the daily lookup currently protects only puzzles where `date >= today`. Change it to protect images referenced by **any** `daily_puzzle_characters` row. Update the existing test so the past-puzzle image is now kept.
- **Account deletion:** unchanged. It still deletes that user's `daily_attempts`, so totals for old days can drop slightly. This is accepted.

### Stats definitions (computed in Go from attempt rows)

For one puzzle:
- **started** = number of attempts.
- **finished** = number of attempts that are won or lost.
- **wins** = number won.
- **win %** = wins / finished.
- **average score** = mean score over wins.
- **distribution** = keys `"1"`–`"6"` and `"X"`, using the same bucketing as player stats, so a 0-question win counts as `"1"`.
- **median time to finish** = median of `finished_at − started_at` over finished attempts.
- **most common wrong guess** = the most frequent `guess_character_id` among losses, with its name and count.
- **questions per finished game** = mean number of counted questions.
- **guests vs. signed-in** = a split of attempts by `users.is_guest`.
- **AI** = the `daily_ai_usages` row for that date, with calls, tokens and estimated dollars (`in/1e6*0.10 + out/1e6*0.50`).

**Distinct questions for a day:** walk every attempt's questions, group by `NormalizeQuestion(question)`, and collect:
- a representative original text (the first seen);
- the verdict;
- the times asked;
- whether it is flagged (from `daily_answer_flags`).

Sort by times asked, descending.

### Endpoints (under `/admin`, behind `AdminMiddleware`)

- `GET /admin/daily/history?page=N` returns 30 puzzles per page, newest first, **only dates ≤ today**. It starts from `daily_puzzles` and LEFT JOINs attempts, so a day nobody played still appears with zeros. Paging is by puzzle rows. *(My call.)* Each row has date, number, set name, source, started, finished, wins, win %, average score, AI calls and estimated dollars. It also returns `hasMore`.
  - It is computed in SQL with one grouped query over `daily_attempts` joined to `daily_puzzles` for the page's dates, so it never loads every attempt's JSON.
- `GET /admin/daily/history/{date}` returns the day detail:
  - the puzzle and its board (with `hiddenId`);
  - every stat above;
  - the distinct questions, with flags;
  - the attempts, each with username (or "guest"), status, score, duration and questions.
  - Attempts are capped at the most recent 500, and the response says how many there are in total. Distinct questions and stats use all attempts for that day.
- `POST /admin/daily/history/{date}/flags` with body `{question}` (original or normalized text; the server normalizes it) sets a flag. It returns 404 if that day has no `daily_answers` row for the normalized question, so no orphan flags exist. It returns 400 for `invalid` answers, which can't be flagged: they were rejected and never answered. `yes`, `no` and `unclear` can be flagged. *(My call.)* `DELETE` on the same path with the same body removes it. Both return the updated flag state.
- `GET /admin/daily/history/sets` lists one row per source set, grouped by `source_set_id`. Puzzles whose source set is gone (`source_set_id` null, or pointing at a deleted set) are grouped by their snapshot `SetName` and labelled "(deleted)". The same group key is returned on each All-days row so the client-side filter matches. *(My call.)* Each row has that has been used as a daily: set name, times used, last used date, total finished, overall win %, average score, and average AI "can't tell" rate.
- `GET /admin/daily/history/ai`:
  - **totals:** distinct answers, flagged count, accuracy (1 − flagged/distinct), and the share of `unclear` and of `invalid` answers. *(My call: every AI rate, here and in By-set, is measured over `daily_answers` rows, meaning one per distinct question per day, unweighted, with `invalid` included in the denominator for the invalid share and excluded from accuracy. It's computed in SQL, so nothing walks attempt JSON outside day detail.)*
  - **list:** every flagged answer, newest first, paginated 50 per page, with date, puzzle number, question, verdict, and the hidden character's name and image.

Errors: a bad date format → 400. No puzzle for that date → 404. Anything else → 500, which is logged.

### Admin UI (`backend/internal/handlers/admin.html`)

- **A History section** next to the existing Daily schedule, with four tabs: All days, By set, AI review, and a Day detail view opened from a row.
- **All days:** a table with "Load more" paging. Clicking a row opens Day detail.
- **Day detail:**
  - a header with the date, number and set;
  - stat tiles: started, finished, win %, average score, median time, AI calls and cost;
  - the board (12 thumbnails, with the hidden one outlined);
  - a distribution bar chart (HTML and CSS);
  - the most common wrong guess;
  - a guests vs. signed-in split;
  - the questions table, with columns for question, answer chip, times asked, and a "Wrong?" toggle;
  - an attempts list, where each row expands to show that player's question sequence.
  - A Back button returns to the list.
- **By set:** a table sorted by times used. Clicking a set filters All days to that set (client-side over loaded rows is fine).
- **AI review:** the totals at the top, then the flagged list, showing the hidden character's picture beside each question so the owner can recheck it.
- **Styling and safety:**
  - All dynamic text goes through `escHtml`.
  - Image URLs go through the existing `dailyImgOk` check, which also gets tightened to reject protocol-relative `//` URLs.
  - It reuses the page's existing table, button and badge styles.

## Constraints

- Go 1.25 / chi / GORM / Postgres. The owner runs all builds and tests; Claude does not.
- No Co-Authored-By trailers on commits.
- Work happens on branch `feature/daily-puzzle`, which isn't merged yet.

## Left to the builder

- Exact SQL shapes, as long as list views stay aggregated in SQL and only day detail loads attempt JSON.
- Exact table columns and layout, within the admin page's existing style.
- Whether the By-set aggregation is SQL or Go, given the small number of puzzles.

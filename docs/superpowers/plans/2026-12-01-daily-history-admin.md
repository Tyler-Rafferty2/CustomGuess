# Daily History Admin Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An admin History area for past daily puzzles. It shows per-day stats, every question and AI answer with a "wrong" flag, every player's game, per-set performance, and an AI-accuracy summary.

**Architecture:** A new `DailyHistoryService` in `backend/internal/services` reads the existing daily tables. List views are aggregated in SQL; only day detail loads attempt JSON. A new `daily_answer_flags` table stores review flags. The new admin endpoints sit under `/admin` behind `AdminMiddleware`, and a History section is added to `handlers/admin.html`.

**Tech Stack:** Go 1.25, chi, GORM, Postgres; vanilla JS/HTML in the Go-served admin page.

**Spec:** `docs/superpowers/specs/2026-12-01-daily-history-admin-design.md` (builds on `docs/superpowers/specs/2026-11-30-daily-puzzle-design.md`).

## Global Constraints

- **Claude never runs builds, tests or lint** (CLAUDE.md). Implementers write the tests; the owner runs them. Allowed: `gofmt -w`.
- Commits carry **no** Co-Authored-By trailer.
- Branch: `feature/daily-puzzle`.
- All new endpoints sit inside the existing `r.Route("/admin", ...)` group, behind `AdminMiddleware`.
- Every player- or user-supplied string rendered in admin.html goes through `escHtml`. Every image URL goes through `dailyImgOk`, tightened to reject protocol-relative `//` URLs.
- Cost estimate in dollars: `in/1e6*0.10 + out/1e6*0.50`.
- Distribution keys are `"1"`–`"6"` plus `"X"`. A win with 0 questions goes in `"1"`, and wins over 6 are clamped to `"6"`. This matches `DailyGameService.Stats`.
- AI rates (accuracy, unclear share, invalid share) are measured over `daily_answers` rows, unweighted:
  - accuracy = 1 − flagged / (non-invalid answers);
  - invalid share = invalid / all answers;
  - unclear share = unclear / all answers.
- Flags: `invalid` answers can't be flagged (400). Flagging a question with no `daily_answers` row for that day returns 404.
- History lists only dates ≤ today (NY time, via `DailyDate`). Paging is 30 puzzles per page for History, 50 per page for AI review.
- Day detail returns at most the 500 most recent attempts plus a total count. Stats and distinct questions use all of that day's attempts.
- Reuse the existing helpers: `NormalizeQuestion`, `DailyDate`, `normalizeDate`, `dailyBoardSize`, `DailyMaxQuestions`, `adminDailyDateParam`, `writeJSON`, `escHtml`, `dailyImgOk`, `openTestDB`, `seedDailySet`, `dailyTestNow`.

## Review Focus

1. **A day with zero attempts:** it still lists, with zeros. Win %, average score and median time are 0 or null, never NaN or a divide-by-zero panic. Tested in Task 2.
2. **A puzzle whose source set or creator was deleted:** history, day detail and By-set still render, using the snapshot `SetName` and the "(deleted)" label. Tested in Tasks 2 and 3.
3. **A player question containing HTML or script:** it is rendered escaped in the admin page. Checked in the Task 5 review.
4. **The same question in different case or punctuation** ("Glasses?" vs "glasses"): it shows as one distinct row with the summed count, and flagging either form flags that one row. Tested in Task 3.
5. **A guest attempt whose user row is gone** (account deleted mid-day): the username shows as "guest" or "(deleted)", with no join error. Tested in Task 2.

---

### Task 1: Flag model, migration, and keeping past-puzzle images

**Files:**
- Modify: `backend/internal/models/daily.go` (add `DailyAnswerFlag`)
- Modify: `backend/internal/config/database.go` and `backend/internal/services/testdb_test.go` (AutoMigrate lists)
- Modify: `backend/internal/services/image_cleanup.go` (protect every daily puzzle's images)
- Modify: `backend/internal/services/image_cleanup_test.go`

**Interfaces:**
- Produces `models.DailyAnswerFlag{PuzzleID uuid.UUID (gorm:"type:uuid;primaryKey"); NormalizedQuestion string (gorm:"primaryKey"); Note string; CreatedAt time.Time}`. GORM's default table name is `daily_answer_flags`.

- [ ] **Step 1:** Change `TestCleanup_SkipsTodayAndFutureDailyImages` so that Y (a puzzle 10 days ago) is now **kept** and only Z (unreferenced) is deleted. Rename it `TestCleanup_SkipsAllDailyPuzzleImages`.
- [ ] **Step 2:** Add the model and register it in both AutoMigrate lists.
- [ ] **Step 3:** In image_cleanup.go, drop the `daily_puzzles.date >= ?` filter so any `daily_puzzle_characters.image IN ?` row protects the image. Keep the fail-safe that skips cleanup on a lookup error. Remove the now-unused import if `DailyDate` is no longer used there.
- [ ] **Step 4: OWNER CHECKPOINT:** `cd backend && go build ./... && TEST_DATABASE_URL=... go test ./internal/services/ -run TestCleanup -v`
- [ ] **Step 5:** Commit: "Daily history: answer flags model; keep all daily puzzle images"

---

### Task 2: History service, list and day detail

**Files:**
- Create: `backend/internal/services/daily_history_service.go`
- Test: `backend/internal/services/daily_history_service_test.go`

**Interfaces:**
- Produces:
  - `type DailyHistoryService struct { DB *gorm.DB; Now func() time.Time }`
  - `type HistoryRow struct { Date string; Number int; SetName string; SetKey string; Source string; Started, Finished, Wins int; WinPct float64; AvgScore float64; AICalls int; EstUSD float64 }`. JSON tags are camelCase. `SetKey` is `source_set_id` as a string when the set still exists, otherwise `"name:" + SetName`. `SetName` gets the suffix `" (deleted)"` when the set is gone.
  - `func (s *DailyHistoryService) List(page int) (rows []HistoryRow, hasMore bool, err error)`: page ≥ 1, 30 per page, dates ≤ today, newest first. It is **one** SQL query: `daily_puzzles` LEFT JOIN aggregated `daily_attempts` LEFT JOIN `daily_ai_usages` on date LEFT JOIN `character_sets` (to detect a missing set). Fetch 31 rows to compute `hasMore`.
  - `type DayCharacter struct { ID uuid.UUID; Name, Image string }`
  - `type DayQuestion struct { Question string; Normalized string; Verdict string; Asked int; Flagged bool }`
  - `type DayAttempt struct { UserLabel string; Guest bool; Status string; Score *int; DurationSec *int; Questions []models.DailyQuestion; GuessName string }`
  - `type DayDetail struct { Date string; Number int; SetName string; SetKey string; Source string; Board []DayCharacter; HiddenID uuid.UUID; Started, Finished, Wins int; WinPct, AvgScore, AvgQuestions float64; MedianSec *int; Distribution map[string]int; TopWrongGuess *struct{ Name string; Count int }; Guests, SignedIn int; AICalls int; InputTokens, OutputTokens int64; EstUSD float64; Questions []DayQuestion; Attempts []DayAttempt; TotalAttempts int }`. JSON tags are camelCase.
  - `func (s *DailyHistoryService) Day(date string) (*DayDetail, error)`: returns `gorm.ErrRecordNotFound` if there is no puzzle for that date.
  - `var ErrHistoryFuture = errors.New("date is in the future")`: `Day` returns it for dates after today.

**Behavior:**
- Board ordered by `Position`.
- `Questions`: walk every attempt's JSON and group by `NormalizeQuestion`. Representative text is the first seen. Verdict comes from the question record. `Asked` is the count. `Flagged` is set when a `daily_answer_flags` row exists. Sort by `Asked` descending, then question ascending.
- `Attempts`: the 500 most recent by `started_at` descending, joined to `users` with a LEFT JOIN.
  - `UserLabel` is the username. It becomes `"guest"` when `is_guest` is true or the username is empty, and `"(deleted)"` when the user row is missing.
  - `GuessName` is the guessed character's name, or empty.
- `MedianSec` is the median of finished durations, or nil if there are none.
- `TopWrongGuess` is the most common `guess_character_id` among lost attempts, or nil.

- [ ] **Step 1: Write failing tests** (seed with `seedDailySet` plus `DailyPuzzleService{DB, Now: dailyTestNow}.Schedule`, or insert puzzles directly; insert attempts directly using the `seedFinished` pattern):
  - `TestHistoryList_ZeroAttemptDay`: a puzzle with no attempts gives one row with Started=0, WinPct=0, AvgScore=0, and no error.
  - `TestHistoryList_Aggregates`: 3 attempts (won 2, won 4, lost) plus 1 in_progress give Started=4, Finished=3, Wins=2, WinPct≈66.7 (as a percent), AvgScore=3. AICalls and EstUSD come from a seeded `DailyAIUsage{Calls:10, InputTokens:1_000_000, OutputTokens:0}`, giving 0.10.
  - `TestHistoryList_ExcludesFutureAndPages`: 35 puzzles ≤ today plus 1 future give page 1 = 30 rows newest first with hasMore=true, and page 2 = 5 rows with hasMore=false.
  - `TestHistoryList_DeletedSet`: delete the source set row, then the row's SetName ends with " (deleted)" and SetKey starts with "name:".
  - `TestHistoryDay_Detail`:
    - two players ask "Glasses?" and "glasses", and one asks "hat?". Questions are [glasses (Asked=2), hat (Asked=1)].
    - Distribution, MedianSec and TopWrongGuess are as seeded.
    - A guest user gives UserLabel="guest". An attempt with a nonexistent user_id gives "(deleted)".
  - `TestHistoryDay_NotFoundAndFuture`: a missing date returns ErrRecordNotFound, and a future date returns ErrHistoryFuture.
- [ ] **Step 2:** Implement.
- [ ] **Step 3: OWNER CHECKPOINT:** `go test ./internal/services/ -run TestHistory -v` (with TEST_DATABASE_URL).
- [ ] **Step 4:** Commit: "Daily history: list and day detail service"

---

### Task 3: History service, flags, by-set, AI review

**Files:**
- Modify: `backend/internal/services/daily_history_service.go`
- Test: `backend/internal/services/daily_history_service_test.go`

**Interfaces:**
- Consumes: Task 2 types; `models.DailyAnswerFlag`; `NormalizeQuestion`.
- Produces:
  - `var ErrFlagNoAnswer = errors.New("no answer for that question on this day")`
  - `var ErrFlagInvalid = errors.New("invalid questions can't be flagged")`
  - `func (s *DailyHistoryService) SetFlag(date, question string, flagged bool) (normalized string, err error)`: normalizes the question, looks up the puzzle by date (ErrRecordNotFound if none), then looks up `daily_answers`. Returns ErrFlagNoAnswer if the row is missing and ErrFlagInvalid if the verdict is invalid. flagged=true inserts with ON CONFLICT DO NOTHING; flagged=false deletes. Both are idempotent.
  - `type SetStatsRow struct { SetKey, SetName string; TimesUsed int; LastUsed string; Finished int; WinPct, AvgScore, UnclearPct float64 }`
  - `func (s *DailyHistoryService) Sets() ([]SetStatsRow, error)`: SQL over puzzles ≤ today, grouped by SetKey (same rule as Task 2), sorted by TimesUsed descending. UnclearPct = unclear `daily_answers` / all `daily_answers` for those puzzles.
  - `type AITotals struct { Answers, Flagged int; Accuracy, UnclearPct, InvalidPct float64 }`
  - `type FlaggedAnswer struct { Date string; Number int; Question string; Verdict string; HiddenName, HiddenImage string; FlaggedAt time.Time }`. `Question` is the normalized text, since the representative original isn't stored in SQL; that's acceptable.
  - `func (s *DailyHistoryService) AIReview(page int) (AITotals, []FlaggedAnswer, bool /*hasMore*/, error)`: totals over every `daily_answers` row for puzzles ≤ today. Accuracy = 1 − flagged/(answers − invalid), and is 1 when the denominator is 0. The list is newest flags first, 50 per page.

- [ ] **Step 1: Write failing tests:**
  - `TestSetFlag_Rules`:
    - Flagging "Glasses?" when the cache has "glasses" (yes) succeeds and returns "glasses". A second flag is idempotent. Day().Questions shows Flagged=true.
    - Unflagging returns Flagged=false.
    - An unknown question gives ErrFlagNoAnswer.
    - An invalid verdict gives ErrFlagInvalid.
    - A missing date gives ErrRecordNotFound.
  - `TestSets_GroupingAndRates`:
    - A set used on 2 days with known attempts and answers gives TimesUsed=2 and the expected WinPct and UnclearPct.
    - A deleted-set puzzle groups under "name:…".
  - `TestAIReview_Totals`: answers = 4 yes/no, 1 unclear, 1 invalid, with 1 yes flagged. Answers=6, Flagged=1, Accuracy=0.8, InvalidPct≈16.7, UnclearPct≈16.7. The list has 1 entry carrying the hidden character's name.
  - `TestAIReview_Empty`: no answers gives Accuracy=1 and percents of 0.
- [ ] **Step 2:** Implement.
- [ ] **Step 3: OWNER CHECKPOINT:** `go test ./internal/services/ -run 'TestSetFlag|TestSets_|TestAIReview' -v`
- [ ] **Step 4:** Commit: "Daily history: flags, by-set stats, AI review"

---

### Task 4: Admin endpoints

**Files:**
- Modify: `backend/internal/handlers/admin_handler.go` (add a `History *services.DailyHistoryService` field and handlers)
- Modify: `backend/internal/routes/routes.go` (construct `&services.DailyHistoryService{DB: config.DB}` and register routes in the existing `/admin` group)

**Interfaces:**
- Routes:
  - `GET /admin/daily/history?page=N` returns `{rows, hasMore}`
  - `GET /admin/daily/history/sets` returns `{sets}`
  - `GET /admin/daily/history/ai?page=N` returns `{totals, flagged, hasMore}`
  - `GET /admin/daily/history/{date}` returns DayDetail
  - `POST /admin/daily/history/{date}/flags` with `{question}` returns `{normalized, flagged:true}`
  - `DELETE /admin/daily/history/{date}/flags` with `{question}` returns `{normalized, flagged:false}`
- **Register `/sets` and `/ai` before `/{date}`** so chi matches the static segments first.
- Errors:
  - a bad date (use `adminDailyDateParam`) or bad body gives 400;
  - ErrHistoryFuture gives 400;
  - ErrFlagInvalid gives 400 with its message;
  - ErrRecordNotFound or ErrFlagNoAnswer gives 404;
  - anything else is logged and returns 500.
- `page` is parsed as an int, defaulting to 1, with anything below 1 treated as 1. Body limit is 4KB.

- [ ] **Step 1:** Implement the handlers and routes.
- [ ] **Step 2: OWNER CHECKPOINT:** `cd backend && go build ./... && go vet ./internal/handlers/ ./internal/routes/`. Then with the stack running: `curl -H "X-Admin-Token: $ADMIN_TOKEN" localhost:8080/admin/daily/history` returns JSON rows.
- [ ] **Step 3:** Commit: "Daily history: admin endpoints"

---

### Task 5: Admin History UI

**Files:**
- Modify: `backend/internal/handlers/admin.html`

**Interfaces:**
- Consumes: the Task 4 endpoints through the page's existing `apiFetch` (or equivalent) helper, which sends the admin token.

**Behavior** (match the page's existing section, tab, table, badge and toast styles):
- **A "Daily History" section** next to the Daily Puzzle Schedule, with tabs: All days, By set, AI review. Day detail replaces the tab body and has a Back button.
- **All days:**
  - a table with Date, #, Set, Source, Played (finished/started), Won, Win%, Avg score, AI calls, Cost, plus a "Load more" button while `hasMore` is true;
  - a set filter dropdown filled from the loaded rows' SetKey and SetName;
  - clicking a row opens Day detail.
- **Day detail:**
  - Header: date, #, set.
  - Stat tiles: Started, Finished, Win %, Avg score, Avg questions, Median time (m:ss), Guests / Signed-in, AI calls, Cost.
  - Board: 12 thumbnails, with the hidden one outlined in the accent color.
  - Distribution: horizontal HTML and CSS bars for 1–6 and X.
  - Top wrong guess.
  - Questions table: Question, Answer chip (yes/no/can't tell/invalid), Asked, and a "Wrong?" checkbox. The checkbox is disabled for invalid answers. Changing it calls POST or DELETE, reverts on error and shows a toast.
  - Attempts list: user label, status, score, duration and guess. Each row expands to show its question sequence with chips. When TotalAttempts > attempts shown, it says "Showing 500 of N".
- **By set:** a table with Set, Times used, Last used, Finished, Win%, Avg score, Can't-tell %. Clicking a row switches to All days with that set filter applied.
- **AI review:**
  - totals tiles: Answers, Flagged, Accuracy %, Can't-tell %, Invalid %;
  - the flagged list: hidden picture thumbnail, question, verdict chip, date and #, plus "Load more".
- **Escaping:** all dynamic text goes through `escHtml`, and images go through `dailyImgOk`.
- **Small fixes in the same file:**
  - tighten `dailyImgOk` to reject `//` (`/^(https?:\/\/|\/(?!\/))/`);
  - fix the missing space in the usage line ("AI calls · ~$").

- [ ] **Step 1:** Implement.
- [ ] **Step 2: OWNER CHECKPOINT:** open `localhost:8080/admin-ui`, then:
  - play a game first so there is data;
  - check All days, Day detail, flag and unflag a question, By set and AI review;
  - ask a question containing `<b>x</b>` and confirm it renders as text.
- [ ] **Step 3:** Commit: "Daily history: admin UI"

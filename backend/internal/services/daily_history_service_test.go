package services

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/tyler-rafferty2/GuessWho/internal/models"
	"gorm.io/gorm"
)

func newHistoryTestService(t *testing.T) *DailyHistoryService {
	t.Helper()
	db := openTestDB(t)
	return &DailyHistoryService{DB: db, Now: func() time.Time { return dailyTestNow }}
}

// seedHistoryPuzzle inserts a puzzle for date directly (Schedule only allows
// future dates). Characters are stored with positions in reverse order so the
// board ordering is exercised.
func seedHistoryPuzzle(t *testing.T, db *gorm.DB, date string, setID *uuid.UUID, setName string, nChars int) models.DailyPuzzle {
	t.Helper()
	p := models.DailyPuzzle{
		ID:          uuid.New(),
		Date:        date,
		Number:      PuzzleNumber(date),
		SourceSetID: setID,
		SetName:     setName,
		Source:      "auto",
	}
	chars := make([]models.DailyPuzzleCharacter, nChars)
	for i := range chars {
		chars[i] = models.DailyPuzzleCharacter{
			ID:       uuid.New(),
			PuzzleID: p.ID,
			Name:     setName + "-c" + string(rune('a'+i)),
			Image:    r2URL(setName + "-" + string(rune('a'+i)) + ".png"),
			Position: nChars - 1 - i,
		}
	}
	if nChars > 0 {
		p.HiddenCharacterID = chars[0].ID
	} else {
		p.HiddenCharacterID = uuid.New()
	}
	if err := db.Omit("Characters").Create(&p).Error; err != nil {
		t.Fatalf("seed puzzle: %v", err)
	}
	if nChars > 0 {
		if err := db.Create(&chars).Error; err != nil {
			t.Fatalf("seed puzzle characters: %v", err)
		}
	}
	p.Characters = chars
	return p
}

func seedHistoryAttempt(t *testing.T, db *gorm.DB, puzzleID, userID uuid.UUID, status string, score int, guess *uuid.UUID, qs []models.DailyQuestion, started time.Time, durSec int) {
	t.Helper()
	if qs == nil {
		qs = []models.DailyQuestion{}
	}
	b, err := json.Marshal(qs)
	if err != nil {
		t.Fatal(err)
	}
	var sc, g, fin any // NULL unless set
	if status == "won" {
		sc = score
	}
	if guess != nil {
		g = *guess
	}
	if status == "won" || status == "lost" {
		fin = started.Add(time.Duration(durSec) * time.Second)
	}
	err = db.Exec(`INSERT INTO daily_attempts (id, puzzle_id, user_id, questions, status, score, guess_character_id, started_at, finished_at)
		VALUES (?, ?, ?, ?::jsonb, ?, ?, ?, ?, ?)`,
		uuid.New(), puzzleID, userID, string(b), status, sc, g, started, fin).Error
	if err != nil {
		t.Fatalf("seed attempt: %v", err)
	}
}

func approx(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestHistoryList_ZeroAttemptDay(t *testing.T) {
	s := newHistoryTestService(t)
	seedHistoryPuzzle(t, s.DB, "2026-12-05", nil, "empty", 3)

	rows, more, err := s.List(1)
	if err != nil {
		t.Fatal(err)
	}
	if more {
		t.Fatal("expected hasMore=false")
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	r := rows[0]
	if r.Date != "2026-12-05" {
		t.Fatalf("date = %q", r.Date)
	}
	if r.Started != 0 || r.Finished != 0 || r.Wins != 0 || r.WinPct != 0 || r.AvgScore != 0 || r.AICalls != 0 || r.EstUSD != 0 {
		t.Fatalf("expected zeros, got %+v", r)
	}
}

func TestHistoryList_Aggregates(t *testing.T) {
	s := newHistoryTestService(t)
	set := seedDailySet(t, s.DB, uuid.New(), "agg", true, 0, 12)
	p := seedHistoryPuzzle(t, s.DB, "2026-12-08", &set.ID, "agg", 3)
	wrong := p.Characters[1].ID
	seedHistoryAttempt(t, s.DB, p.ID, uuid.New(), "won", 2, &p.HiddenCharacterID, nil, dailyTestNow, 60)
	seedHistoryAttempt(t, s.DB, p.ID, uuid.New(), "won", 4, &p.HiddenCharacterID, nil, dailyTestNow, 60)
	seedHistoryAttempt(t, s.DB, p.ID, uuid.New(), "lost", 0, &wrong, nil, dailyTestNow, 60)
	seedHistoryAttempt(t, s.DB, p.ID, uuid.New(), "in_progress", 0, nil, nil, dailyTestNow, 0)
	if err := s.DB.Create(&models.DailyAIUsage{Date: "2026-12-08", Calls: 10, InputTokens: 1_000_000, OutputTokens: 0}).Error; err != nil {
		t.Fatal(err)
	}

	rows, _, err := s.List(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	r := rows[0]
	if r.Started != 4 || r.Finished != 3 || r.Wins != 2 {
		t.Fatalf("started/finished/wins = %d/%d/%d", r.Started, r.Finished, r.Wins)
	}
	if !approx(r.WinPct, 66.67) {
		t.Fatalf("winPct = %v, want ~66.67", r.WinPct)
	}
	if !approx(r.AvgScore, 3) {
		t.Fatalf("avgScore = %v, want 3", r.AvgScore)
	}
	if r.AICalls != 10 || !approx(r.EstUSD, 0.10) {
		t.Fatalf("ai calls/usd = %d/%v", r.AICalls, r.EstUSD)
	}
	if r.SetName != "agg" || r.SetKey != set.ID.String() || r.Source != "auto" {
		t.Fatalf("set fields: %+v", r)
	}
}

func TestHistoryList_ExcludesFutureAndPages(t *testing.T) {
	s := newHistoryTestService(t)
	today := DailyDate(dailyTestNow) // 2026-12-10
	for i := 0; i < 35; i++ {
		seedHistoryPuzzle(t, s.DB, addDays(today, -i), nil, "p", 0)
	}
	seedHistoryPuzzle(t, s.DB, addDays(today, 1), nil, "future", 0)

	rows, more, err := s.List(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 30 || !more {
		t.Fatalf("page 1: %d rows, hasMore=%v", len(rows), more)
	}
	if rows[0].Date != today {
		t.Fatalf("page 1 first date = %q, want %q", rows[0].Date, today)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].Date >= rows[i-1].Date {
			t.Fatalf("not newest first at %d: %q then %q", i, rows[i-1].Date, rows[i].Date)
		}
	}

	rows, more, err = s.List(2)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 || more {
		t.Fatalf("page 2: %d rows, hasMore=%v", len(rows), more)
	}
	if rows[4].Date != addDays(today, -34) {
		t.Fatalf("page 2 last date = %q", rows[4].Date)
	}
}

func TestHistoryList_DeletedSet(t *testing.T) {
	s := newHistoryTestService(t)
	gone := seedDailySet(t, s.DB, uuid.New(), "gone", true, 0, 12)
	seedHistoryPuzzle(t, s.DB, "2026-12-09", &gone.ID, "gone", 0)
	if err := s.DB.Exec(`DELETE FROM character_sets WHERE id = ?`, gone.ID).Error; err != nil {
		t.Fatal(err)
	}

	rows, _, err := s.List(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if !strings.HasSuffix(rows[0].SetName, " (deleted)") {
		t.Fatalf("setName = %q", rows[0].SetName)
	}
	if !strings.HasPrefix(rows[0].SetKey, "name:") {
		t.Fatalf("setKey = %q", rows[0].SetKey)
	}
}

func TestHistoryDay_Detail(t *testing.T) {
	s := newHistoryTestService(t)
	date := "2026-12-05"
	set := seedDailySet(t, s.DB, uuid.New(), "day", true, 0, 12)
	p := seedHistoryPuzzle(t, s.DB, date, &set.ID, "day", 4)
	wrong := p.Characters[2]

	alice := models.User{ID: uuid.New(), Email: "alice@example.com", Username: "alice"}
	bob := models.User{ID: uuid.New(), Email: "bob@example.com", Username: "bob"}
	guest := models.User{ID: uuid.New(), Email: "guest@example.com", Username: "guest-123", IsGuest: true}
	for _, u := range []*models.User{&alice, &bob, &guest} {
		if err := s.DB.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	deletedUser := uuid.New()

	t0 := dailyTestNow.Add(-5 * 24 * time.Hour)
	seedHistoryAttempt(t, s.DB, p.ID, alice.ID, "won", 2, &p.HiddenCharacterID, []models.DailyQuestion{
		{Question: "Glasses?", Verdict: "yes", Counted: true},
		{Question: "hat?", Verdict: "no", Counted: true},
	}, t0, 60)
	seedHistoryAttempt(t, s.DB, p.ID, bob.ID, "lost", 0, &wrong.ID, []models.DailyQuestion{
		{Question: "glasses", Verdict: "yes", Counted: true},
	}, t0.Add(time.Minute), 120)
	seedHistoryAttempt(t, s.DB, p.ID, guest.ID, "lost", 0, &wrong.ID, nil, t0.Add(2*time.Minute), 30)
	seedHistoryAttempt(t, s.DB, p.ID, deletedUser, "in_progress", 0, nil, nil, t0.Add(3*time.Minute), 0)

	if err := s.DB.Create(&models.DailyAnswerFlag{PuzzleID: p.ID, NormalizedQuestion: "glasses"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Create(&models.DailyAIUsage{Date: date, Calls: 3, InputTokens: 2_000_000, OutputTokens: 1_000_000}).Error; err != nil {
		t.Fatal(err)
	}

	d, err := s.Day(date)
	if err != nil {
		t.Fatal(err)
	}
	if d.Date != date || d.Number != p.Number || d.SetName != "day" || d.SetKey != set.ID.String() {
		t.Fatalf("header: %+v", d)
	}
	if d.HiddenID != p.HiddenCharacterID {
		t.Fatalf("hiddenId = %v", d.HiddenID)
	}
	if len(d.Board) != 4 {
		t.Fatalf("board size %d", len(d.Board))
	}
	// Positions were seeded in reverse, so the board is the reverse of p.Characters.
	for i, c := range d.Board {
		if c.ID != p.Characters[3-i].ID {
			t.Fatalf("board[%d] = %s, want %s", i, c.Name, p.Characters[3-i].Name)
		}
	}

	if d.Started != 4 || d.Finished != 3 || d.Wins != 1 {
		t.Fatalf("started/finished/wins = %d/%d/%d", d.Started, d.Finished, d.Wins)
	}
	if !approx(d.WinPct, 33.33) || !approx(d.AvgScore, 2) || !approx(d.AvgQuestions, 1) {
		t.Fatalf("winPct/avgScore/avgQuestions = %v/%v/%v", d.WinPct, d.AvgScore, d.AvgQuestions)
	}
	wantDist := map[string]int{"1": 0, "2": 1, "3": 0, "4": 0, "5": 0, "6": 0, "X": 2}
	if len(d.Distribution) != len(wantDist) {
		t.Fatalf("distribution = %v", d.Distribution)
	}
	for k, v := range wantDist {
		if d.Distribution[k] != v {
			t.Fatalf("distribution = %v", d.Distribution)
		}
	}
	if d.MedianSec == nil || *d.MedianSec != 60 {
		t.Fatalf("medianSec = %v", d.MedianSec)
	}
	if d.TopWrongGuess == nil || d.TopWrongGuess.Name != wrong.Name || d.TopWrongGuess.Count != 2 {
		t.Fatalf("topWrongGuess = %+v", d.TopWrongGuess)
	}
	if d.Guests != 1 || d.SignedIn != 2 {
		t.Fatalf("guests/signedIn = %d/%d", d.Guests, d.SignedIn)
	}
	if d.AICalls != 3 || d.InputTokens != 2_000_000 || d.OutputTokens != 1_000_000 || !approx(d.EstUSD, 0.70) {
		t.Fatalf("ai = %d/%d/%d/%v", d.AICalls, d.InputTokens, d.OutputTokens, d.EstUSD)
	}

	if len(d.Questions) != 2 {
		t.Fatalf("questions = %+v", d.Questions)
	}
	q0, q1 := d.Questions[0], d.Questions[1]
	if q0.Normalized != "glasses" || q0.Asked != 2 || q0.Question != "Glasses?" || q0.Verdict != "yes" || !q0.Flagged {
		t.Fatalf("questions[0] = %+v", q0)
	}
	if q1.Normalized != "hat" || q1.Asked != 1 || q1.Verdict != "no" || q1.Flagged {
		t.Fatalf("questions[1] = %+v", q1)
	}

	if d.TotalAttempts != 4 || len(d.Attempts) != 4 {
		t.Fatalf("total/attempts = %d/%d", d.TotalAttempts, len(d.Attempts))
	}
	// Most recent first: deleted, guest, bob, alice.
	a := d.Attempts
	if a[0].UserLabel != "(deleted)" || a[0].Status != "in_progress" || a[0].DurationSec != nil {
		t.Fatalf("attempts[0] = %+v", a[0])
	}
	if a[1].UserLabel != "guest" || !a[1].Guest {
		t.Fatalf("attempts[1] = %+v", a[1])
	}
	if a[2].UserLabel != "bob" || a[2].Guest || a[2].GuessName != wrong.Name || a[2].Score != nil || len(a[2].Questions) != 1 {
		t.Fatalf("attempts[2] = %+v", a[2])
	}
	if a[3].UserLabel != "alice" || a[3].Score == nil || *a[3].Score != 2 || a[3].DurationSec == nil || *a[3].DurationSec != 60 || len(a[3].Questions) != 2 {
		t.Fatalf("attempts[3] = %+v", a[3])
	}
}

func TestHistoryDay_NotFoundAndFuture(t *testing.T) {
	s := newHistoryTestService(t)
	if _, err := s.Day("2026-12-01"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing date: err = %v, want ErrRecordNotFound", err)
	}
	seedHistoryPuzzle(t, s.DB, "2026-12-11", nil, "future", 0)
	if _, err := s.Day("2026-12-11"); !errors.Is(err, ErrHistoryFuture) {
		t.Fatalf("future date: err = %v, want ErrHistoryFuture", err)
	}
}

func seedHistoryAnswer(t *testing.T, db *gorm.DB, puzzleID uuid.UUID, norm, verdict string) {
	t.Helper()
	if err := db.Create(&models.DailyAnswer{PuzzleID: puzzleID, NormalizedQuestion: norm, Verdict: verdict}).Error; err != nil {
		t.Fatalf("seed answer: %v", err)
	}
}

func TestSetFlag_Rules(t *testing.T) {
	s := newHistoryTestService(t)
	date := "2026-12-05"
	p := seedHistoryPuzzle(t, s.DB, date, nil, "flag", 3)
	seedHistoryAttempt(t, s.DB, p.ID, uuid.New(), "in_progress", 0, nil, []models.DailyQuestion{
		{Question: "Glasses?", Verdict: "yes", Counted: true},
	}, dailyTestNow, 0)
	seedHistoryAnswer(t, s.DB, p.ID, "glasses", "yes")
	seedHistoryAnswer(t, s.DB, p.ID, "what is love", "invalid")

	norm, err := s.SetFlag(date, "Glasses?", true)
	if err != nil || norm != "glasses" {
		t.Fatalf("flag: norm=%q err=%v", norm, err)
	}
	if _, err := s.SetFlag(date, "glasses", true); err != nil {
		t.Fatalf("second flag should be idempotent: %v", err)
	}
	if n := countDailyRows(t, s.DB, &models.DailyAnswerFlag{}, "puzzle_id = ?", p.ID); n != 1 {
		t.Fatalf("flag rows = %d, want 1", n)
	}
	d, err := s.Day(date)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Questions) != 1 || !d.Questions[0].Flagged {
		t.Fatalf("questions after flag = %+v", d.Questions)
	}

	if _, err := s.SetFlag(date, "Glasses?", false); err != nil {
		t.Fatalf("unflag: %v", err)
	}
	if _, err := s.SetFlag(date, "Glasses?", false); err != nil {
		t.Fatalf("second unflag should be idempotent: %v", err)
	}
	d, err = s.Day(date)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Questions) != 1 || d.Questions[0].Flagged {
		t.Fatalf("questions after unflag = %+v", d.Questions)
	}

	if _, err := s.SetFlag(date, "Is it a dog?", true); !errors.Is(err, ErrFlagNoAnswer) {
		t.Fatalf("unknown question: err = %v, want ErrFlagNoAnswer", err)
	}
	if _, err := s.SetFlag(date, "What is love?", true); !errors.Is(err, ErrFlagInvalid) {
		t.Fatalf("invalid verdict: err = %v, want ErrFlagInvalid", err)
	}
	if _, err := s.SetFlag("2026-12-01", "Glasses?", true); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing date: err = %v, want ErrRecordNotFound", err)
	}
}

func TestSets_GroupingAndRates(t *testing.T) {
	s := newHistoryTestService(t)
	set := seedDailySet(t, s.DB, uuid.New(), "setA", true, 0, 12)
	d1 := seedHistoryPuzzle(t, s.DB, "2026-12-08", &set.ID, "setA", 0)
	d2 := seedHistoryPuzzle(t, s.DB, "2026-12-09", &set.ID, "setA", 0)
	future := seedHistoryPuzzle(t, s.DB, "2026-12-11", &set.ID, "setA", 0) // excluded
	old := seedHistoryPuzzle(t, s.DB, "2026-12-07", nil, "old", 0)

	seedHistoryAttempt(t, s.DB, d1.ID, uuid.New(), "won", 2, nil, nil, dailyTestNow, 60)
	seedHistoryAttempt(t, s.DB, d1.ID, uuid.New(), "lost", 0, nil, nil, dailyTestNow, 60)
	seedHistoryAttempt(t, s.DB, d1.ID, uuid.New(), "in_progress", 0, nil, nil, dailyTestNow, 0)
	seedHistoryAttempt(t, s.DB, d2.ID, uuid.New(), "won", 4, nil, nil, dailyTestNow, 60)
	seedHistoryAttempt(t, s.DB, future.ID, uuid.New(), "lost", 0, nil, nil, dailyTestNow, 60)
	seedHistoryAttempt(t, s.DB, old.ID, uuid.New(), "won", 1, nil, nil, dailyTestNow, 60)

	seedHistoryAnswer(t, s.DB, d1.ID, "hat", "yes")
	seedHistoryAnswer(t, s.DB, d1.ID, "smiling", "unclear")
	seedHistoryAnswer(t, s.DB, d2.ID, "hat", "no")
	seedHistoryAnswer(t, s.DB, d2.ID, "glasses", "no")
	seedHistoryAnswer(t, s.DB, future.ID, "beard", "unclear") // excluded

	rows, err := s.Sets()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 set rows, got %+v", rows)
	}
	a := rows[0]
	if a.SetKey != set.ID.String() || a.SetName != "setA" || a.TimesUsed != 2 || a.LastUsed != "2026-12-09" {
		t.Fatalf("setA row = %+v", a)
	}
	if a.Finished != 3 || !approx(a.WinPct, 66.67) || !approx(a.AvgScore, 3) || !approx(a.UnclearPct, 25) {
		t.Fatalf("setA rates = %+v", a)
	}
	o := rows[1]
	if o.SetKey != "name:old" || o.SetName != "old (deleted)" || o.TimesUsed != 1 || o.Finished != 1 || !approx(o.WinPct, 100) || o.UnclearPct != 0 {
		t.Fatalf("deleted-set row = %+v", o)
	}
}

func TestAIReview_Totals(t *testing.T) {
	s := newHistoryTestService(t)
	date := "2026-12-05"
	p := seedHistoryPuzzle(t, s.DB, date, nil, "rev", 3)
	seedHistoryAnswer(t, s.DB, p.ID, "hat", "yes")
	seedHistoryAnswer(t, s.DB, p.ID, "glasses", "no")
	seedHistoryAnswer(t, s.DB, p.ID, "beard", "yes")
	seedHistoryAnswer(t, s.DB, p.ID, "smiling", "no")
	seedHistoryAnswer(t, s.DB, p.ID, "is it happy", "unclear")
	seedHistoryAnswer(t, s.DB, p.ID, "what is love", "invalid")
	if _, err := s.SetFlag(date, "Hat?", true); err != nil {
		t.Fatal(err)
	}
	// A future puzzle's answers and flags are excluded.
	fp := seedHistoryPuzzle(t, s.DB, "2026-12-11", nil, "fut", 1)
	seedHistoryAnswer(t, s.DB, fp.ID, "hat", "yes")
	if err := s.DB.Create(&models.DailyAnswerFlag{PuzzleID: fp.ID, NormalizedQuestion: "hat"}).Error; err != nil {
		t.Fatal(err)
	}

	tot, list, more, err := s.AIReview(1)
	if err != nil {
		t.Fatal(err)
	}
	if tot.Answers != 6 || tot.Flagged != 1 {
		t.Fatalf("answers/flagged = %d/%d", tot.Answers, tot.Flagged)
	}
	if !approx(tot.Accuracy, 0.8) || !approx(tot.InvalidPct, 16.67) || !approx(tot.UnclearPct, 16.67) {
		t.Fatalf("totals = %+v", tot)
	}
	if more || len(list) != 1 {
		t.Fatalf("list = %+v, hasMore=%v", list, more)
	}
	f := list[0]
	hidden := p.Characters[0] // seedHistoryPuzzle hides chars[0]
	if f.Date != date || f.Number != p.Number || f.Question != "hat" || f.Verdict != "yes" || f.HiddenName != hidden.Name || f.HiddenImage != hidden.Image || f.FlaggedAt.IsZero() {
		t.Fatalf("flagged answer = %+v", f)
	}
}

func TestAIReview_Empty(t *testing.T) {
	s := newHistoryTestService(t)
	tot, list, more, err := s.AIReview(1)
	if err != nil {
		t.Fatal(err)
	}
	if tot.Answers != 0 || tot.Flagged != 0 || tot.Accuracy != 1 || tot.UnclearPct != 0 || tot.InvalidPct != 0 {
		t.Fatalf("totals = %+v", tot)
	}
	if len(list) != 0 || more {
		t.Fatalf("list = %+v, hasMore=%v", list, more)
	}
}

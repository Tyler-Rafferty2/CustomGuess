package services

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/tyler-rafferty2/GuessWho/internal/config"
	"github.com/tyler-rafferty2/GuessWho/internal/models"
	"gorm.io/gorm"
)

var dailyTestNow = time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC) // 2026-12-10 in New York

func newDailyTestService(t *testing.T) *DailyPuzzleService {
	t.Helper()
	db := openTestDB(t)
	return &DailyPuzzleService{DB: db, Now: func() time.Time { return dailyTestNow }}
}

func seedDailySet(t *testing.T, db *gorm.DB, owner uuid.UUID, name string, public bool, reports, n int) models.CharacterSet {
	t.Helper()
	return seedDailySetMixed(t, db, owner, name, public, reports, n, 0)
}

// seedDailySetMixed seeds r2 characters with R2-hosted images plus bad
// characters with empty images.
func seedDailySetMixed(t *testing.T, db *gorm.DB, owner uuid.UUID, name string, public bool, reports, r2, bad int) models.CharacterSet {
	t.Helper()
	set := models.CharacterSet{ID: uuid.New(), UserID: owner, Name: name, Public: public, ReportCount: reports}
	if err := db.Create(&set).Error; err != nil {
		t.Fatalf("seed set: %v", err)
	}
	for i := 0; i < r2+bad; i++ {
		img := r2URL(fmt.Sprintf("%s-img-%d.png", name, i))
		if i >= r2 {
			img = ""
		}
		c := models.Character{ID: uuid.New(), Name: fmt.Sprintf("%s-%d", name, i), Image: img, SetID: set.ID}
		if err := db.Create(&c).Error; err != nil {
			t.Fatalf("seed character: %v", err)
		}
	}
	if err := db.Preload("Characters").First(&set, "id = ?", set.ID).Error; err != nil {
		t.Fatalf("reload set: %v", err)
	}
	return set
}

func countDailyRows(t *testing.T, db *gorm.DB, model any, where string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.Model(model).Where(where, args...).Count(&n).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func TestBuildPuzzle_SubsetAndHidden(t *testing.T) {
	s := newDailyTestService(t)
	owner := uuid.New()
	set := seedDailySet(t, s.DB, owner, "big", true, 0, 30)

	var p *models.DailyPuzzle
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		p, err = s.buildPuzzle(tx, &set, "2026-12-20", "auto")
		return err
	})
	if err != nil || p == nil {
		t.Fatalf("buildPuzzle: %v %v", p, err)
	}
	got, err := s.getByDate("2026-12-20")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Characters) != dailyBoardSize {
		t.Fatalf("want %d characters, got %d", dailyBoardSize, len(got.Characters))
	}
	seen := map[int]bool{}
	hiddenFound := false
	for _, c := range got.Characters {
		if c.Position < 0 || c.Position >= dailyBoardSize || seen[c.Position] {
			t.Fatalf("bad or duplicate position %d", c.Position)
		}
		seen[c.Position] = true
		if c.ID == got.HiddenCharacterID {
			hiddenFound = true
		}
	}
	if !hiddenFound {
		t.Fatal("hidden character not on board")
	}
	if got.SetName != "big" {
		t.Fatalf("set name %q", got.SetName)
	}
	if got.CreatorUserID == nil || *got.CreatorUserID != owner {
		t.Fatalf("creator not copied: %v", got.CreatorUserID)
	}
	if got.Date != "2026-12-20" {
		t.Fatalf("date not normalized: %q", got.Date)
	}
	if got.Number != PuzzleNumber("2026-12-20") {
		t.Fatalf("number %d", got.Number)
	}
}

func TestBuildPuzzle_SmallSetStillTwelve(t *testing.T) {
	s := newDailyTestService(t)
	set := seedDailySet(t, s.DB, uuid.New(), "small", true, 0, 14)
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		_, err := s.buildPuzzle(tx, &set, "2026-12-20", "auto")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.getByDate("2026-12-20")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Characters) != dailyBoardSize {
		t.Fatalf("want %d, got %d", dailyBoardSize, len(got.Characters))
	}
}

func TestBuildPuzzle_BelowBoardSizeRejected(t *testing.T) {
	s := newDailyTestService(t)
	set := seedDailySet(t, s.DB, uuid.New(), "short", true, 0, dailyBoardSize-1)
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		_, err := s.buildPuzzle(tx, &set, "2026-12-20", "auto")
		return err
	})
	if !errors.Is(err, ErrSetTooSmall) {
		t.Fatalf("want ErrSetTooSmall, got %v", err)
	}
}

func TestToday_AutoPicksEligibleOnly(t *testing.T) {
	s := newDailyTestService(t)
	seedDailySet(t, s.DB, uuid.New(), "private", false, 0, 20)
	seedDailySet(t, s.DB, uuid.New(), "reported", true, 1, 20)
	seedDailySet(t, s.DB, uuid.New(), "tiny", true, 0, 10)
	ok := seedDailySet(t, s.DB, uuid.New(), "ok", true, 0, 20)

	p, err := s.Today()
	if err != nil {
		t.Fatal(err)
	}
	if p.SourceSetID == nil || *p.SourceSetID != ok.ID {
		t.Fatalf("wrong source set: %v", p.SourceSetID)
	}
	if p.Source != "auto" {
		t.Fatalf("source %q", p.Source)
	}
	if p.Date != "2026-12-10" {
		t.Fatalf("date %q", p.Date)
	}
	if len(p.Characters) != 20 {
		t.Fatalf("characters %d", len(p.Characters))
	}
}

func TestToday_SkipsRecentlyUsed(t *testing.T) {
	s := newDailyTestService(t)
	a := seedDailySet(t, s.DB, uuid.New(), "A", true, 0, 15)
	b := seedDailySet(t, s.DB, uuid.New(), "B", true, 0, 15)

	aID := a.ID
	old := models.DailyPuzzle{Date: "2026-11-10", Number: 1, SourceSetID: &aID, SetName: "A", HiddenCharacterID: uuid.New(), Source: "auto"}
	if err := s.DB.Omit("Characters").Create(&old).Error; err != nil {
		t.Fatal(err)
	}

	p, err := s.Today()
	if err != nil {
		t.Fatal(err)
	}
	if p.SourceSetID == nil || *p.SourceSetID != b.ID {
		t.Fatalf("expected set B, got %v", p.SourceSetID)
	}
}

func seedPastSource(t *testing.T, db *gorm.DB, setID uuid.UUID, date string) {
	t.Helper()
	id := setID
	p := models.DailyPuzzle{Date: date, Number: 1, SourceSetID: &id, SetName: "x", HiddenCharacterID: uuid.New(), Source: "auto"}
	if err := db.Omit("Characters").Create(&p).Error; err != nil {
		t.Fatal(err)
	}
}

func TestToday_FallsBackWhenAllRecentlyUsed(t *testing.T) {
	s := newDailyTestService(t)
	only := seedDailySet(t, s.DB, uuid.New(), "only", true, 0, 15)
	seedPastSource(t, s.DB, only.ID, "2026-11-10") // 30 days before 2026-12-10
	p, err := s.Today()
	if err != nil {
		t.Fatal(err)
	}
	if p.SourceSetID == nil || *p.SourceSetID != only.ID {
		t.Fatalf("expected fallback to the only set, got %v", p.SourceSetID)
	}

	s2 := newDailyTestService(t)
	recent := seedDailySet(t, s2.DB, uuid.New(), "recent", true, 0, 15)
	older := seedDailySet(t, s2.DB, uuid.New(), "older", true, 0, 15)
	seedPastSource(t, s2.DB, recent.ID, "2026-11-30") // 10 days ago
	seedPastSource(t, s2.DB, older.ID, "2026-10-31")  // 40 days ago
	p2, err := s2.Today()
	if err != nil {
		t.Fatal(err)
	}
	if p2.SourceSetID == nil || *p2.SourceSetID != older.ID {
		t.Fatalf("expected least recently used set, got %v", p2.SourceSetID)
	}
}

func TestToday_ConcurrentCreatesOne(t *testing.T) {
	s := newDailyTestService(t)
	seedDailySet(t, s.DB, uuid.New(), "one", true, 0, 20)
	seedDailySet(t, s.DB, uuid.New(), "two", true, 0, 30)
	seedDailySet(t, s.DB, uuid.New(), "three", true, 0, 25)

	const n = 8
	ids := make([]uuid.UUID, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p, err := s.Today()
			if err != nil {
				errs[i] = err
				return
			}
			ids[i] = p.ID
		}(i)
	}
	wg.Wait()
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("goroutines returned different puzzles: %v vs %v", ids[i], ids[0])
		}
	}
	if c := countDailyRows(t, s.DB, &models.DailyPuzzle{}, "date = ?", "2026-12-10"); c != 1 {
		t.Fatalf("want 1 puzzle row, got %d", c)
	}
	final, err := s.getByDate("2026-12-10")
	if err != nil {
		t.Fatal(err)
	}
	if c := countDailyRows(t, s.DB, &models.DailyPuzzleCharacter{}, "1 = 1"); c != int64(len(final.Characters)) || c == 0 {
		t.Fatalf("orphaned characters: total rows %d, board %d", c, len(final.Characters))
	}
}

func TestToday_NoEligible(t *testing.T) {
	s := newDailyTestService(t)
	seedDailySet(t, s.DB, uuid.New(), "tiny", true, 0, 5)
	if _, err := s.Today(); !errors.Is(err, ErrNoEligibleSet) {
		t.Fatalf("want ErrNoEligibleSet, got %v", err)
	}
}

func TestToday_ReturnsScheduled(t *testing.T) {
	s := newDailyTestService(t)
	seedDailySet(t, s.DB, uuid.New(), "other", true, 0, 20)

	puzzleID := uuid.New()
	charID := uuid.New()
	sched := models.DailyPuzzle{ID: puzzleID, Date: "2026-12-10", Number: 10, SetName: "Scheduled", HiddenCharacterID: charID, Source: "scheduled"}
	if err := s.DB.Omit("Characters").Create(&sched).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Create(&models.DailyPuzzleCharacter{ID: charID, PuzzleID: puzzleID, Name: "x", Position: 0}).Error; err != nil {
		t.Fatal(err)
	}

	p, err := s.Today()
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != puzzleID || p.Source != "scheduled" || len(p.Characters) != 1 {
		t.Fatalf("scheduled puzzle replaced: %+v", p)
	}
}

func TestSchedule_Rules(t *testing.T) {
	s := newDailyTestService(t)
	owner := uuid.New()
	s.OwnerUserID = owner
	other := uuid.New()

	pub := seedDailySet(t, s.DB, other, "pub", true, 0, 20)
	pub2 := seedDailySet(t, s.DB, other, "pub2", true, 0, 20)
	othersPrivate := seedDailySet(t, s.DB, other, "theirs", false, 0, 20)
	ownersPrivate := seedDailySet(t, s.DB, owner, "mine", false, 0, 20)
	tiny := seedDailySet(t, s.DB, other, "tiny", true, 0, 10)

	if _, err := s.Schedule("2026-12-09", pub.ID); !errors.Is(err, ErrPastDate) {
		t.Fatalf("past: %v", err)
	}
	if _, err := s.Schedule("2026-12-10", pub.ID); !errors.Is(err, ErrPastDate) {
		t.Fatalf("today: %v", err)
	}
	if _, err := s.Schedule("2026-12-12", othersPrivate.ID); !errors.Is(err, ErrSetNotSchedulable) {
		t.Fatalf("private: %v", err)
	}
	if p, err := s.Schedule("2026-12-12", ownersPrivate.ID); err != nil || p.Source != "scheduled" {
		t.Fatalf("owner private: %v %v", p, err)
	}
	if _, err := s.Schedule("2026-12-13", tiny.ID); !errors.Is(err, ErrSetTooSmall) {
		t.Fatalf("tiny: %v", err)
	}

	// Re-scheduling replaces.
	if _, err := s.Schedule("2026-12-14", pub.ID); err != nil {
		t.Fatal(err)
	}
	p, err := s.Schedule("2026-12-14", pub2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c := countDailyRows(t, s.DB, &models.DailyPuzzle{}, "date = ?", "2026-12-14"); c != 1 {
		t.Fatalf("want 1 row, got %d", c)
	}
	if p.SourceSetID == nil || *p.SourceSetID != pub2.ID {
		t.Fatalf("source not replaced: %v", p.SourceSetID)
	}
	if c := countDailyRows(t, s.DB, &models.DailyPuzzleCharacter{}, "puzzle_id = ?", p.ID); c != 20 {
		t.Fatalf("want 20 characters, got %d", c)
	}

	// Clear and Upcoming.
	if err := s.Clear("2026-12-14"); err != nil {
		t.Fatal(err)
	}
	if err := s.Clear("2026-12-10"); !errors.Is(err, ErrPastDate) {
		t.Fatalf("clear today: %v", err)
	}
	ups, err := s.Upcoming(7)
	if err != nil {
		t.Fatal(err)
	}
	if len(ups) != 1 || ups[0].Date != "2026-12-12" || len(ups[0].Characters) != 20 {
		t.Fatalf("upcoming: %+v", ups)
	}
}

func TestReroll_ChangesBoardKeepsSource(t *testing.T) {
	s := newDailyTestService(t)
	s.Rand = rand.New(rand.NewPCG(1, 2))
	set := seedDailySet(t, s.DB, uuid.New(), "pub", true, 0, 30)

	before, err := s.Schedule("2026-12-15", set.ID)
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.Reroll("2026-12-15")
	if err != nil {
		t.Fatal(err)
	}
	if after.SourceSetID == nil || *after.SourceSetID != set.ID {
		t.Fatalf("source changed: %v", after.SourceSetID)
	}
	if after.Source != "scheduled" {
		t.Fatalf("source kind %q", after.Source)
	}
	order := func(p *models.DailyPuzzle) string {
		out := ""
		for _, c := range p.Characters {
			out += c.Name + ","
		}
		return out
	}
	hiddenName := func(p *models.DailyPuzzle) string {
		for _, c := range p.Characters {
			if c.ID == p.HiddenCharacterID {
				return c.Name
			}
		}
		return ""
	}
	if order(after) == order(before) && hiddenName(after) == hiddenName(before) {
		t.Fatal("reroll did not change the board")
	}
	if c := countDailyRows(t, s.DB, &models.DailyPuzzle{}, "date = ?", "2026-12-15"); c != 1 {
		t.Fatalf("want 1 row, got %d", c)
	}
	if c := countDailyRows(t, s.DB, &models.DailyPuzzleCharacter{}, "1 = 1"); c != dailyBoardSize {
		t.Fatalf("old characters not removed: %d", c)
	}
	if _, err := s.Reroll("2026-12-10"); !errors.Is(err, ErrPastDate) {
		t.Fatalf("reroll today: %v", err)
	}
}

func TestDaily_OnlyR2ImageCharacters(t *testing.T) {
	s := newDailyTestService(t)
	s.OwnerUserID = uuid.New()
	mixed := seedDailySetMixed(t, s.DB, uuid.New(), "mixed", true, 0, 14, 5)
	short := seedDailySetMixed(t, s.DB, uuid.New(), "short", true, 0, 10, 5)

	// Auto-pick: only "mixed" has >= 12 R2 images.
	p, err := s.Today()
	if err != nil {
		t.Fatal(err)
	}
	if p.SourceSetID == nil || *p.SourceSetID != mixed.ID {
		t.Fatalf("wrong source set: %v", p.SourceSetID)
	}
	if len(p.Characters) != dailyBoardSize {
		t.Fatalf("want %d R2 characters on board, got %d", dailyBoardSize, len(p.Characters))
	}
	for _, c := range p.Characters {
		if !strings.HasPrefix(c.Image, config.R2PublicURL+"/") {
			t.Fatalf("non-R2 image on board: %q", c.Image)
		}
	}

	// "short" has 15 characters but only 10 R2 images.
	if _, err := s.Schedule("2026-12-12", short.ID); !errors.Is(err, ErrSetTooSmall) {
		t.Fatalf("schedule short: want ErrSetTooSmall, got %v", err)
	}
	for i := 0; i < 20; i++ {
		set, err := s.pickEligibleSet("2026-12-11")
		if err != nil {
			t.Fatal(err)
		}
		if set.ID == short.ID {
			t.Fatal("set with only 10 R2 images was picked")
		}
	}
}

func TestToday_BeforeLaunch(t *testing.T) {
	t.Setenv("DAILY_LAUNCH_DATE", "2026-12-11") // dailyTestNow is 2026-12-10
	s := newDailyTestService(t)
	seedDailySet(t, s.DB, uuid.New(), "ok", true, 0, 20)
	if _, err := s.Today(); !errors.Is(err, ErrBeforeLaunch) {
		t.Fatalf("want ErrBeforeLaunch, got %v", err)
	}
	if c := countDailyRows(t, s.DB, &models.DailyPuzzle{}, "1 = 1"); c != 0 {
		t.Fatalf("pre-launch puzzle created: %d rows", c)
	}

	t.Setenv("DAILY_LAUNCH_DATE", "2026-12-10")
	p, err := s.Today()
	if err != nil {
		t.Fatalf("launch day: %v", err)
	}
	if p.Number != 1 {
		t.Fatalf("launch day number %d, want 1", p.Number)
	}
}

// seedPuzzleActivity inserts one attempt, one cached answer and one flag for
// puzzleID.
func seedPuzzleActivity(t *testing.T, db *gorm.DB, puzzleID uuid.UUID) {
	t.Helper()
	err := db.Exec(`INSERT INTO daily_attempts (id, puzzle_id, user_id, questions, status, started_at)
		VALUES (?, ?, ?, '[]'::jsonb, 'in_progress', ?)`, uuid.New(), puzzleID, uuid.New(), dailyTestNow).Error
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.DailyAnswer{PuzzleID: puzzleID, NormalizedQuestion: "hat", Verdict: "yes"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.DailyAnswerFlag{PuzzleID: puzzleID, NormalizedQuestion: "hat"}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestReplaceToday_ClearsTodayOnly(t *testing.T) {
	s := newDailyTestService(t)
	owner := uuid.New()
	s.OwnerUserID = owner
	other := uuid.New()
	first := seedDailySet(t, s.DB, other, "first", true, 0, 20)
	second := seedDailySet(t, s.DB, other, "second", true, 0, 20)
	othersPrivate := seedDailySet(t, s.DB, other, "theirs", false, 0, 20)
	tiny := seedDailySet(t, s.DB, other, "tiny", true, 0, 10)

	// Tomorrow's puzzle with its own activity must survive.
	tomorrow, err := s.Schedule("2026-12-11", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	seedPuzzleActivity(t, s.DB, tomorrow.ID)

	old, err := s.Today()
	if err != nil {
		t.Fatal(err)
	}
	seedPuzzleActivity(t, s.DB, old.ID)
	if err := s.DB.Create(&models.DailyAIUsage{Date: "2026-12-10", Calls: 7, InputTokens: 100}).Error; err != nil {
		t.Fatal(err)
	}
	if n, err := s.TodayAttemptCount(); err != nil || n != 1 {
		t.Fatalf("attempt count before: %d %v", n, err)
	}

	// Rules match Schedule.
	if _, err := s.ReplaceToday(&othersPrivate.ID); !errors.Is(err, ErrSetNotSchedulable) {
		t.Fatalf("private: %v", err)
	}
	missing := uuid.New()
	if _, err := s.ReplaceToday(&missing); !errors.Is(err, ErrSetNotSchedulable) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := s.ReplaceToday(&tiny.ID); !errors.Is(err, ErrSetTooSmall) {
		t.Fatalf("tiny: %v", err)
	}
	if c := countDailyRows(t, s.DB, &models.DailyAttempt{}, "puzzle_id = ?", old.ID); c != 1 {
		t.Fatalf("rejected replace touched attempts: %d", c)
	}

	p, err := s.ReplaceToday(&second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == old.ID {
		t.Fatal("puzzle id not changed")
	}
	if p.Number != old.Number || p.Date != "2026-12-10" {
		t.Fatalf("number/date changed: %d %s (was %d)", p.Number, p.Date, old.Number)
	}
	if p.Source != "scheduled" || p.SourceSetID == nil || *p.SourceSetID != second.ID {
		t.Fatalf("source: %q %v", p.Source, p.SourceSetID)
	}
	if len(p.Characters) != dailyBoardSize {
		t.Fatalf("want %d characters, got %d", dailyBoardSize, len(p.Characters))
	}
	if c := countDailyRows(t, s.DB, &models.DailyPuzzle{}, "date = ?", "2026-12-10"); c != 1 {
		t.Fatalf("want 1 puzzle today, got %d", c)
	}
	for name, m := range map[string]any{
		"characters": &models.DailyPuzzleCharacter{},
		"attempts":   &models.DailyAttempt{},
		"answers":    &models.DailyAnswer{},
		"flags":      &models.DailyAnswerFlag{},
	} {
		if c := countDailyRows(t, s.DB, m, "puzzle_id = ?", old.ID); c != 0 {
			t.Fatalf("old %s left: %d", name, c)
		}
	}
	for name, m := range map[string]any{
		"attempts": &models.DailyAttempt{},
		"answers":  &models.DailyAnswer{},
		"flags":    &models.DailyAnswerFlag{},
	} {
		if c := countDailyRows(t, s.DB, m, "puzzle_id = ?", tomorrow.ID); c != 1 {
			t.Fatalf("tomorrow's %s touched: %d", name, c)
		}
	}
	if c := countDailyRows(t, s.DB, &models.DailyPuzzleCharacter{}, "puzzle_id = ?", tomorrow.ID); c != dailyBoardSize {
		t.Fatalf("tomorrow's characters touched: %d", c)
	}
	if c := countDailyRows(t, s.DB, &models.DailyAIUsage{}, "date = ? AND calls = 7", "2026-12-10"); c != 1 {
		t.Fatalf("ai usage row touched: %d", c)
	}
	if n, err := s.TodayAttemptCount(); err != nil || n != 0 {
		t.Fatalf("attempt count after: %d %v", n, err)
	}
}

func TestReplaceToday_RerollKeepsSource(t *testing.T) {
	s := newDailyTestService(t)
	s.Rand = rand.New(rand.NewPCG(3, 4))
	seedDailySet(t, s.DB, uuid.New(), "pub", true, 0, 30)

	old, err := s.Today()
	if err != nil {
		t.Fatal(err)
	}
	seedPuzzleActivity(t, s.DB, old.ID)

	p, err := s.ReplaceToday(nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == old.ID || p.Number != old.Number {
		t.Fatalf("id/number: %v %d (was %v %d)", p.ID, p.Number, old.ID, old.Number)
	}
	if p.SourceSetID == nil || old.SourceSetID == nil || *p.SourceSetID != *old.SourceSetID {
		t.Fatalf("source set changed: %v -> %v", old.SourceSetID, p.SourceSetID)
	}
	if p.Source != old.Source || p.Source != "auto" {
		t.Fatalf("source kind %q (was %q)", p.Source, old.Source)
	}
	if len(p.Characters) != dailyBoardSize {
		t.Fatalf("want %d characters, got %d", dailyBoardSize, len(p.Characters))
	}
	if c := countDailyRows(t, s.DB, &models.DailyAttempt{}, "1 = 1"); c != 0 {
		t.Fatalf("attempts left: %d", c)
	}
	if c := countDailyRows(t, s.DB, &models.DailyPuzzleCharacter{}, "1 = 1"); c != dailyBoardSize {
		t.Fatalf("old characters left: %d", c)
	}
}

func TestReplaceToday_NoPuzzleYet(t *testing.T) {
	s := newDailyTestService(t)
	set := seedDailySet(t, s.DB, uuid.New(), "pub", true, 0, 20)

	if n, err := s.TodayAttemptCount(); err != nil || n != 0 {
		t.Fatalf("attempt count: %d %v", n, err)
	}
	if _, err := s.ReplaceToday(nil); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("want ErrRecordNotFound, got %v", err)
	}
	p, err := s.ReplaceToday(&set.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Date != "2026-12-10" || p.Number != PuzzleNumber("2026-12-10") || len(p.Characters) != dailyBoardSize {
		t.Fatalf("built puzzle: %+v", p)
	}
}

func TestReplaceToday_SourceSetGone(t *testing.T) {
	s := newDailyTestService(t)
	set := seedDailySet(t, s.DB, uuid.New(), "pub", true, 0, 20)
	if _, err := s.Today(); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Where("set_id = ?", set.ID).Delete(&models.Character{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Delete(&models.CharacterSet{}, "id = ?", set.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReplaceToday(nil); !errors.Is(err, ErrSourceSetGone) {
		t.Fatalf("want ErrSourceSetGone, got %v", err)
	}
}

func charIDs(cs []models.Character) []uuid.UUID {
	out := make([]uuid.UUID, len(cs))
	for i, c := range cs {
		out[i] = c.ID
	}
	return out
}

func boardNames(p *models.DailyPuzzle) map[string]bool {
	out := make(map[string]bool, len(p.Characters))
	for _, c := range p.Characters {
		out[c.Name] = true
	}
	return out
}

func hiddenCharName(p *models.DailyPuzzle) string {
	for _, c := range p.Characters {
		if c.ID == p.HiddenCharacterID {
			return c.Name
		}
	}
	return ""
}

func TestSchedulePicked_Full12WithStar(t *testing.T) {
	s := newDailyTestService(t)
	set := seedDailySet(t, s.DB, uuid.New(), "pub", true, 0, 20)
	picked := set.Characters[3:15]
	star := picked[7]

	p, err := s.SchedulePicked("2026-12-12", set.ID, &BoardPick{CharacterIDs: charIDs(picked), HiddenID: &star.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Characters) != dailyBoardSize {
		t.Fatalf("want %d characters, got %d", dailyBoardSize, len(p.Characters))
	}
	names := boardNames(p)
	for _, c := range picked {
		if !names[c.Name] {
			t.Fatalf("picked %q missing from board", c.Name)
		}
	}
	if got := hiddenCharName(p); got != star.Name {
		t.Fatalf("hidden %q, want %q", got, star.Name)
	}
}

func TestSchedulePicked_PartialNoStar(t *testing.T) {
	s := newDailyTestService(t)
	set := seedDailySet(t, s.DB, uuid.New(), "pub", true, 0, 20)
	picked := set.Characters[:3]

	p, err := s.SchedulePicked("2026-12-12", set.ID, &BoardPick{CharacterIDs: charIDs(picked)})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Characters) != dailyBoardSize {
		t.Fatalf("want %d characters, got %d", dailyBoardSize, len(p.Characters))
	}
	names := boardNames(p)
	if len(names) != dailyBoardSize {
		t.Fatalf("duplicate faces on board: %v", names)
	}
	for _, c := range picked {
		if !names[c.Name] {
			t.Fatalf("picked %q missing from board", c.Name)
		}
	}
	if hiddenCharName(p) == "" {
		t.Fatal("hidden character not on board")
	}
}

func TestSchedulePicked_BadPicks(t *testing.T) {
	s := newDailyTestService(t)
	set := seedDailySetMixed(t, s.DB, uuid.New(), "pub", true, 0, 20, 2)
	other := seedDailySet(t, s.DB, uuid.New(), "other", true, 0, 20)

	var good, bad []models.Character
	for _, c := range set.Characters {
		if hasDailyImage(c) {
			good = append(good, c)
		} else {
			bad = append(bad, c)
		}
	}
	outside := good[5].ID
	cases := map[string]*BoardPick{
		"foreign id":      {CharacterIDs: []uuid.UUID{good[0].ID, other.Characters[0].ID}},
		"duplicate":       {CharacterIDs: []uuid.UUID{good[0].ID, good[1].ID, good[0].ID}},
		"13 picks":        {CharacterIDs: charIDs(good[:13])},
		"star not picked": {CharacterIDs: charIDs(good[:3]), HiddenID: &outside},
		"star only":       {HiddenID: &outside},
		"ineligible":      {CharacterIDs: []uuid.UUID{good[0].ID, bad[0].ID}},
	}
	for name, pick := range cases {
		if _, err := s.SchedulePicked("2026-12-12", set.ID, pick); !errors.Is(err, ErrBadPick) {
			t.Fatalf("%s: want ErrBadPick, got %v", name, err)
		}
	}
	if c := countDailyRows(t, s.DB, &models.DailyPuzzle{}, "date = ?", "2026-12-12"); c != 0 {
		t.Fatalf("bad pick created a puzzle: %d", c)
	}
}

func TestReplaceTodayPicked(t *testing.T) {
	s := newDailyTestService(t)
	set := seedDailySet(t, s.DB, uuid.New(), "pub", true, 0, 20)
	if _, err := s.Today(); err != nil {
		t.Fatal(err)
	}
	picked := set.Characters[:12]
	star := picked[0]

	if _, err := s.ReplaceTodayPicked(nil, &BoardPick{CharacterIDs: charIDs(picked)}); !errors.Is(err, ErrBadPick) {
		t.Fatalf("picks without set: %v", err)
	}
	p, err := s.ReplaceTodayPicked(&set.ID, &BoardPick{CharacterIDs: charIDs(picked), HiddenID: &star.ID})
	if err != nil {
		t.Fatal(err)
	}
	names := boardNames(p)
	for _, c := range picked {
		if !names[c.Name] {
			t.Fatalf("picked %q missing from board", c.Name)
		}
	}
	if got := hiddenCharName(p); got != star.Name {
		t.Fatalf("hidden %q, want %q", got, star.Name)
	}
}

func TestReroll_RechecksSourceSetRules(t *testing.T) {
	s := newDailyTestService(t)
	set := seedDailySet(t, s.DB, uuid.New(), "pub", true, 0, 20)
	if _, err := s.Today(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Schedule("2026-12-12", set.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Model(&models.CharacterSet{}).Where("id = ?", set.ID).Update("report_count", 1).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reroll("2026-12-12"); !errors.Is(err, ErrSetNotSchedulable) {
		t.Fatalf("reroll reported set: %v", err)
	}
	if _, err := s.ReplaceToday(nil); !errors.Is(err, ErrSetNotSchedulable) {
		t.Fatalf("re-roll today reported set: %v", err)
	}
}

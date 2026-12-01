package services

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDailyDate_NYBoundary(t *testing.T) {
	// 2026-12-02 04:59 UTC = 23:59 EST on 12-01
	if got := DailyDate(time.Date(2026, 12, 2, 4, 59, 0, 0, time.UTC)); got != "2026-12-01" {
		t.Fatalf("got %s", got)
	}
	if got := DailyDate(time.Date(2026, 12, 2, 5, 0, 0, 0, time.UTC)); got != "2026-12-02" {
		t.Fatalf("got %s", got)
	}
}

func TestDailyDate_DST(t *testing.T) { // EDT: midnight = 04:00 UTC
	if got := DailyDate(time.Date(2026, 7, 1, 3, 59, 0, 0, time.UTC)); got != "2026-06-30" {
		t.Fatalf("got %s", got)
	}
	if got := DailyDate(time.Date(2026, 7, 1, 4, 0, 0, 0, time.UTC)); got != "2026-07-01" {
		t.Fatalf("got %s", got)
	}
}

func TestNextRollover(t *testing.T) {
	got := NextRollover(time.Date(2026, 12, 2, 4, 59, 0, 0, time.UTC))
	if want := time.Date(2026, 12, 2, 5, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestPuzzleNumber(t *testing.T) {
	t.Setenv("DAILY_LAUNCH_DATE", "2026-12-01")
	cases := map[string]int{"2026-12-01": 1, "2026-12-12": 12, "2026-11-01": 1}
	for date, want := range cases {
		if got := PuzzleNumber(date); got != want {
			t.Fatalf("PuzzleNumber(%s) = %d, want %d", date, got, want)
		}
	}
}

func TestNormalizeQuestion(t *testing.T) {
	if got := NormalizeQuestion("  Are they wearing GLASSES?? "); got != "are they wearing glasses" {
		t.Fatalf("got %q", got)
	}
	if NormalizeQuestion("is it—a hat, maybe?") != NormalizeQuestion("is it a hat maybe") {
		t.Fatal("em-dash/comma case did not normalize equal")
	}
}

func TestValidateQuestion(t *testing.T) {
	if _, err := ValidateQuestion("  hi "); !errors.Is(err, ErrQuestionLength) {
		t.Fatalf("short: got %v", err)
	}
	if _, err := ValidateQuestion(strings.Repeat("a", 121)); !errors.Is(err, ErrQuestionLength) {
		t.Fatalf("long: got %v", err)
	}
	q, err := ValidateQuestion("  hat?  ")
	if err != nil || q != "hat?" {
		t.Fatalf("got %q, %v", q, err)
	}
}

func TestDailyLaunchDate_Malformed(t *testing.T) {
	t.Setenv("DAILY_LAUNCH_DATE", "12/01/2026")
	if got := DailyLaunchDate(); got != defaultDailyLaunchDate {
		t.Fatalf("got %q want default", got)
	}
	t.Setenv("DAILY_LAUNCH_DATE", "2027-01-05")
	if got := DailyLaunchDate(); got != "2027-01-05" {
		t.Fatalf("got %q", got)
	}
}

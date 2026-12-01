package services

import (
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // embed tz database so we don't depend on host tzdata
	"unicode"
)

const defaultDailyLaunchDate = "2026-12-01"

var dailyLoc = mustLoadNY()

func mustLoadNY() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err)
	}
	return loc
}

// ErrQuestionLength is returned when a question is outside 3-120 characters.
var ErrQuestionLength = errors.New("questions must be 3–120 characters")

// DailyDate returns the America/New_York calendar date as YYYY-MM-DD.
func DailyDate(now time.Time) string {
	return now.In(dailyLoc).Format("2006-01-02")
}

// NextRollover returns the next America/New_York midnight after now.
func NextRollover(now time.Time) time.Time {
	ny := now.In(dailyLoc)
	return time.Date(ny.Year(), ny.Month(), ny.Day()+1, 0, 0, 0, 0, dailyLoc)
}

var badLaunchDateOnce sync.Once

// DailyLaunchDate returns DAILY_LAUNCH_DATE as YYYY-MM-DD, or the default when
// it is unset or malformed (logged once).
func DailyLaunchDate() string {
	v := os.Getenv("DAILY_LAUNCH_DATE")
	if v == "" {
		return defaultDailyLaunchDate
	}
	if _, err := time.Parse("2006-01-02", v); err != nil {
		badLaunchDateOnce.Do(func() {
			log.Printf("daily: DAILY_LAUNCH_DATE %q is not YYYY-MM-DD; using %s", v, defaultDailyLaunchDate)
		})
		return defaultDailyLaunchDate
	}
	return v
}

// PuzzleNumber returns days since DAILY_LAUNCH_DATE + 1, minimum 1.
func PuzzleNumber(date string) int {
	launch, _ := time.Parse("2006-01-02", DailyLaunchDate())
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return 1
	}
	n := int(d.Sub(launch).Hours()/24+0.5) + 1
	if n < 1 {
		return 1
	}
	return n
}

// NormalizeQuestion lowercases, turns Unicode punctuation into spaces,
// collapses whitespace and trims.
func NormalizeQuestion(q string) string {
	mapped := strings.Map(func(r rune) rune {
		if unicode.IsPunct(r) {
			return ' '
		}
		return unicode.ToLower(r)
	}, q)
	return strings.Join(strings.Fields(mapped), " ")
}

// ValidateQuestion trims q and checks its length (in runes) is 3-120.
func ValidateQuestion(q string) (string, error) {
	q = strings.TrimSpace(q)
	n := len([]rune(q))
	if n < 3 || n > 120 {
		return "", ErrQuestionLength
	}
	return q, nil
}

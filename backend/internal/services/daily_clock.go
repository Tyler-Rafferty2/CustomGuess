package services

import (
	"errors"
	"os"
	"strings"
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

// PuzzleNumber returns days since DAILY_LAUNCH_DATE + 1, minimum 1.
func PuzzleNumber(date string) int {
	launchStr := os.Getenv("DAILY_LAUNCH_DATE")
	if launchStr == "" {
		launchStr = defaultDailyLaunchDate
	}
	launch, err := time.Parse("2006-01-02", launchStr)
	if err != nil {
		launch, _ = time.Parse("2006-01-02", defaultDailyLaunchDate)
	}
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

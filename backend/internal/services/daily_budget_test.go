package services

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newTestBudget(t *testing.T, global, perIP int, now time.Time) *DailyBudget {
	t.Helper()
	b := NewDailyBudget(openTestDB(t), nil)
	b.GlobalLimit = global
	b.PerIPLimit = perIP
	b.Now = func() time.Time { return now }
	return b
}

func TestBudget_PerIPCap(t *testing.T) {
	b := newTestBudget(t, 100, 3, time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC))
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := b.Reserve(ctx, "A"); err != nil {
			t.Fatalf("reserve %d: %v", i, err)
		}
	}
	if err := b.Reserve(ctx, "A"); !errors.Is(err, ErrIPBudget) {
		t.Fatalf("want ErrIPBudget, got %v", err)
	}
	if err := b.Reserve(ctx, "B"); err != nil {
		t.Fatalf("ip B: %v", err)
	}
}

func TestBudget_GlobalCap(t *testing.T) {
	b := newTestBudget(t, 2, 10, time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC))
	ctx := context.Background()
	if err := b.Reserve(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	if err := b.Reserve(ctx, "B"); err != nil {
		t.Fatal(err)
	}
	if err := b.Reserve(ctx, "C"); !errors.Is(err, ErrGlobalBudget) {
		t.Fatalf("want ErrGlobalBudget, got %v", err)
	}
	u, err := b.Today()
	if err != nil {
		t.Fatal(err)
	}
	if u.Calls != 2 {
		t.Fatalf("calls = %d, want 2", u.Calls)
	}
}

func TestBudget_ResetsNextDay(t *testing.T) {
	now := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	b := newTestBudget(t, 100, 1, now)
	b.Now = func() time.Time { return now }
	ctx := context.Background()
	if err := b.Reserve(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	if err := b.Reserve(ctx, "A"); !errors.Is(err, ErrIPBudget) {
		t.Fatalf("want ErrIPBudget, got %v", err)
	}
	now = now.Add(24 * time.Hour)
	if err := b.Reserve(ctx, "A"); err != nil {
		t.Fatalf("next day: %v", err)
	}
}

func TestBudget_RecordUsage(t *testing.T) {
	b := newTestBudget(t, 100, 10, time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC))
	date := DailyDate(b.Now())
	if err := b.RecordUsage(date, AIUsage{InputTokens: 100, OutputTokens: 5}); err != nil {
		t.Fatal(err)
	}
	if err := b.RecordUsage(date, AIUsage{InputTokens: 50, OutputTokens: 7}); err != nil {
		t.Fatal(err)
	}
	u, err := b.Today()
	if err != nil {
		t.Fatal(err)
	}
	if u.InputTokens != 150 || u.OutputTokens != 12 {
		t.Fatalf("got %+v", u)
	}
}

func TestBudget_Release(t *testing.T) {
	b := newTestBudget(t, 2, 1, time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC))
	ctx := context.Background()
	if err := b.Reserve(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	if err := b.Reserve(ctx, "A"); !errors.Is(err, ErrIPBudget) {
		t.Fatalf("want ErrIPBudget, got %v", err)
	}
	if err := b.Release(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	u, err := b.Today()
	if err != nil {
		t.Fatal(err)
	}
	if u.Calls != 0 {
		t.Fatalf("global calls after release: %d", u.Calls)
	}
	// Per-IP slot is free again.
	if err := b.Reserve(ctx, "A"); err != nil {
		t.Fatalf("reserve after release: %v", err)
	}
	// Releasing more than reserved never goes below zero.
	for i := 0; i < 3; i++ {
		if err := b.Release(ctx, "A"); err != nil {
			t.Fatal(err)
		}
	}
	if u, _ = b.Today(); u.Calls != 0 {
		t.Fatalf("global calls went negative: %d", u.Calls)
	}
	if err := b.Reserve(ctx, "A"); err != nil {
		t.Fatalf("reserve after over-release: %v", err)
	}
	if err := b.Reserve(ctx, "A"); !errors.Is(err, ErrIPBudget) {
		t.Fatalf("per-IP counter went negative: %v", err)
	}
}

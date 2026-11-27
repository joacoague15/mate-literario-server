package xp

import (
	"context"
	"errors"
	"testing"
)

func TestAwardRejectsZeroPoints(t *testing.T) {
	// The guard returns before the transaction is used, so nil is safe here.
	awarded, err := Award(context.Background(), nil, Event{
		UserID:     1,
		RuleKey:    RuleProposalCreated,
		SourceType: SourceProposal,
		SourceID:   1,
		Points:     0,
	})

	if !errors.Is(err, errZeroPoints) {
		t.Errorf("Award() error = %v, want errZeroPoints", err)
	}
	if awarded {
		t.Error("Award() awarded = true for zero points, want false")
	}
}

func TestLevel(t *testing.T) {
	tests := []struct {
		totalXP int64
		want    int64
	}{
		{totalXP: 0, want: 1},
		{totalXP: 14, want: 1},
		{totalXP: 15, want: 2},
		{totalXP: 29, want: 2},
		{totalXP: 30, want: 3},
		{totalXP: 150, want: 11},
		{totalXP: -5, want: 1},
	}

	for _, tt := range tests {
		if got := Level(tt.totalXP); got != tt.want {
			t.Errorf("Level(%d) = %d, want %d", tt.totalXP, got, tt.want)
		}
	}
}

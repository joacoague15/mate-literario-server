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

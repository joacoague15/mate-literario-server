// Package xp is the XP ledger: it records points a member earns in the
// append-only xp_events table, always inside the transaction of the action
// that earned them.
package xp

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/joacoague15/mate-literario-server/internal/xp/xpdb"
)

// RuleProposalCreated is the rule_key of the award for creating a proposal.
const RuleProposalCreated = "proposal_created"

// SourceProposal is the source_type of an event whose source_id is a proposal id.
const SourceProposal = "proposal"

// ProposalCreatedPoints is the XP a member earns for creating a proposal.
// Each event row stores its own points, so changing this affects only new
// awards.
const ProposalCreatedPoints = 2

// RuleAttendanceConfirmed is the rule_key of the award for a confirmed
// attendance at a meeting.
const RuleAttendanceConfirmed = "attendance_confirmed"

// SourceAttendance is the source_type of an event whose source_id is an
// attendance id.
const SourceAttendance = "attendance"

// AttendanceConfirmedPoints is the XP a member earns for a confirmed
// attendance. Each event row stores its own points, so changing this affects
// only new awards.
const AttendanceConfirmedPoints = 10

// XPPerLevel is how much XP each level takes. Levels are derived from a
// member's total XP and never stored, so changing this re-levels everyone.
const XPPerLevel = 15

// Event is one award: who earns it, under which rule, for which source row,
// and how many points.
type Event struct {
	UserID     int64
	RuleKey    string
	SourceType string
	SourceID   int64
	Points     int32
}

// errZeroPoints rejects an event the points <> 0 check would refuse.
var errZeroPoints = errors.New("xp award must have non-zero points")

// Award records e inside tx. It reports false, writing nothing, when the
// same user already holds this award for the same rule and source
// (xp_events_one_award_per_source), so an award is never paid twice. It
// takes a transaction so the award commits or rolls back with the action
// that earned it.
func Award(ctx context.Context, tx pgx.Tx, e Event) (bool, error) {
	if e.Points == 0 {
		return false, errZeroPoints
	}
	rows, err := xpdb.New(tx).InsertAward(ctx, xpdb.InsertAwardParams{
		UserID:     e.UserID,
		RuleKey:    e.RuleKey,
		SourceType: e.SourceType,
		SourceID:   e.SourceID,
		Points:     e.Points,
	})
	if err != nil {
		return false, fmt.Errorf("insert xp award: %w", err)
	}
	return rows == 1, nil
}

// Reverse cancels, inside tx, the award e's user holds for e's rule and
// source: it writes a row with the award's stored points negated that points
// at the award. e.Points is ignored. It reports false, writing nothing, when
// there is no such award or it is already reversed, so an award is never
// reversed twice. It takes a transaction so the reversal commits or rolls
// back with the action that caused it.
func Reverse(ctx context.Context, tx pgx.Tx, e Event) (bool, error) {
	rows, err := xpdb.New(tx).InsertReversal(ctx, xpdb.InsertReversalParams{
		UserID:     e.UserID,
		RuleKey:    e.RuleKey,
		SourceType: e.SourceType,
		SourceID:   e.SourceID,
	})
	if err != nil {
		return false, fmt.Errorf("insert xp reversal: %w", err)
	}
	return rows == 1, nil
}

// Level returns the level for a member's total XP: everyone starts at level
// 1 and gains a level every XPPerLevel XP. A total below zero is level 1.
func Level(totalXP int64) int64 {
	if totalXP < 0 {
		return 1
	}
	return 1 + totalXP/XPPerLevel
}

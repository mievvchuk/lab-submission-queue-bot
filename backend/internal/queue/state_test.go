package queue

import (
	"testing"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
)

func TestStateTransitions(t *testing.T) {
	cases := []struct {
		from    State
		action  Action
		want    State
		allowed bool
	}{
		{Open, Pause, Paused, true},
		{Open, Close, Closed, true},
		{Open, Archive, Archived, true},
		{Open, Resume, Open, true},
		{Paused, Resume, Open, true},
		{Paused, Close, Closed, true},
		{Paused, Pause, Paused, true},
		{Closed, Resume, Open, true},
		{Closed, Pause, Paused, true},
		{Closed, Close, Closed, true},
		{Archived, Resume, Archived, false},
		{Archived, Pause, Archived, false},
		{Archived, Archive, Archived, false},
		{Open, Action("explode"), Open, false},
	}
	for _, tc := range cases {
		t.Run(string(tc.from)+"/"+string(tc.action), func(t *testing.T) {
			got, err := tc.from.Next(tc.action)
			if got != tc.want || (err == nil) != tc.allowed {
				t.Fatalf("got %q, %v; want %q, allowed=%v", got, err, tc.want, tc.allowed)
			}
		})
	}
}

func TestOnlyOpenQueueAcceptsStudents(t *testing.T) {
	for state, want := range map[State]bool{Open: true, Paused: false, Closed: false, Archived: false} {
		if got := state.CanJoin() == nil; got != want {
			t.Errorf("%s: can join = %v, want %v", state, got, want)
		}
	}
	if !apperr.Is(Archived.CanJoin(), apperr.NotFound) {
		t.Error("an archived queue must look missing")
	}
}

func TestStatusOf(t *testing.T) {
	cases := []struct {
		entry string
		turn  Turn
		want  Status
	}{
		{"active", TurnNone, Waiting},
		{"active", TurnPending, Waiting},
		{"active", TurnPresent, Waiting},
		{"active", TurnLate, Waiting},
		{"active", TurnCalled, Called},
		{"active", TurnServing, InProgress},
		{"active", TurnSkipped, Skipped},
		{"active", TurnNotReady, Skipped},
		{"active", TurnAbsent, Skipped},
		{"completed", TurnPresent, Completed},
		{"left", TurnNone, Cancelled},
		{"removed", TurnCalled, Cancelled},
	}
	for _, tc := range cases {
		if got := StatusOf(tc.entry, tc.turn); got != tc.want {
			t.Errorf("StatusOf(%s, %s) = %s, want %s", tc.entry, tc.turn, got, tc.want)
		}
		if tc.want.Label() == "" {
			t.Errorf("%s has no label", tc.want)
		}
	}
}

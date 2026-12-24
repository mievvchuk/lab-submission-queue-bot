package queue

import (
	"slices"
	"testing"
)

// slots будує чергу з ID користувачів; 0 — вільне місце. ID запису = позиція * 10.
func slots(users ...int32) []Slot {
	result := make([]Slot, len(users))
	for i, user := range users {
		result[i] = Slot{ID: int32(i+1) * 10, UserID: user, Position: i + 1}
	}
	return result
}

func full(count int) []Slot {
	users := make([]int32, count)
	for i := range users {
		users[i] = int32(i + 1)
	}
	return slots(users...)
}

func TestPlaceLast(t *testing.T) {
	cases := []struct {
		name  string
		slots []Slot
		want  int
		fails bool
	}{
		{"empty queue", nil, 1, false},
		{"after everyone", slots(1, 2), 3, false},
		{"free places inside are skipped", slots(1, 0, 3), 4, false},
		{"last free number", full(99), 100, false},
		{"full queue", full(100), 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlaceLast(tc.slots)
			if (err != nil) != tc.fails || got.Position != tc.want {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestPlaceAt(t *testing.T) {
	cases := []struct {
		name     string
		slots    []Slot
		position int
		want     Placement
		fails    bool
	}{
		{"takes a free place", slots(1, 0, 3), 2, Placement{ReuseID: 20, Position: 2}, false},
		{"right after the end", slots(1), 2, Placement{Position: 2}, false},
		{"beyond the end leaves free places", slots(1), 5, Placement{Position: 5, Padding: 3}, false},
		{"first in an empty queue", nil, 1, Placement{Position: 1}, false},
		{"busy place", slots(1, 2), 1, Placement{}, true},
		{"zero", nil, 0, Placement{}, true},
		{"above the limit", nil, 101, Placement{}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlaceAt(tc.slots, tc.position)
			if (err != nil) != tc.fails || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestCourseworkIndex(t *testing.T) {
	queue := slots(1, 2, 3, 4)
	if got := CourseworkIndex(queue); got != 0 {
		t.Errorf("without calls coursework goes first, got %d", got)
	}
	queue[0].AtTeacher, queue[1].Coursework = true, true
	if got := CourseworkIndex(queue); got != 2 {
		t.Errorf("coursework goes after the called student and earlier coursework, got %d", got)
	}
	if got := CourseworkIndex(nil); got != 0 {
		t.Errorf("empty queue: %d", got)
	}
}

func TestMoveKeepsRelativeOrder(t *testing.T) {
	ids := []int32{10, 20, 30, 40}
	cases := []struct {
		id       int32
		position int
		want     []int32
	}{
		{10, 4, []int32{20, 30, 40, 10}},
		{40, 1, []int32{40, 10, 20, 30}},
		{20, 3, []int32{10, 30, 20, 40}},
		{20, 2, []int32{10, 20, 30, 40}},
		{99, 1, nil},
		{10, 0, nil},
		{10, 5, nil},
	}
	for _, tc := range cases {
		got, err := Move(ids, tc.id, tc.position)
		if !slices.Equal(got, tc.want) || (err != nil) != (tc.want == nil) {
			t.Errorf("Move(%d, %d) = %v, %v; want %v", tc.id, tc.position, got, err, tc.want)
		}
	}
	if !slices.Equal(ids, []int32{10, 20, 30, 40}) {
		t.Errorf("the source order was modified: %v", ids)
	}
}

func TestPeopleAheadIgnoresFreePlaces(t *testing.T) {
	queue := slots(1, 0, 0, 4, 5)
	if ahead, ok := PeopleAhead(queue, 50); !ok || ahead != 2 {
		t.Errorf("ahead = %d, %v; want 2", ahead, ok)
	}
	if ahead, ok := PeopleAhead(queue, 10); !ok || ahead != 0 {
		t.Errorf("first student has %d ahead", ahead)
	}
	if _, ok := PeopleAhead(queue, 999); ok {
		t.Error("an unknown entry must not have a position")
	}
	if got := Occupied(queue); got != 3 {
		t.Errorf("occupied = %d, want 3", got)
	}
}

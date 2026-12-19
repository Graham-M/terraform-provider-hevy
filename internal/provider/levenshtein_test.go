package provider

import (
	"reflect"
	"testing"
)

func TestLevenshtein(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"", "", 0}, {"abc", "", 3}, {"", "abc", 3}, {"kitten", "sitting", 3},
		{"flaw", "lawn", 2}, {"same", "same", 0}, {"héllo", "hello", 1}, {"a", "b", 1},
	} {
		if got := levenshtein(c.a, c.b); got != c.want {
			t.Errorf("levenshtein(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := levenshtein(c.b, c.a); got != c.want {
			t.Errorf("not symmetric for %q,%q", c.a, c.b)
		}
	}
}

func TestClosestTitles(t *testing.T) {
	titles := []string{"Bench Press (Barbell)", "Bench Press (Dumbbell)", "Squat (Barbell)", "Pull Up", "Bench Press (Barbell)"}
	got := closestTitles("bench pres (barbel)", titles, 3)
	want := []string{"Bench Press (Barbell)", "Bench Press (Dumbbell)", "Squat (Barbell)"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v (nearest first, duplicates removed)", got, want)
	}
	if got := closestTitles("x", []string{"b", "a"}, 5); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("ties must break alphabetically, got %v", got)
	}
	if got := closestTitles("x", nil, 3); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

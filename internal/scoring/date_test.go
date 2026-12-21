package scoring

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDateJSON(t *testing.T) {
	d := NewDate(2026, time.December, 21)
	b, err := json.Marshal(d)
	if err != nil || string(b) != `"2026-12-21"` {
		t.Fatalf("date JSON = %s, %v", b, err)
	}
	var restored Date
	if err := json.Unmarshal(b, &restored); err != nil || restored != d {
		t.Fatalf("decoded date = %s, %v", restored, err)
	}
}

func TestDateInSkippedMidnight(t *testing.T) {
	havana, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Fatal(err)
	}
	got := NewDate(2026, time.March, 8).In(havana)
	if want := time.Date(2026, time.March, 8, 1, 0, 0, 0, havana); !got.Equal(want) {
		t.Errorf("In() = %v, want %v", got, want)
	}
}

func TestDateInSkippedDate(t *testing.T) {
	apia, err := time.LoadLocation("Pacific/Apia")
	if err != nil {
		t.Fatal(err)
	}
	got := NewDate(2011, time.December, 30).In(apia)
	if want := time.Date(2011, time.December, 31, 0, 0, 0, 0, apia); !got.Equal(want) {
		t.Errorf("In() = %v, want %v", got, want)
	}
}

func TestDateWeekday(t *testing.T) {
	if got := NewDate(2026, time.December, 14).Weekday(); got != time.Monday {
		t.Errorf("Weekday() = %v, want Monday", got)
	}
}

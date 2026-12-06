package pipeline

import (
	"net/url"
	"testing"
)

func TestWithParams(t *testing.T) {
	const play = "https://play.google.com/store/apps/details?id=com.example"
	tests := []struct {
		name, target, q, clickID string
		check                    func(t *testing.T, got string)
	}{
		{"play operator referrer wins", play + "&referrer=utm_source%3Dop", "utm_source=nl", "c1", func(t *testing.T, got string) {
			u, _ := url.Parse(got)
			if r := u.Query().Get("referrer"); r != "click_id=c1&utm_source=op" {
				t.Fatal(r)
			}
		}},
		{"operator query untouched", "https://example.com/web?a=1;b=2", "", "", exact("https://example.com/web?a=1;b=2")},
		{"add-only, non-empty, non-internal", "https://example.com/web?lang=pl", "lang=en&ref=tw&_dt=1&x=", "", exact("https://example.com/web?lang=pl&ref=tw")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q, _ := url.ParseQuery(tc.q)
			tc.check(t, withParams(tc.target, tc.clickID, q))
		})
	}
}

func exact(want string) func(*testing.T, string) {
	return func(t *testing.T, got string) {
		if got != want {
			t.Fatalf("got %s want %s", got, want)
		}
	}
}

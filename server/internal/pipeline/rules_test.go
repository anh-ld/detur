package pipeline

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"detur.dev/server/internal/store"
)

func TestRulesPlatformAndLangMatch(t *testing.T) {
	baseLink := store.Link{
		ID:          "link-1",
		Key:         "promo",
		URL:         "https://example.com/default",
		IOS:         "https://apps.apple.com/us/app/id111",
		Android:     "https://play.google.com/store/apps/details?id=com.default",
		FallbackURL: "https://example.com/fallback",
	}

	rules := []store.LinkRule{
		{
			Position: 1,
			Name:     "German iOS",
			Cond: store.RuleCond{
				Platform: "ios",
				Lang:     "de",
			},
			Action: store.RuleAction{
				Targets: &store.RuleTargets{
					IOS:         "https://apps.apple.com/de/app/id222",
					Destination: "myapp://promo/de",
				},
			},
		},
	}

	now := time.Now().UTC()

	reqIOSDe, _ := http.NewRequest("GET", "https://detur.dev/promo", nil)
	reqIOSDe.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 16_5 like Mac OS X)")
	reqIOSDe.Header.Set("Accept-Language", "de-DE,de;q=0.9,en;q=0.8")

	route := evaluateRules(rules, baseLink, reqIOSDe, reqIOSDe.URL.Query(), now)
	if route.IOS != "https://apps.apple.com/de/app/id222" {
		t.Errorf("expected German iOS store, got %q", route.IOS)
	}
	if route.Destination != "myapp://promo/de" {
		t.Errorf("expected German destination, got %q", route.Destination)
	}
	if route.Android != baseLink.Android {
		t.Errorf("expected Android target %q, got %q", baseLink.Android, route.Android)
	}

	reqAndroidDe, _ := http.NewRequest("GET", "https://detur.dev/promo", nil)
	reqAndroidDe.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 13; Pixel 7)")
	reqAndroidDe.Header.Set("Accept-Language", "de-DE,de;q=0.9")

	route = evaluateRules(rules, baseLink, reqAndroidDe, reqAndroidDe.URL.Query(), now)
	if route.IOS != baseLink.IOS {
		t.Errorf("expected default iOS, got %q", route.IOS)
	}
	if route.Destination != baseLink.URL {
		t.Errorf("expected default destination, got %q", route.Destination)
	}

	reqIOSEn, _ := http.NewRequest("GET", "https://detur.dev/promo", nil)
	reqIOSEn.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 16_5 like Mac OS X)")
	reqIOSEn.Header.Set("Accept-Language", "en-US,en;q=0.9")

	route = evaluateRules(rules, baseLink, reqIOSEn, reqIOSEn.URL.Query(), now)
	if route.IOS != baseLink.IOS {
		t.Errorf("expected default iOS, got %q", route.IOS)
	}
}

func TestRulesABSplitDistributionAndStickiness(t *testing.T) {
	baseLink := store.Link{
		ID:  "ab-link",
		URL: "https://example.com",
	}

	rules := []store.LinkRule{
		{
			Position: 1,
			Name:     "50/50 Split",
			Cond:     store.RuleCond{},
			Action: store.RuleAction{
				Split: []store.SplitVariant{
					{
						Name:   "variant-a",
						Weight: 50,
						Targets: store.RuleTargets{
							Destination: "myapp://promo/a",
						},
					},
					{
						Name:   "variant-b",
						Weight: 50,
						Targets: store.RuleTargets{
							Destination: "myapp://promo/b",
						},
					},
				},
			},
		},
	}

	now := time.Now().UTC()
	counts := map[string]int{"variant-a": 0, "variant-b": 0}
	total := 10000

	for i := 0; i < total; i++ {
		ip := fmt.Sprintf("198.51.100.%d", i%250)
		ua := fmt.Sprintf("Mozilla/5.0 (VisitorDevice %d)", i)

		req, _ := http.NewRequest("GET", "https://detur.dev/promo", nil)
		req.RemoteAddr = ip + ":1234"
		req.Header.Set("User-Agent", ua)

		route1 := evaluateRules(rules, baseLink, req, nil, now)
		counts[route1.Variant]++

		route2 := evaluateRules(rules, baseLink, req, nil, now)
		if route1.Variant != route2.Variant {
			t.Fatalf("stickiness failure for visitor %d: got %s then %s", i, route1.Variant, route2.Variant)
		}
	}

	pctA := float64(counts["variant-a"]) / float64(total) * 100.0
	pctB := float64(counts["variant-b"]) / float64(total) * 100.0

	t.Logf("Split result: variant-a=%.2f%%, variant-b=%.2f%%", pctA, pctB)

	if pctA < 45.0 || pctA > 55.0 {
		t.Errorf("variant-a percentage %.2f%% outside expected [45%%, 55%%]", pctA)
	}
	if pctB < 45.0 || pctB > 55.0 {
		t.Errorf("variant-b percentage %.2f%% outside expected [45%%, 55%%]", pctB)
	}
}

func TestRulesQueryParamAndDateWindow(t *testing.T) {
	baseLink := store.Link{
		ID:  "date-param-link",
		URL: "https://example.com/base",
	}

	t0 := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	from := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	until := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)

	rules := []store.LinkRule{
		{
			Position: 1,
			Name:     "Promo Campaign Window",
			Cond: store.RuleCond{
				ParamKey: "campaign",
				ParamVal: "summer",
				From:     &from,
				Until:    &until,
			},
			Action: store.RuleAction{
				Targets: &store.RuleTargets{
					Destination: "myapp://summer-sale",
				},
			},
		},
		{
			Position: 2,
			Name:     "Any Ref Key Present",
			Cond: store.RuleCond{
				ParamKey: "ref",
			},
			Action: store.RuleAction{
				Targets: &store.RuleTargets{
					Destination: "myapp://ref-partner",
				},
			},
		},
	}

	req1, _ := http.NewRequest("GET", "https://detur.dev/p?campaign=summer", nil)
	r1 := evaluateRules(rules, baseLink, req1, req1.URL.Query(), t0)
	if r1.Destination != baseLink.URL {
		t.Errorf("expected base destination before start date, got %q", r1.Destination)
	}

	midWindow := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	r2 := evaluateRules(rules, baseLink, req1, req1.URL.Query(), midWindow)
	if r2.Destination != "myapp://summer-sale" {
		t.Errorf("expected summer sale destination, got %q", r2.Destination)
	}

	reqDiffVal, _ := http.NewRequest("GET", "https://detur.dev/p?campaign=winter", nil)
	r3 := evaluateRules(rules, baseLink, reqDiffVal, reqDiffVal.URL.Query(), midWindow)
	if r3.Destination != baseLink.URL {
		t.Errorf("expected base destination for different campaign param, got %q", r3.Destination)
	}

	reqRef, _ := http.NewRequest("GET", "https://detur.dev/p?ref=influencer123", nil)
	r4 := evaluateRules(rules, baseLink, reqRef, reqRef.URL.Query(), t0)
	if r4.Destination != "myapp://ref-partner" {
		t.Errorf("expected ref partner destination, got %q", r4.Destination)
	}
}

func TestRulesFirstMatchAndSplitBoundary(t *testing.T) {
	base := store.Link{ID: "link-1", URL: "https://example.com/base"}
	direct := store.LinkRule{Name: "campaign", Cond: store.RuleCond{ParamKey: "campaign"},
		Action: store.RuleAction{Targets: &store.RuleTargets{Destination: "myapp://campaign"}}}
	split := store.LinkRule{Name: "ref split", Cond: store.RuleCond{ParamKey: "ref"},
		Action: store.RuleAction{Split: []store.SplitVariant{
			{Name: "A", Weight: 70, Targets: store.RuleTargets{Destination: "myapp://a"}},
			{Name: "B", Weight: 30, Targets: store.RuleTargets{Destination: "myapp://b"}},
		}}}
	req := func(q, ip string) *http.Request {
		r := httptest.NewRequest("GET", "https://detur.dev/promo?"+q, nil)
		r.Header.Set("User-Agent", "ua-x")
		r.RemoteAddr = ip + ":1234"
		return r
	}
	now := time.Now()

	ev := func(q, ip string) resolvedRoute {
		r := req(q, ip)
		return evaluateRules([]store.LinkRule{direct, split}, base, r, r.URL.Query(), now)
	}
	evOne := func(rule store.LinkRule, q, ip string) resolvedRoute {
		r := req(q, ip)
		return evaluateRules([]store.LinkRule{rule}, base, r, r.URL.Query(), now)
	}
	if got := ev("campaign=1&ref=1", "10.1.0.175"); got.Variant != "campaign" || got.Destination != "myapp://campaign" {
		t.Errorf("direct first: got %+v", got)
	}
	if r := req("campaign=1&ref=1", "10.1.0.175"); func() resolvedRoute {
		return evaluateRules([]store.LinkRule{split, direct}, base, r, r.URL.Query(), now)
	}().Variant != "A" {
		t.Errorf("split first: expected variant A")
	}
	if got := evOne(split, "ref=1", "10.1.0.175"); got.Variant != "A" || got.Destination != "myapp://a" {
		t.Errorf("bucket 69: got %+v", got)
	}
	if got := evOne(split, "ref=1", "10.1.0.80"); got.Variant != "B" || got.Destination != "myapp://b" {
		t.Errorf("bucket 70: got %+v", got)
	}
	if got := ev("", "10.1.0.80"); got.Variant != "" || got.Destination != base.URL {
		t.Errorf("no match: got %+v", got)
	}
}

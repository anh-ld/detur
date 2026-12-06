package pipeline

import (
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"detur.dev/server/internal/api"
	"detur.dev/server/internal/httpx"
	"detur.dev/server/internal/store"
)

const (
	testAPIKey = "sekrit-key-123"
	testIP     = "203.0.113.7"
)

const (
	iosUA     = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.2 Mobile/15E148 Safari/604.1"
	androidUA = "Mozilla/5.0 (Linux; Android 14; Pixel 7 Build/TQ3A.230805.001) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Mobile Safari/537.36"
	desktopUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36"
)

func newPipelineServer(t *testing.T) (*httptest.Server, *store.Store, string) {
	t.Helper()
	path := t.TempDir() + "/detur-pipeline.db"
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	mux := http.NewServeMux()
	Register(mux, st, 24)
	api.RegisterSDK(mux, st, 24)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts, st, path
}

func setupPipeline(t *testing.T, s *store.Store) (store.App, store.Link) {
	t.Helper()
	app, err := s.CreateApp("pipeline test app", testAPIKey)
	if err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	link, err := s.CreateLink(store.Link{
		AppID: app.ID, Key: "abc", URL: "https://example.com/product",
		IOS:         "https://apps.apple.com/app/id123",
		Android:     "https://play.google.com/store/apps/details?id=com.example",
		FallbackURL: "https://example.com/web/landing",
	})
	if err != nil {
		t.Fatalf("CreateLink: %v", err)
	}
	return app, link
}

func doGET(t *testing.T, ts *httptest.Server, path string, hdr map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, b
}

func mobileClick(t *testing.T, ts *httptest.Server, path string, hdr map[string]string) (*http.Response, []byte) {
	t.Helper()
	first, _ := doGET(t, ts, path, hdr)
	if first.StatusCode != http.StatusOK {
		t.Fatalf("interstitial status = %d; want 200 (mobile click first hop)", first.StatusCode)
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return doGET(t, ts, path+sep+store.ParamDone+"=1", hdr)
}

func doPost(t *testing.T, ts *httptest.Server, path, body string, hdr map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, b
}

func dropTable(t *testing.T, path, table string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec("DROP TABLE " + table); err != nil {
		t.Fatalf("DROP TABLE %s: %v", table, err)
	}
}

func latestClicks(t *testing.T, s *store.Store, appID string) []store.Click {
	t.Helper()
	clicks, err := s.ClicksSince(appID, "", time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("ClicksSince: %v", err)
	}
	return clicks
}

func TestClickFingerprintPersisted(t *testing.T) {
	httpx.TrustProxy = true
	t.Cleanup(func() { httpx.TrustProxy = false })
	ts, s, _ := newPipelineServer(t)
	app, link := setupPipeline(t, s)
	mobileClick(t, ts, "/"+link.Key, map[string]string{
		"User-Agent":      iosUA,
		"Accept-Language": "fr-FR,fr;q=0.9,en;q=0.8",
		"X-Forwarded-For": testIP,
	})
	clicks := latestClicks(t, s, app.ID)
	if len(clicks) != 1 {
		t.Fatalf("clicks = %d; want 1", len(clicks))
	}
	got, err := s.GetClick(clicks[0].ID)
	if err != nil {
		t.Fatalf("GetClick: %v", err)
	}
	fp := got.Fingerprint
	if fp.IP != testIP {
		t.Errorf("IP = %q; want %q", fp.IP, testIP)
	}
	if fp.Device != "iPhone" {
		t.Errorf("device = %q; want iPhone (UA-derived)", fp.Device)
	}
	if fp.Locale != "fr-FR" {
		t.Errorf("locale = %q; want fr-FR (first Accept-Language tag)", fp.Locale)
	}
	if fp.UserAgent != iosUA {
		t.Errorf("user_agent = %q; want request UA", fp.UserAgent)
	}
}

// Instagram iOS percent-encodes Detour's #detour_open_app=true into the path or a query value.
func TestDetourOpenAppFlagStripped(t *testing.T) {
	ts, s, _ := newPipelineServer(t)
	_, link := setupPipeline(t, s)
	for _, p := range []string{
		"/" + link.Key + "%23detour_open_app%3Dtrue?utm_source=ig",
		"/" + link.Key + "?a=1%23detour_open_app%3Dtrue&utm_source=ig",
	} {
		resp, _ := doGET(t, ts, p, map[string]string{"User-Agent": desktopUA})
		loc := resp.Header.Get("Location")
		if resp.StatusCode != http.StatusFound || strings.Contains(loc, "detour_open_app") || !strings.Contains(loc, "utm_source=ig") {
			t.Errorf("%s -> %d %q; want 302 without flag, utm kept", p, resp.StatusCode, loc)
		}
	}
}

func TestMobileWithoutOverridesFallsThroughToURL(t *testing.T) {
	ts, s, _ := newPipelineServer(t)
	app, _ := setupPipeline(t, s)
	plain, err := s.CreateLink(store.Link{AppID: app.ID, Key: "plain", URL: "https://example.com/direct"})
	if err != nil {
		t.Fatalf("CreateLink: %v", err)
	}
	resp, _ := mobileClick(t, ts, "/plain", map[string]string{"User-Agent": iosUA})
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("iOS: status = %d; want 302", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != plain.URL {
		t.Errorf("iOS: Location = %q; want %q (falls through to URL)", loc, plain.URL)
	}
	resp, _ = mobileClick(t, ts, "/plain", map[string]string{"User-Agent": androidUA})
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("Android: status = %d; want 302", resp.StatusCode)
	}
	u, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("Android Location %q: %v", resp.Header.Get("Location"), err)
	}
	if u.Scheme+"://"+u.Host+u.Path != plain.URL {
		t.Errorf("Android: Location = %q; want target %q (falls through to URL)", u, plain.URL)
	}
	if u.Query().Get("referrer") != "" {
		t.Errorf("Android: referrer = %q; want absent (clickId referrer only on Play Store targets)", u.Query().Get("referrer"))
	}
}

func TestRecordFailureDoesNotBlockRedirect(t *testing.T) {
	ts, s, path := newPipelineServer(t)
	_, link := setupPipeline(t, s)
	dropTable(t, path, "clicks")
	resp, _ := mobileClick(t, ts, "/"+link.Key, map[string]string{"User-Agent": androidUA})
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d; want 302 even when click recording fails", resp.StatusCode)
	}
	u, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("Location %q: %v", resp.Header.Get("Location"), err)
	}
	if u.Host != "play.google.com" {
		t.Fatalf("Location = %q; want Play host", resp.Header.Get("Location"))
	}
	if got := u.Query().Get("referrer"); got != "" {
		t.Errorf("referrer = %q; want empty (no recorded click to carry)", got)
	}
}

func TestNoTrackPresenceSkipsClick(t *testing.T) {
	ts, s, _ := newPipelineServer(t)
	app, link := setupPipeline(t, s)
	for _, tc := range []struct {
		path string
		hdr  map[string]string
	}{
		{"/" + link.Key + "?detur-no-track", map[string]string{"User-Agent": androidUA}},
		{"/" + link.Key, map[string]string{"User-Agent": androidUA, "detur-no-track": ""}},
	} {
		resp, _ := doGET(t, ts, tc.path, tc.hdr)
		if resp.StatusCode != http.StatusFound {
			t.Errorf("%s: status = %d; want 302 straight to store (no interstitial)", tc.path, resp.StatusCode)
		}
	}
	if clicks := latestClicks(t, s, app.ID); len(clicks) != 0 {
		t.Errorf("clicks = %d; want 0 (no-track)", len(clicks))
	}
}

func TestCopyPageOnlyForAppStore(t *testing.T) {
	ts, s, _ := newPipelineServer(t)
	app, _ := setupPipeline(t, s)
	if _, err := s.CreateLink(store.Link{AppID: app.ID, Key: "web", URL: "https://example.com/x", IOS: "https://example.com/ios-web"}); err != nil {
		t.Fatalf("CreateLink: %v", err)
	}
	_, body := doGET(t, ts, "/web", map[string]string{"User-Agent": iosUA})
	if strings.Contains(string(body), "Open in App Store") {
		t.Fatalf("non-App Store iOS target: want auto reload, got copy page")
	}
	_, body = doGET(t, ts, "/abc", map[string]string{"User-Agent": iosUA})
	if !strings.Contains(string(body), "Open in App Store") {
		t.Fatalf("App Store iOS target: want copy page, got %s", body)
	}
}

func TestFutureExpiryStillRedirects(t *testing.T) {
	ts, s, _ := newPipelineServer(t)
	app, _ := setupPipeline(t, s)
	future := time.Now().Add(time.Hour)
	if _, err := s.CreateLink(store.Link{AppID: app.ID, Key: "live", URL: "https://example.com/x", ExpiresAt: &future}); err != nil {
		t.Fatalf("CreateLink: %v", err)
	}
	resp, _ := doGET(t, ts, "/live", map[string]string{"User-Agent": desktopUA})
	if resp.StatusCode != http.StatusFound {
		t.Errorf("status = %d; want 302", resp.StatusCode)
	}
}

func TestPastedLinkMustBeClickedLink(t *testing.T) {
	ts, s, _ := newPipelineServer(t)
	app, link := setupPipeline(t, s)
	cases := []struct{ name, pasted, want string }{
		{"own link", ts.URL + "/" + link.Key, ts.URL + "/" + link.Key},
		{"short junk", "h", ""},
		{"other key", ts.URL + "/otherkey", ""},
	}
	for i, c := range cases {
		resp, _ := doGET(t, ts, "/"+link.Key+"?_dt=1&pasted_link="+url.QueryEscape(c.pasted), map[string]string{"User-Agent": iosUA + " v" + strconv.Itoa(i)})
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("%s: status = %d; want 302", c.name, resp.StatusCode)
		}
		clicks := latestClicks(t, s, app.ID)
		if len(clicks) != i+1 || clicks[0].Fingerprint.PastedLink != c.want {
			t.Fatalf("%s: clicks = %+v; want newest PastedLink %q", c.name, clicks, c.want)
		}
	}
}

func TestTimezoneScreenValidated(t *testing.T) {
	ts, s, _ := newPipelineServer(t)
	app, link := setupPipeline(t, s)
	q := url.Values{"_dt": {"1"}, "tz": {"Europe/Warsaw"}, "screen": {"393x852@3"}}
	doGET(t, ts, "/"+link.Key+"?"+q.Encode(), map[string]string{"User-Agent": iosUA + " a"})
	f := latestClicks(t, s, app.ID)[0].Fingerprint
	if f.Timezone != "Europe/Warsaw" || f.Screen != "393x852@3" {
		t.Fatalf("valid: tz=%q screen=%q; want kept", f.Timezone, f.Screen)
	}
	q = url.Values{"_dt": {"1"}, "tz": {strings.Repeat("x", 100)}, "screen": {"junk"}}
	doGET(t, ts, "/"+link.Key+"?"+q.Encode(), map[string]string{"User-Agent": iosUA + " b"})
	f = latestClicks(t, s, app.ID)[0].Fingerprint
	if f.Timezone != "" || f.Screen != "" {
		t.Fatalf("invalid: tz=%q screen=%q; want dropped", f.Timezone, f.Screen)
	}
}

func TestClickRollupLabels(t *testing.T) {
	ts, s, _ := newPipelineServer(t)
	app, link := setupPipeline(t, s)
	doGET(t, ts, "/"+link.Key, map[string]string{"User-Agent": desktopUA})
	mobileClick(t, ts, "/"+link.Key, map[string]string{"User-Agent": iosUA})

	all, err := s.AnalyticsRange(app.ID, time.Now().AddDate(0, 0, -6), time.Now(), "", "")
	if err != nil {
		t.Fatalf("Analytics: %v", err)
	}
	if got := all.Days[6]; got.Clicks != 2 || got.Web != 1 {
		t.Errorf("today = %+v; want 2 clicks, 1 web fallback", got)
	}
	ios, err := s.AnalyticsRange(app.ID, time.Now().AddDate(0, 0, -6), time.Now(), "ios", "")
	if err != nil {
		t.Fatalf("Analytics ios: %v", err)
	}
	if got := ios.Days[6]; got.Clicks != 1 || got.Web != 0 {
		t.Errorf("ios today = %+v; want 1 store click", got)
	}
}

func TestNewBotListUARecordedSuspect(t *testing.T) {
	ts, s, _ := newPipelineServer(t)
	_, link := setupPipeline(t, s)
	resp, _ := doGET(t, ts, "/"+link.Key, map[string]string{
		"User-Agent": "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/538.1 (KHTML, like Gecko) PhantomJS/2.1.1 Safari/538.1",
	})
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d; want 302", resp.StatusCode)
	}
	clicks := latestClicks(t, s, link.AppID)
	if len(clicks) != 1 || !clicks[0].UASuspect {
		t.Fatalf("clicks = %+v; want one UA-suspect click", clicks)
	}
	a, err := s.AnalyticsRange(link.AppID, time.Now().AddDate(0, 0, -6), time.Now(), "", "")
	if err != nil {
		t.Fatalf("Analytics: %v", err)
	}
	var n int64
	for _, d := range a.Days {
		n += d.Clicks
	}
	if n != 0 {
		t.Errorf("analytics clicks = %d; want 0 (suspect UA out of rollup)", n)
	}
}

func TestEmptyUARecordedSuspect(t *testing.T) {
	ts, s, _ := newPipelineServer(t)
	_, link := setupPipeline(t, s)
	doGET(t, ts, "/"+link.Key, map[string]string{"User-Agent": ""})
	clicks := latestClicks(t, s, link.AppID)
	if len(clicks) != 1 || !clicks[0].UASuspect {
		t.Fatalf("clicks = %+v; want one UA-suspect click", clicks)
	}
}

func TestClickHostingIPFlagged(t *testing.T) {
	httpx.TrustProxy = true
	t.Cleanup(func() { httpx.TrustProxy = false })
	ts, s, _ := newPipelineServer(t)
	_, link := setupPipeline(t, s)
	desktop := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"
	doGET(t, ts, "/"+link.Key, map[string]string{"User-Agent": desktop, "X-Forwarded-For": "3.5.140.1"})
	doGET(t, ts, "/"+link.Key, map[string]string{"User-Agent": desktop, "X-Forwarded-For": testIP})
	got := map[string]bool{}
	for _, c := range latestClicks(t, s, link.AppID) {
		got[c.Fingerprint.IP] = c.IPHosting
	}
	if !got["3.5.140.1"] || got[testIP] {
		t.Fatalf("ip_hosting by IP = %v; want 3.5.140.1 true, %s false", got, testIP)
	}
}

func TestInterstitialRoundTripCountsOneHit(t *testing.T) {
	ts, s, _ := newPipelineServer(t)
	_, link := setupPipeline(t, s)
	mobileClick(t, ts, "/"+link.Key, map[string]string{
		"User-Agent": "Mozilla/5.0 (iPhone; CPU iPhone OS 17_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.2 Mobile/15E148 Safari/604.1",
	})
	clicks := latestClicks(t, s, link.AppID)
	if len(clicks) != 1 || clicks[0].HitsLink != 1 {
		t.Fatalf("clicks = %+v; want one click with hits_link 1", clicks)
	}
}

func TestClickRecordedWhenFraudSettingsUnreadable(t *testing.T) {
	httpx.TrustProxy = true
	t.Cleanup(func() { httpx.TrustProxy = false })
	ts, s, path := newPipelineServer(t)
	app, link := setupPipeline(t, s)
	dropTable(t, path, "fraud_settings")
	resp, _ := mobileClick(t, ts, "/"+link.Key, map[string]string{"User-Agent": androidUA, "X-Forwarded-For": testIP})
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d; want 302", resp.StatusCode)
	}
	clicks := latestClicks(t, s, app.ID)
	if len(clicks) != 1 || clicks[0].HitsIP != 1 || clicks[0].HitsLink != 1 {
		t.Fatalf("clicks = %+v; want one click with hits 1/1", clicks)
	}
	u, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("Location %q: %v", resp.Header.Get("Location"), err)
	}
	if values, _ := url.ParseQuery(u.Query().Get("referrer")); values.Get("click_id") != clicks[0].ID {
		t.Errorf("referrer = %q; want click_id %s", u.Query().Get("referrer"), clicks[0].ID)
	}
}

func TestRecordHitsFailureDoesNotBlockRedirect(t *testing.T) {
	ts, s, path := newPipelineServer(t)
	app, link := setupPipeline(t, s)
	dropTable(t, path, "click_hits")
	resp, _ := mobileClick(t, ts, "/"+link.Key, map[string]string{"User-Agent": androidUA})
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d; want 302", resp.StatusCode)
	}
	u, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || u.Host != "play.google.com" || u.Query().Get("referrer") != "" {
		t.Errorf("Location = %q; want Play host, no referrer", resp.Header.Get("Location"))
	}
	if n, err := s.CountClicks(app.ID); err != nil || n != 0 {
		t.Errorf("clicks = %d, %v; want 0", n, err)
	}
}

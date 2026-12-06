package api_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"detur.dev/server/internal/api"
	"detur.dev/server/internal/store"
)

func newPortalWithAdmin(t *testing.T, adminPassword string) (string, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/portal-test.db")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	portalAddr := "127.0.0.1:0"
	h := api.RegisterPortal(st, filepath.Join(t.TempDir(), "static"), []string{portalAddr}, "", adminPassword, 12, "")
	srv := httptest.NewServer(h)
	t.Cleanup(func() { srv.Close() })
	return srv.URL, st
}

func TestWebhookRoutesFailClosedWithoutAdminPassword(t *testing.T) {
	portalURL, st := newPortalWithAdmin(t, "")
	app, _ := st.CreateApp("App1", "dk_1")

	endpoints := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/apps/" + app.ID + "/webhooks"},
		{http.MethodPost, "/api/apps/" + app.ID + "/webhooks"},
		{http.MethodPatch, "/api/webhooks/wh_123"},
		{http.MethodDelete, "/api/webhooks/wh_123"},
		{http.MethodPost, "/api/webhooks/wh_123/rotate-secret"},
		{http.MethodPost, "/api/webhooks/wh_123/replay"},
	}

	for _, ep := range endpoints {
		req, _ := http.NewRequest(ep.method, portalURL+ep.path, bytes.NewReader([]byte(`{}`)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", ep.method, ep.path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s without ADMIN_PASSWORD: got %d, want 403 Forbidden (fail closed)",
				ep.method, ep.path, resp.StatusCode)
		}
	}
}

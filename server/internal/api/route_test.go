package api

import (
	"net/http"
	"testing"
)

func TestPortalRouteDestinationUpdate(t *testing.T) {
	portal, _, _ := newPortalEnv(t)
	_, b := portalReq(t, portal, "POST", "/api/apps", `{"name":"routes"}`, nil)
	var app struct{ ID string }
	mustJSON(t, b, &app)
	_, b = portalReq(t, portal, "POST", "/api/apps/"+app.ID+"/links", `{"key":"up","url":"/home"}`, nil)
	var link struct{ ID string }
	mustJSON(t, b, &link)
	for _, c := range []struct {
		url  string
		want int
	}{{"/product/42", http.StatusOK}, {"product/42", http.StatusBadRequest}} {
		if resp, rb := portalReq(t, portal, "PATCH", "/api/links/"+link.ID, `{"url":"`+c.url+`"}`, nil); resp.StatusCode != c.want {
			t.Errorf("update url %q: %d %s; want %d", c.url, resp.StatusCode, rb, c.want)
		}
	}
}

func TestAppDestination(t *testing.T) {
	for _, c := range []struct{ appID, dest, want string }{
		{"CUmUAFfB", "/product/42?x=1", "/CUm/product/42?x=1"},
		{"CUmUAFfB", "/", "/CUm/"},
		{"ab", "/p", "/ab/p"},
		{"CUmUAFfB", "https://example.com/p", "https://example.com/p"},
		{"CUmUAFfB", "myapp://p", "myapp://p"},
	} {
		if got := appDestination(c.appID, c.dest); got != c.want {
			t.Errorf("appDestination(%q, %q) = %q; want %q", c.appID, c.dest, got, c.want)
		}
	}
}

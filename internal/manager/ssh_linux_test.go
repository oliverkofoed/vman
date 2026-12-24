package manager

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSSHAccessRules(t *testing.T) {
	s := testManager(t)
	const site = "127.0.0.1:14321"
	for _, tc := range []struct {
		login, origin, host string
		code                int
	}{
		{testOwner, "http://" + site, site, 200}, {"", "", site, 403}, {"unknown@example.com", "", site, 403}, {testOwner, "https://external.example.com", site, 403}, {testOwner, "", "other.example.com", 403},
	} {
		r := httptest.NewRequest("GET", "http://"+tc.host+"/v1/state", nil)
		r.Header.Set("X-VMAN", "1")
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-Forwarded-User", testOwner)
		w := httptest.NewRecorder()
		s.dashboard().Handler("http", site, func(*http.Request) string { return tc.login }, true).ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatalf("%v got %d", tc, w.Code)
		}
	}
}

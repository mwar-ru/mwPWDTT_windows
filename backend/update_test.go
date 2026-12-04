package backend

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"1.6.0-st.3", "1.6.0-st.2", true},
		{"1.6.0-st.2", "1.6.0-st.2", false},
		{"1.6.0-st.1", "1.6.0-st.2", false},
		{"1.6.0-st.2", "1.6.0", true},
		{"1.7.0-st.1", "1.6.0-st.9", true},
		{"1.5.9-st.9", "1.6.0-st.1", false},
		{"1.6.0-st.19", "1.6.0-st.18", true},
		{"1.6.0-st.18", "1.6.0-st.16", true},
	}
	for _, tc := range cases {
		if got := isNewer(tc.a, tc.b); got != tc.want {
			t.Errorf("isNewer(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCheckUpdateWebRedirectFallbackOnAPI403(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/latest":
			w.WriteHeader(http.StatusForbidden) // simulate GitHub API 403 rate limit
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
		case "/web/latest":
			w.Header().Set("Location", "https://github.com/mwar-ru/mwPWDTT_windows/releases/tag/v1.6.0-st.19")
			w.WriteHeader(http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldAPI := githubLatestReleaseURL
	oldWeb := githubWebLatestRedirectURL
	githubLatestReleaseURL = srv.URL + "/api/latest"
	githubWebLatestRedirectURL = srv.URL + "/web/latest"
	defer func() {
		githubLatestReleaseURL = oldAPI
		githubWebLatestRedirectURL = oldWeb
	}()

	info, err := CheckUpdate("1.6.0-st.18")
	if err != nil {
		t.Fatalf("CheckUpdate fallback failed: %v", err)
	}
	if !info.Available || info.Version != "1.6.0-st.19" {
		t.Fatalf("expected available update 1.6.0-st.19, got %+v", info)
	}
	if info.AssetName != "mwPWDTT_windows-amd64-v1.6.0-st.19.zip" {
		t.Fatalf("unexpected AssetName: %q", info.AssetName)
	}
	if info.ChecksumsURL == "" {
		t.Fatalf("expected ChecksumsURL to be populated")
	}
}

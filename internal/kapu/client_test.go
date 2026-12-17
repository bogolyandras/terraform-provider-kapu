package kapu

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func fakeServer(t *testing.T, tokens *int32) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		id, secret, _ := r.BasicAuth()
		if id != "terraform" || secret != "s3cret" || r.FormValue("grant_type") != "client_credentials" || r.FormValue("scope") != "admin:config" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
			return
		}
		atomic.AddInt32(tokens, 1)
		_, _ = w.Write([]byte(`{"access_token":"tok","token_type":"Bearer","expires_in":600}`))
	})
	mux.HandleFunc("/admin/api/v1/clients/app", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case http.MethodGet:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found","message":"no such client"}`))
		case http.MethodPut:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("bad body: %v", err)
			}
			for _, banned := range []string{"id", "created_at", "client_secret"} {
				if _, ok := body[banned]; ok {
					t.Errorf("body must not contain %q", banned)
				}
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"app","name":"app","confidential":true,"scopes":["openid"],"grant_types":["authorization_code"],"redirect_uris":[],"post_logout_redirect_uris":[],"created_at":"2026-12-17T10:00:00Z","client_secret":"gen"}`))
		}
	})
	return httptest.NewServer(mux)
}

func TestClientFlow(t *testing.T) {
	var tokens int32
	srv := fakeServer(t, &tokens)
	defer srv.Close()
	c := New(srv.URL+"/", "", "terraform", "s3cret", nil)
	ctx := context.Background()

	if _, err := c.GetClient(ctx, "app"); !IsNotFound(err) {
		t.Fatalf("want not found, got %v", err)
	}
	out, created, err := c.PutClient(ctx, "app", OAuthClient{ID: "ignored", Confidential: true, Scopes: []string{"openid"}, RedirectURIs: []string{}, PostLogoutRedirectURIs: []string{}})
	if err != nil || !created || out.ClientSecret != "gen" {
		t.Fatalf("put: %v created=%v out=%+v", err, created, out)
	}
	if n := atomic.LoadInt32(&tokens); n != 1 {
		t.Fatalf("token should be cached, fetched %d times", n)
	}
}

func TestBadCredentials(t *testing.T) {
	var tokens int32
	srv := fakeServer(t, &tokens)
	defer srv.Close()
	c := New(srv.URL, "", "terraform", "wrong", nil)
	if _, err := c.GetClient(context.Background(), "app"); err == nil {
		t.Fatal("expected an error")
	}
}

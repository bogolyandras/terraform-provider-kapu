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

func TestPutResourceAlwaysSendsGroups(t *testing.T) {
	var got map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":600}`))
	})
	mux.HandleFunc("/admin/api/v1/resources/fa", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		// An older server answers without any groups fields.
		_, _ = w.Write([]byte(`{"id":"fa","name":"fa","audience":"https://a","scopes":["fa:login"],"roles":[{"name":"member","scopes":["fa:login"]}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(srv.URL, "", "terraform", "s", nil)

	out, err := c.PutResource(context.Background(), "fa", Resource{Audience: "https://a", Roles: []Role{{Name: "member"}}})
	if err != nil {
		t.Fatal(err)
	}
	if g, ok := got["groups"].([]any); !ok || len(g) != 0 {
		t.Fatalf("groups must be sent as [], got %#v", got["groups"])
	}
	role := got["roles"].([]any)[0].(map[string]any)
	for _, k := range []string{"scopes", "groups"} {
		if l, ok := role[k].([]any); !ok || len(l) != 0 {
			t.Fatalf("role %s must be sent as [], got %#v", k, role[k])
		}
	}
	if len(out.Groups) != 0 || len(out.Roles[0].Groups) != 0 {
		t.Fatalf("absent groups should decode as empty: %+v", out)
	}
}

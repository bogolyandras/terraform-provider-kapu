// Package kapu is a small client for the kapu-idp-go admin API (/admin/api/v1).
package kapu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const adminScope = "admin:config"

// Client talks to the admin API, authenticating with the client_credentials grant.
type Client struct {
	issuer       string
	adminURL     string
	clientID     string
	clientSecret string
	http         *http.Client

	mu     sync.Mutex
	token  string
	expiry time.Time
}

// New creates a Client. issuer is the IdP base URL (where /token lives); adminURL is the
// base URL of the admin API and defaults to issuer when empty.
func New(issuer, adminURL, clientID, clientSecret string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	issuer = strings.TrimRight(issuer, "/")
	adminURL = strings.TrimRight(adminURL, "/")
	if adminURL == "" {
		adminURL = issuer
	}
	return &Client{issuer: issuer, adminURL: adminURL, clientID: clientID, clientSecret: clientSecret, http: httpClient}
}

// APIError is an error response from the admin API.
type APIError struct {
	Status  int
	Code    string `json:"error"`
	Message string `json:"message"`
}

func (e *APIError) Error() string {
	return fmt.Sprintf("kapu API error (HTTP %d, %s): %s", e.Status, e.Code, e.Message)
}

// IsNotFound reports whether err is a 404 from the API.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

func (c *Client) accessToken(ctx context.Context, force bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !force && c.token != "" && time.Now().Before(c.expiry) {
		return c.token, nil
	}
	form := url.Values{"grant_type": {"client_credentials"}, "scope": {adminScope}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.issuer+"/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(url.QueryEscape(c.clientID), url.QueryEscape(c.clientSecret))
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("requesting access token: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var tr struct {
		AccessToken      string `json:"access_token"`
		ExpiresIn        int    `json:"expires_in"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &tr)
	if resp.StatusCode != http.StatusOK || tr.AccessToken == "" {
		return "", fmt.Errorf("token endpoint returned HTTP %d: %s %s", resp.StatusCode, tr.Error, tr.ErrorDescription)
	}
	if tr.ExpiresIn <= 0 {
		tr.ExpiresIn = 600
	}
	c.token = tr.AccessToken
	// Renew a little early so a token never expires mid-request.
	c.expiry = time.Now().Add(time.Duration(tr.ExpiresIn)*time.Second - 30*time.Second)
	return c.token, nil
}

// do performs an authenticated JSON request. in and out may be nil.
func (c *Client) do(ctx context.Context, method, path string, in, out any) (int, error) {
	var payload []byte
	if in != nil {
		var err error
		if payload, err = json.Marshal(in); err != nil {
			return 0, err
		}
	}
	for attempt := 0; ; attempt++ {
		token, err := c.accessToken(ctx, attempt > 0)
		if err != nil {
			return 0, err
		}
		var rdr io.Reader
		if payload != nil {
			rdr = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.adminURL+"/admin/api/v1"+path, rdr)
		if err != nil {
			return 0, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return 0, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()

		// A token can be rejected early (e.g. after key rotation): fetch a new one once.
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		if resp.StatusCode >= 400 {
			ae := &APIError{Status: resp.StatusCode}
			_ = json.Unmarshal(body, ae)
			if ae.Code == "" {
				ae.Code = http.StatusText(resp.StatusCode)
			}
			return resp.StatusCode, ae
		}
		if out != nil && len(body) > 0 {
			if err := json.Unmarshal(body, out); err != nil {
				return resp.StatusCode, fmt.Errorf("decoding response: %w", err)
			}
		}
		return resp.StatusCode, nil
	}
}

// OAuthClient is a registered OAuth client.
type OAuthClient struct {
	ID                     string   `json:"id,omitempty"`
	Name                   string   `json:"name,omitempty"`
	Confidential           bool     `json:"confidential"`
	Scopes                 []string `json:"scopes"`
	GrantTypes             []string `json:"grant_types,omitempty"`
	RedirectURIs           []string `json:"redirect_uris"`
	PostLogoutRedirectURIs []string `json:"post_logout_redirect_uris"`
	CreatedAt              string   `json:"created_at,omitempty"`
	ClientSecret           string   `json:"client_secret,omitempty"`
}

// PutClient creates or replaces a client. created is true for a 201.
func (c *Client) PutClient(ctx context.Context, id string, in OAuthClient) (out *OAuthClient, created bool, err error) {
	in.ID, in.CreatedAt, in.ClientSecret = "", "", ""
	out = &OAuthClient{}
	status, err := c.do(ctx, http.MethodPut, "/clients/"+url.PathEscape(id), in, out)
	if err != nil {
		return nil, false, err
	}
	return out, status == http.StatusCreated, nil
}

func (c *Client) GetClient(ctx context.Context, id string) (*OAuthClient, error) {
	out := &OAuthClient{}
	if _, err := c.do(ctx, http.MethodGet, "/clients/"+url.PathEscape(id), nil, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) DeleteClient(ctx context.Context, id string) error {
	_, err := c.do(ctx, http.MethodDelete, "/clients/"+url.PathEscape(id), nil, nil)
	return err
}

// Role is a named set of resource scopes.
type Role struct {
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
	Groups []string `json:"groups"`
}

// Resource is a protected resource (an API) with scopes, groups and roles.
type Resource struct {
	ID        string   `json:"id,omitempty"`
	Name      string   `json:"name,omitempty"`
	Audience  string   `json:"audience"`
	Builtin   bool     `json:"builtin,omitempty"`
	Scopes    []string `json:"scopes"`
	Groups    []string `json:"groups"`
	Roles     []Role   `json:"roles"`
	CreatedAt string   `json:"created_at,omitempty"`
}

// PutResource creates or replaces a resource. The body is the whole desired state: groups and
// role groups are always sent (as [] when empty), because omitting them clears them on the server.
func (c *Client) PutResource(ctx context.Context, id string, in Resource) (*Resource, error) {
	in.ID, in.CreatedAt, in.Builtin = "", "", false
	if in.Scopes == nil {
		in.Scopes = []string{}
	}
	if in.Groups == nil {
		in.Groups = []string{}
	}
	roles := make([]Role, len(in.Roles))
	for i, ro := range in.Roles {
		if ro.Scopes == nil {
			ro.Scopes = []string{}
		}
		if ro.Groups == nil {
			ro.Groups = []string{}
		}
		roles[i] = ro
	}
	in.Roles = roles
	out := &Resource{}
	if _, err := c.do(ctx, http.MethodPut, "/resources/"+url.PathEscape(id), in, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) GetResource(ctx context.Context, id string) (*Resource, error) {
	out := &Resource{}
	if _, err := c.do(ctx, http.MethodGet, "/resources/"+url.PathEscape(id), nil, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) DeleteResource(ctx context.Context, id string) error {
	_, err := c.do(ctx, http.MethodDelete, "/resources/"+url.PathEscape(id), nil, nil)
	return err
}

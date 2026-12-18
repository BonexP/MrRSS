package miniflux

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewClientNormalizesURLAndValidatesInput(t *testing.T) {
	tests := []struct {
		name, serverURL, apiKey, wantBase string
		wantErr                           bool
	}{
		{"root", "https://miniflux.example/", "secret", "https://miniflux.example/v1", false},
		{"already v1", "https://miniflux.example/v1/", "secret", "https://miniflux.example/v1", false},
		{"subpath", "https://example/mr/", "secret", "https://example/mr/v1", false},
		{"empty url", "", "secret", "", true},
		{"invalid scheme", "ftp://miniflux.example", "secret", "", true},
		{"missing key", "https://miniflux.example", " ", "", true},
		{"query rejected", "https://miniflux.example?x=1", "secret", "", true},
		{"empty query marker rejected", "https://miniflux.example/v1?", "secret", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClient(tt.serverURL, tt.apiKey)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if client.baseURL != tt.wantBase {
				t.Fatalf("baseURL = %q, want %q", client.baseURL, tt.wantBase)
			}
		})
	}
}

func TestClientMeAndFeeds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Auth-Token") != "secret-key" {
			t.Errorf("missing or wrong API key header")
		}
		switch r.URL.Path {
		case "/v1/me":
			fmt.Fprint(w, `{"id":7,"username":"admin"}`)
		case "/v1/feeds":
			fmt.Fprint(w, `[{"id":1,"title":"News","feed_url":"https://example.test/rss","site_url":"https://example.test","category":{"id":3,"title":"Tech"}}]`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "secret-key")
	if err != nil {
		t.Fatal(err)
	}
	user, err := client.Me(context.Background())
	if err != nil || user.ID != 7 || user.Username != "admin" {
		t.Fatalf("Me() = %+v, %v", user, err)
	}
	feeds, err := client.GetFeeds(context.Background())
	if err != nil || len(feeds) != 1 || feeds[0].FeedURL != "https://example.test/rss" || feeds[0].Category == nil || feeds[0].Category.Title != "Tech" {
		t.Fatalf("GetFeeds() = %+v, %v", feeds, err)
	}
}

func TestGetEntriesSendsFiltersAndParsesEntries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/entries" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("feed_id") != "42" || query.Get("limit") != "100" || query.Get("offset") != "20" {
			t.Errorf("unexpected pagination query: %v", query)
		}
		if got := query["status"]; len(got) != 2 || got[0] != "read" || got[1] != "unread" {
			t.Errorf("status filters = %v", got)
		}
		if query.Get("starred") != "true" || query.Get("order") != "published_at" || query.Get("direction") != "desc" {
			t.Errorf("unexpected filter query: %v", query)
		}
		fmt.Fprint(w, `{"total":2,"entries":[{"id":10,"feed_id":42,"title":"A","url":"https://example.test/a","content":"<p>A</p>","published_at":"2026-09-12T01:02:03Z","status":"read","starred":true}]}`)
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "key")
	if err != nil {
		t.Fatal(err)
	}
	starred := true
	result, err := client.GetEntries(context.Background(), EntryFilter{
		FeedID:    42,
		Statuses:  []string{"read", "unread"},
		Starred:   &starred,
		Limit:     100,
		Offset:    20,
		Order:     "published_at",
		Direction: "desc",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 2 || len(result.Entries) != 1 || result.Entries[0].ID != 10 || !result.Entries[0].Starred {
		t.Fatalf("unexpected entries response: %+v", result)
	}
	wantTime := time.Date(2026, 9, 12, 1, 2, 3, 0, time.UTC)
	if !result.Entries[0].PublishedAt.Equal(wantTime) {
		t.Fatalf("published_at = %v, want %v", result.Entries[0].PublishedAt, wantTime)
	}
}

func TestUpdateEntriesAndBookmarkAcceptNoContent(t *testing.T) {
	var updated struct {
		EntryIDs []int64 `json:"entry_ids"`
		Status   string  `json:"status"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/v1/entries":
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &updated); err != nil {
				t.Errorf("decode update body: %v", err)
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && r.URL.Path == "/v1/entries/9/bookmark":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "key")
	if err != nil {
		t.Fatal(err)
	}
	if err := client.UpdateEntries(context.Background(), []int64{3, 4}, "read"); err != nil {
		t.Fatal(err)
	}
	if updated.Status != "read" || len(updated.EntryIDs) != 2 || updated.EntryIDs[0] != 3 || updated.EntryIDs[1] != 4 {
		t.Fatalf("unexpected update payload: %+v", updated)
	}
	if err := client.ToggleBookmark(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
}

func TestClientReturnsAPIErrorWithoutKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error_message":"bad token"}`)
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "do-not-leak")
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Me(context.Background())
	if err == nil || !strings.Contains(err.Error(), "status 401") || !strings.Contains(err.Error(), "bad token") {
		t.Fatalf("expected API error, got %v", err)
	}
	if strings.Contains(err.Error(), "do-not-leak") {
		t.Fatal("API key leaked into error")
	}
}

func TestClientRejectsOversizedResponse(t *testing.T) {
	old := maxResponseSize
	maxResponseSize = 128
	defer func() { maxResponseSize = old }()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, strings.Repeat("x", maxResponseSize+1))
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "key")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Me(context.Background()); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected oversized response error, got %v", err)
	}
}

func TestClientRejectsEmptyDecodedResponses(t *testing.T) {
	for _, status := range []int{http.StatusNoContent, http.StatusOK} {
		t.Run(fmt.Sprintf("status %d", status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/entries/1" {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				w.WriteHeader(status)
			}))
			defer server.Close()

			client, err := NewClient(server.URL, "key")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.GetEntry(context.Background(), 1); err == nil || !strings.Contains(err.Error(), "empty Miniflux response") {
				t.Fatalf("expected empty response error, got %v", err)
			}
		})
	}
}

func TestClientRejectsCrossOriginRedirect(t *testing.T) {
	received := make(chan string, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case received <- r.Header.Get("X-Auth-Token"):
		default:
		}
		fmt.Fprint(w, `{"id":9,"username":"remote"}`)
	}))
	defer target.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusFound)
	}))
	defer origin.Close()

	client, err := NewClient(origin.URL, "secret-key")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Me(context.Background()); err == nil || !strings.Contains(err.Error(), "cross-origin") {
		t.Fatalf("expected cross-origin redirect error, got %v", err)
	}
	select {
	case token := <-received:
		if token != "" {
			t.Fatal("cross-origin redirect received the API key")
		}
		t.Fatal("cross-origin redirect was followed")
	default:
	}
}

func TestClientFollowsSameOriginRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Auth-Token") != "secret-key" {
			t.Error("missing API key on redirected request")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/me":
			http.Redirect(w, r, "/v1/me/final", http.StatusFound)
		case "/v1/me/final":
			fmt.Fprint(w, `{"id":8,"username":"reader"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "secret-key")
	if err != nil {
		t.Fatal(err)
	}
	user, err := client.Me(context.Background())
	if err != nil || user.ID != 8 {
		t.Fatalf("Me() after same-origin redirect = %+v, %v", user, err)
	}
}

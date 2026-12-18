package freshrss

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewClientUsesFreshRSSGoogleReaderRoot(t *testing.T) {
	client := NewClient("https://freshrss.example.com/", "user", "password")
	if client.baseURL != "https://freshrss.example.com/api/greader.php" {
		t.Fatalf("baseURL = %q", client.baseURL)
	}
}

func TestGoogleReaderUpdatedTimeSupportsSecondsAndMilliseconds(t *testing.T) {
	if got := googleReaderUpdatedTime(1_710_000_300).Unix(); got != 1_710_000_300 {
		t.Fatalf("seconds timestamp = %d", got)
	}
	if got := googleReaderUpdatedTime(1_710_000_300_000).Unix(); got != 1_710_000_300 {
		t.Fatalf("milliseconds timestamp = %d", got)
	}
}

func TestFreshRSSStreamContentsRetainsOriginalEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/greader.php/reader/api/0/stream/contents/feed/42" || r.Header.Get("Authorization") != "GoogleLogin auth=auth-token" {
			t.Errorf("unexpected FreshRSS request: %s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`{"items":[],"continuation":"next"}`))
	}))
	defer server.Close()
	client := NewClient(server.URL, "user", "password")
	defer client.httpClient.CloseIdleConnections()
	client.authToken = "auth-token"
	result, err := client.GetStreamContents(context.Background(), "feed/42", nil, 100, "")
	if err != nil || result == nil || result.Continuation != "next" {
		t.Fatalf("unexpected FreshRSS result: %+v, %v", result, err)
	}
}

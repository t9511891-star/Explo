package discovery

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"explo/src/util"
)

func TestPreferredEnglishAlias(t *testing.T) {
	aliases := []mbAlias{
		{Name: "最低界隈", Locale: "ja", Type: "Official"},
		{Name: "Saitei Kaiwai", Locale: "ja", Type: "Transliteration"},
		{Name: "Lowest Neighborhood", Locale: "en", Type: "Translated"},
	}
	if got := preferredEnglishAlias(aliases, "最低界隈"); got != "Lowest Neighborhood" {
		t.Fatalf("preferredEnglishAlias() = %q, want %q", got, "Lowest Neighborhood")
	}
}

func TestPreferredEnglishAliasIgnoresUntranslatedAliases(t *testing.T) {
	aliases := []mbAlias{
		{Name: "Saitei Kaiwai", Locale: "ja", Type: "Transliteration"},
		{Name: "さいてい界隈", Locale: "ja", Type: "Official"},
	}
	if got := preferredEnglishAlias(aliases, "最低界隈"); got != "" {
		t.Fatalf("preferredEnglishAlias() = %q, want empty", got)
	}
}

func TestIsLatinScript(t *testing.T) {
	if !isLatinScript("Saitei Kaiwai") {
		t.Fatal("expected romanised text to be Latin script")
	}
	if isLatinScript("最低界隈") {
		t.Fatal("expected Japanese text not to be Latin script")
	}
}


func TestMusicBrainzRequestRetriesTemporary503(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("User-Agent") != "Explo/test ( https://github.com/t9511891-star/Explo )" {
			t.Errorf("unexpected User-Agent: %q", r.Header.Get("User-Agent"))
		}
		if calls < 2 { http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable); return }
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"artists":[]}`))
	}))
	defer server.Close()

	var delays []time.Duration
	body, err := makeMusicBrainzRequestWithRetry(
		context.Background(),
		&util.HttpClient{Client: server.Client(), UserAgent: "Explo/test ( https://github.com/t9511891-star/Explo )"},
		server.URL,
		func(context.Context) error { return nil },
		func(_ context.Context, delay time.Duration) error { delays = append(delays, delay); return nil },
	)
	if err != nil { t.Fatalf("request should recover after temporary 503s: %v", err) }
	if string(body) != `{"artists":[]}` { t.Fatalf("unexpected response body: %s", body) }
	if calls != 2 { t.Fatalf("got %d requests, want 2", calls) }
	if len(delays) != 1 || delays[0] != 15*time.Second {
		t.Fatalf("unexpected retry delays: %#v", delays)
	}
}

func TestMusicBrainzRetryAfterHeaderIsRespected(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 { w.Header().Set("Retry-After", "20"); http.Error(w, "busy", http.StatusServiceUnavailable); return }
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	var delays []time.Duration
	_, err := makeMusicBrainzRequestWithRetry(
		context.Background(),
		&util.HttpClient{Client: server.Client(), UserAgent: "Explo/test"},
		server.URL,
		func(context.Context) error { return nil },
		func(_ context.Context, delay time.Duration) error { delays = append(delays, delay); return nil },
	)
	if err != nil { t.Fatal(err) }
	if len(delays) != 1 || delays[0] != 20*time.Second {
		t.Fatalf("Retry-After was not respected: %#v", delays)
	}
}


func TestMusicBrainzGlobalRequestIntervalIsOnePointFiveSeconds(t *testing.T) {
	if musicBrainzRequestInterval != 1500*time.Millisecond {
		t.Fatalf("MusicBrainz request interval = %s, want 1.5s", musicBrainzRequestInterval)
	}
}

func TestMusicBrainzResponseCacheCopiesBodiesAndExpires(t *testing.T) {
	musicBrainzRequestMu.Lock()
	defer musicBrainzRequestMu.Unlock()
	oldCache, oldOrder := musicBrainzResponseCache, musicBrainzCacheOrder
	musicBrainzResponseCache = make(map[string]musicBrainzCacheEntry)
	musicBrainzCacheOrder = nil
	defer func() { musicBrainzResponseCache, musicBrainzCacheOrder = oldCache, oldOrder }()

	now := time.Now()
	original := []byte("response")
	cacheMusicBrainzResponse("https://musicbrainz.test/ws/2/artist/?query=a", original, now)
	original[0] = 'X'
	got, ok := cachedMusicBrainzResponse("https://musicbrainz.test/ws/2/artist/?query=a", now.Add(time.Second))
	if !ok || string(got) != "response" { t.Fatalf("cached response was not isolated from caller mutation: %q, %v", got, ok) }
	got[0] = 'Y'
	again, ok := cachedMusicBrainzResponse("https://musicbrainz.test/ws/2/artist/?query=a", now.Add(2*time.Second))
	if !ok || string(again) != "response" { t.Fatalf("cache returned a mutable backing slice: %q, %v", again, ok) }
	if _, ok := cachedMusicBrainzResponse("https://musicbrainz.test/ws/2/artist/?query=a", now.Add(musicBrainzCacheTTL+time.Second)); ok {
		t.Fatal("expired response should not be returned")
	}
}

func TestMusicBrainzResponseCacheIsBounded(t *testing.T) {
	musicBrainzRequestMu.Lock()
	defer musicBrainzRequestMu.Unlock()
	oldCache, oldOrder := musicBrainzResponseCache, musicBrainzCacheOrder
	musicBrainzResponseCache = make(map[string]musicBrainzCacheEntry)
	musicBrainzCacheOrder = nil
	defer func() { musicBrainzResponseCache, musicBrainzCacheOrder = oldCache, oldOrder }()
	for i := 0; i <= musicBrainzCacheMaxEntries; i++ {
		cacheMusicBrainzResponse(fmt.Sprintf("https://musicbrainz.test/%d", i), []byte("ok"), time.Now())
	}
	if len(musicBrainzResponseCache) != musicBrainzCacheMaxEntries {
		t.Fatalf("cache has %d entries, want bounded size %d", len(musicBrainzResponseCache), musicBrainzCacheMaxEntries)
	}
	if _, ok := cachedMusicBrainzResponse("https://musicbrainz.test/0", time.Now()); ok {
		t.Fatal("oldest cache entry should have been evicted")
	}
}


func TestMusicBrainzRetryDelayUsesConservativeProviderBackoff(t *testing.T) {
	cases := []struct { status int; want time.Duration }{
		{http.StatusTooManyRequests, 30 * time.Second},
		{http.StatusServiceUnavailable, 15 * time.Second},
		{http.StatusBadGateway, 5 * time.Second},
		{http.StatusGatewayTimeout, 5 * time.Second},
	}
	for _, tc := range cases {
		if got := musicBrainzRetryDelay(tc.status); got != tc.want {
			t.Errorf("retry delay for HTTP %d = %s, want %s", tc.status, got, tc.want)
		}
	}
}

func TestMusicBrainzStatusFromError(t *testing.T) {
	if got := musicBrainzStatusFromError(fmt.Errorf("MusicBrainz returned HTTP 503 from endpoint")); got != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", got)
	}
	if got := musicBrainzStatusFromError(fmt.Errorf("context canceled")); got != 0 {
		t.Fatalf("non-provider error produced status %d", got)
	}
}


func TestMusicBrainzCircuitBreakerSkipsOutboundRequestsDuringCooldown(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("unexpected"))
	}))
	defer server.Close()

	musicBrainzRequestMu.Lock()
	oldUntil, oldStatus := musicBrainzCooldownUntil, musicBrainzCooldownStatus
	oldLastRequest := musicBrainzLastRequest
	musicBrainzCooldownUntil = time.Now().Add(30 * time.Second)
	musicBrainzCooldownStatus = http.StatusServiceUnavailable
	musicBrainzLastRequest = time.Time{}
	musicBrainzRequestMu.Unlock()
	defer func() {
		musicBrainzRequestMu.Lock()
		musicBrainzCooldownUntil, musicBrainzCooldownStatus = oldUntil, oldStatus
		musicBrainzLastRequest = oldLastRequest
		musicBrainzRequestMu.Unlock()
	}()

	_, err := makeMusicBrainzRequest(context.Background(),
		&util.HttpClient{Client: server.Client(), UserAgent: "Explo/test"}, server.URL)
	if err == nil || !strings.Contains(err.Error(), "cooling down") {
		t.Fatalf("expected circuit-breaker error, got %v", err)
	}
	if calls != 0 {
		t.Fatalf("circuit breaker allowed %d outbound requests during cooldown", calls)
	}
}

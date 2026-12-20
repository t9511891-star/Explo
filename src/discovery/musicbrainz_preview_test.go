package discovery

import (\n\t"context"\n\t"net/http"\n\t"net/http/httptest"\n\t"testing"\n\t"time"\n\n\t"explo/src/util"\n)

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
		if calls < 3 { http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable); return }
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
	if calls != 3 { t.Fatalf("got %d requests, want 3", calls) }
	if len(delays) != 2 || delays[0] != 2*time.Second || delays[1] != 4*time.Second {
		t.Fatalf("unexpected retry delays: %#v", delays)
	}
}

func TestMusicBrainzRetryAfterHeaderIsRespected(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 { w.Header().Set("Retry-After", "7"); http.Error(w, "busy", http.StatusServiceUnavailable); return }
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
	if len(delays) != 1 || delays[0] != 7*time.Second {
		t.Fatalf("Retry-After was not respected: %#v", delays)
	}
}

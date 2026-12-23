package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"explo/src/util"
)

// ArtistCreditCandidate is a complete, read-only MusicBrainz-verified
// interpretation of an artist credit. JoinPhrases preserves the source
// punctuation between adjacent credited artists.
type ArtistCreditCandidate struct {
	Artists       []ArtistCreditMember `json:"artists"`
	Original      string               `json:"original"`
	ExactMatch    bool                 `json:"exact_match"`
	Verified      bool                 `json:"verified"`
	Evidence      string               `json:"evidence"`
}

type ArtistCreditMember struct {
	Name       string `json:"name"`
	MBID       string `json:"mbid"`
	SortName   string `json:"sort_name,omitempty"`
	JoinPhrase string `json:"join_phrase,omitempty"`
	Role       string `json:"role"`
}

// A plus sign is a collaboration delimiter only when surrounded by spaces.
// This preserves artist names containing compact suffixes such as "Aiobahn +81".
var artistCreditDelimiter = regexp.MustCompile(`(?i)\s+(?:feat(?:uring)?\.?|ft\.?|with|w/)\s+|(?:\s*(?:&|,|×)\s*|\s+\+\s+|\s+(?:and|x|vs\.?|versus)\s+)`)

type artistCreditLookupResponse struct {
	Artists []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		SortName string `json:"sort-name"`
		Score    int    `json:"score"`
	} `json:"artists"`
}

// EnumerateMusicBrainzArtistCredit returns every complete contiguous
// segmentation for which every artist name has an exact MusicBrainz match.
// Provider errors invalidate the whole research result: callers must not
// display a partial list as if it were exhaustive.
func EnumerateMusicBrainzArtistCredit(ctx context.Context, client *util.HttpClient, credit string) ([]ArtistCreditCandidate, bool, string) {
	if client == nil {
		return nil, false, "a MusicBrainz client is required"
	}
	return enumerateArtistCreditWithLookup(ctx, credit, func(ctx context.Context, name string) (*ArtistCreditMember, error) {
		return lookupMusicBrainzArtist(ctx, client, name)
	})
}

func enumerateArtistCreditWithLookup(ctx context.Context, credit string, lookupArtist func(context.Context, string) (*ArtistCreditMember, error)) ([]ArtistCreditCandidate, bool, string) {
	credit = strings.TrimSpace(credit)
	if credit == "" || lookupArtist == nil {
		return nil, false, "an artist credit and MusicBrainz lookup are required"
	}

	type token struct { text, separator string }
	var tokens []token
	// Separators are retained verbatim, so the resulting credit can be
	// reconstructed without normalizing punctuation or whitespace.
	matches := artistCreditDelimiter.FindAllStringIndex(credit, -1)
	if len(matches) == 0 {
		member, err := lookupArtist(ctx, credit)
		if err != nil { return nil, false, "MusicBrainz artist research is incomplete: " + err.Error() }
		if member == nil { return nil, true, "MusicBrainz did not verify the complete artist credit" }
		return []ArtistCreditCandidate{{Original: credit, ExactMatch: true, Verified: true, Evidence: "Exact complete artist-name match in MusicBrainz", Artists: []ArtistCreditMember{*member}}}, true, ""
	}
	last := 0
	for _, match := range matches {
		tokens = append(tokens, token{text: strings.TrimSpace(credit[last:match[0]]), separator: credit[match[0]:match[1]]})
		last = match[1]
	}
	tokens = append(tokens, token{text: strings.TrimSpace(credit[last:]), separator: ""})
	for _, item := range tokens {
		if item.text == "" { return nil, false, "artist credit contains an empty segment" }
	}

	// Artist-credit research must stay bounded even for malformed or unusually
	// punctuated tags. Six segments require at most 21 contiguous-span queries.
	const maxArtistCreditSegments = 6
	const maxArtistCreditLookups = 24
	if len(tokens) > maxArtistCreditSegments {
		return nil, false, fmt.Sprintf("artist credit has %d segments; the safe automatic limit is %d. Narrow the credit manually instead of issuing a large lookup burst", len(tokens), maxArtistCreditSegments)
	}
	lookups := make(map[string]*ArtistCreditMember)
	lookupCount := 0
	lookup := func(name string) (*ArtistCreditMember, error) {
		key := normalizeMBText(name)
		if member, ok := lookups[key]; ok { return member, nil }
		lookupCount++
		if lookupCount > maxArtistCreditLookups { return nil, errors.New("artist credit exceeded the safe MusicBrainz lookup budget") }
		member, err := lookupArtist(ctx, name)
		if err != nil { return nil, err }
		lookups[key] = member
		return member, nil
	}

	// Check the complete joined credit first. It remains a valid one-artist
	// interpretation even when its punctuation resembles a collaboration.
	whole, err := lookup(credit)
	if err != nil { return nil, false, "MusicBrainz artist research is incomplete: " + err.Error() }
	var candidates []ArtistCreditCandidate
	if whole != nil {
		member := *whole
		member.Role = "primary"
		candidates = append(candidates, ArtistCreditCandidate{Original: credit, ExactMatch: true, Verified: true, Evidence: "Exact complete artist-name match in MusicBrainz", Artists: []ArtistCreditMember{member}})
	}

	// Enumerate only within the strict segment/lookup budget above. This retains
	// alternate contiguous groupings for ordinary credits without allowing a
	// single malformed tag to monopolize the global MusicBrainz queue.
	const maxPartitions = 64
	partitions := 0
	var enumerate func(int, []ArtistCreditMember) error
	enumerate = func(start int, prefix []ArtistCreditMember) error {
		if start == len(tokens) {
			partitions++
			if partitions > maxPartitions { return errors.New("artist credit has too many possible segmentations; narrow it manually") }
			if len(prefix) < 2 { return nil }
			copyMembers := append([]ArtistCreditMember(nil), prefix...)
			for i := range copyMembers {
				if i == 0 { copyMembers[i].Role = "primary" } else if strings.Contains(strings.ToLower(copyMembers[i-1].JoinPhrase), "feat") || strings.Contains(strings.ToLower(copyMembers[i-1].JoinPhrase), "with") { copyMembers[i].Role = "featured" } else { copyMembers[i].Role = "contributor" }
			}
			candidates = append(candidates, ArtistCreditCandidate{
				Original: credit, Verified: true,
				Evidence: fmt.Sprintf("All %d contiguous artist segments independently matched exact MusicBrainz artist names", len(copyMembers)),
				Artists: copyMembers,
			})
			return nil
		}
		for end := start + 1; end <= len(tokens); end++ {
			name := tokens[start].text
			for i := start + 1; i < end; i++ { name += tokens[i-1].separator + tokens[i].text }
			member, lookupErr := lookup(name)
			if lookupErr != nil { return lookupErr }
			if member == nil { continue }
			member.JoinPhrase = ""
			if end < len(tokens) { member.JoinPhrase = tokens[end-1].separator }
			next := append(append([]ArtistCreditMember(nil), prefix...), *member)
			if err := enumerate(end, next); err != nil { return err }
		}
		return nil
	}
	if err := enumerate(0, nil); err != nil {
		return nil, false, "MusicBrainz artist research is incomplete: " + err.Error()
	}

	// Deduplicate by ordered MBIDs, then rank exact whole-credit match first,
	// followed by complete alternatives with fewer segments.
	seen := map[string]bool{}
	unique := candidates[:0]
	for _, candidate := range candidates {
		ids := make([]string, len(candidate.Artists))
		for i, artist := range candidate.Artists { ids[i] = strings.ToLower(artist.MBID) }
		key := strings.Join(ids, "|")
		if seen[key] { continue }
		seen[key] = true
		unique = append(unique, candidate)
	}
	sort.SliceStable(unique, func(i, j int) bool {
		if unique[i].ExactMatch != unique[j].ExactMatch { return unique[i].ExactMatch }
		return len(unique[i].Artists) < len(unique[j].Artists)
	})
	if len(unique) == 0 {
		return []ArtistCreditCandidate{}, true, "MusicBrainz did not verify a complete artist-credit segmentation"
	}
	return unique, true, ""
}

func lookupMusicBrainzArtist(ctx context.Context, client *util.HttpClient, name string) (*ArtistCreditMember, error) {
	name = strings.TrimSpace(name)
	if name == "" { return nil, nil }
	query := url.QueryEscape(`artist:"` + name + `"`)
	endpoint := "https://musicbrainz.org/ws/2/artist/?query=" + query + "&fmt=json&limit=10"

	// Artist lookups use the same global 1.5-second queue and response cache
	// as release and recording requests; no feature-specific pacing lock.
	key := normalizeMBText(name)
	body, err := makeMusicBrainzRequest(ctx, client, endpoint)
	if err != nil { return nil, err }
	var response artistCreditLookupResponse
	if err := json.Unmarshal(body, &response); err != nil { return nil, err }
	for _, result := range response.Artists {
		if normalizeMBText(result.Name) != key || result.ID == "" { continue }
		return &ArtistCreditMember{Name: result.Name, MBID: result.ID, SortName: result.SortName}, nil
	}
	return nil, nil
}

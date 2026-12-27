package catalog

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

type SimilarTrackQuery struct {
	Title      string
	Artist     string
	MainArtist string
	Artists    []string
	Album      string
	DurationMS int64
}

type PotentialTrackMatch struct {
	SelectedTitle        string  `json:"selectedTitle"`
	SelectedArtist       string  `json:"selectedArtist"`
	SelectedAlbum        string  `json:"selectedAlbum,omitempty"`
	SelectedDurationMS   int64   `json:"selectedDurationMs,omitempty"`
	ExistingTrackID      int64   `json:"existingTrackId"`
	ExistingTitle        string  `json:"existingTitle"`
	ExistingArtist       string  `json:"existingArtist"`
	ExistingAlbum        string  `json:"existingAlbum,omitempty"`
	ExistingDurationMS   int64   `json:"existingDurationMs,omitempty"`
	ExistingRelativePath string  `json:"existingRelativePath,omitempty"`
	Similarity           float64 `json:"similarity"`
	Confidence           string  `json:"confidence"`
	Reason               string  `json:"reason"`
}

type similarTrackCandidate struct {
	ID         int64
	Title      string
	Artist     string
	MainArtist string
	Album      string
	DurationMS int64
	Path       string
}

// FindPotentialMatches compares selected search results with the authenticated
// tenant's indexed library. It only reports candidates; it never changes files
// or catalogue records.
func FindPotentialMatches(ctx context.Context, db *sql.DB, selected []SimilarTrackQuery) ([]PotentialTrackMatch, error) {
	if db == nil {
		return nil, fmt.Errorf("music catalogue database is unavailable")
	}
	matches := make([]PotentialTrackMatch, 0)
	for _, track := range selected {
		title := normalizeName(track.Title)
		if title == "" {
			continue
		}
		artist := strings.TrimSpace(track.MainArtist)
		if artist == "" {
			artist = strings.TrimSpace(track.Artist)
		}
		artist = normalizeName(artist)
		artistLike := "%" + artist + "%"
		titleLike := "%" + title + "%"

		query := `SELECT t.track_id, t.title, t.artist_credit, COALESCE(ma.name, ''), COALESCE(al.title, ''), t.duration_ms, t.relative_path
			FROM music_tracks t
			LEFT JOIN music_artists ma ON ma.artist_id = t.main_artist_id
			LEFT JOIN music_albums al ON al.album_id = t.album_id
			WHERE t.is_missing = 0
			  AND (t.normalized_title LIKE ? OR ? LIKE CONCAT('%', t.normalized_title, '%')
			       OR (? <> '' AND (LOWER(COALESCE(ma.name, '')) LIKE ? OR LOWER(t.artist_credit) LIKE ?)))`
		args := []any{titleLike, title, artist, artistLike, artistLike}
		if track.DurationMS > 0 {
			minimum := track.DurationMS * 80 / 100
			maximum := track.DurationMS * 120 / 100
			query += " AND (t.normalized_title = ? OR t.duration_ms = 0 OR t.duration_ms BETWEEN ? AND ?)"
			args = append(args, title, minimum, maximum)
		}
		query += " ORDER BY CASE WHEN t.normalized_title = ? THEN 0 ELSE 1 END, t.track_id DESC LIMIT 200"
		args = append(args, title)

		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("query possible library matches: %w", err)
		}
		candidates := make([]PotentialTrackMatch, 0)
		for rows.Next() {
			var candidate similarTrackCandidate
			if err := rows.Scan(&candidate.ID, &candidate.Title, &candidate.Artist, &candidate.MainArtist, &candidate.Album, &candidate.DurationMS, &candidate.Path); err != nil {
				if closeErr := rows.Close(); closeErr != nil {
					return nil, fmt.Errorf("read possible library match: %w (also failed to close rows: %v)", err, closeErr)
				}
				return nil, fmt.Errorf("read possible library match: %w", err)
			}
			similarity, reason, relevant := compareSimilarTrack(track, candidate)
			if !relevant {
				continue
			}
			confidence := "Possible"
			if similarity >= 0.88 {
				confidence = "High"
			} else if similarity >= 0.74 {
				confidence = "Medium"
			}
			candidates = append(candidates, PotentialTrackMatch{
				SelectedTitle: track.Title, SelectedArtist: track.Artist, SelectedAlbum: track.Album,
				SelectedDurationMS: track.DurationMS, ExistingTrackID: candidate.ID,
				ExistingTitle: candidate.Title, ExistingArtist: candidate.Artist,
				ExistingAlbum: candidate.Album, ExistingDurationMS: candidate.DurationMS,
				ExistingRelativePath: candidate.Path, Similarity: similarity,
				Confidence: confidence, Reason: reason,
			})
		}
		if err := rows.Err(); err != nil {
			if closeErr := rows.Close(); closeErr != nil {
				return nil, fmt.Errorf("iterate possible library matches: %w (also failed to close rows: %v)", err, closeErr)
			}
			return nil, fmt.Errorf("iterate possible library matches: %w", err)
		}
		if err := rows.Close(); err != nil {
			return nil, fmt.Errorf("close possible library matches: %w", err)
		}
		sort.Slice(candidates, func(i, j int) bool {
			if candidates[i].Similarity == candidates[j].Similarity {
				return candidates[i].ExistingTrackID < candidates[j].ExistingTrackID
			}
			return candidates[i].Similarity > candidates[j].Similarity
		})
		if len(candidates) > 3 {
			candidates = candidates[:3]
		}
		matches = append(matches, candidates...)
		if len(matches) >= 25 {
			return matches[:25], nil
		}
	}
	return matches, nil
}

// FindExactTrackMatches identifies tracks already present in the tenant catalogue
// using the same normalized title and primary-artist identity used by the scanner.
// It intentionally ignores album, duration and curation partition.
func FindExactTrackMatches(ctx context.Context, db *sql.DB, selected []SimilarTrackQuery) (map[string]bool, error) {
	if db == nil {
		return nil, fmt.Errorf("music catalogue database is unavailable")
	}
	matches := make(map[string]bool)
	byTitle := make(map[string][]SimilarTrackQuery)
	titles := make([]string, 0)
	for _, track := range selected {
		title := normalizeName(track.Title)
		if title == "" {
			continue
		}
		if _, exists := byTitle[title]; !exists {
			titles = append(titles, title)
		}
		byTitle[title] = append(byTitle[title], track)
	}
	for start := 0; start < len(titles); start += 200 {
		end := min(start+200, len(titles))
		batch := titles[start:end]
		placeholders := strings.TrimRight(strings.Repeat("?,", len(batch)), ",")
		args := make([]any, len(batch))
		for i, title := range batch {
			args[i] = title
		}
		query := `SELECT t.normalized_title, COALESCE(a.normalized_name, ''), t.artist_credit
			FROM music_tracks t
			LEFT JOIN music_artists a ON a.artist_id = t.main_artist_id
			WHERE t.is_missing = 0 AND t.normalized_title IN (` + placeholders + `)`
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("query exact existing library tracks: %w", err)
		}
		for rows.Next() {
			var title, mainArtist, artistCredit string
			if err := rows.Scan(&title, &mainArtist, &artistCredit); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("read exact existing library track: %w", err)
			}
			for _, track := range byTitle[title] {
				selectedMain := normalizeName(track.MainArtist)
				if selectedMain == "" {
					selectedMain = normalizeName(track.Artist)
				}
				existingMain := normalizeName(mainArtist)
				existingCredit := normalizeName(artistCredit)
				if selectedMain != "" && (selectedMain == existingMain || selectedMain == existingCredit || normalizeName(track.Artist) == existingCredit) {
					matches[normalizeName(track.Title)+"\x00"+normalizeName(track.Artist)] = true
				}
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("iterate exact existing library tracks: %w", err)
		}
		if err := rows.Close(); err != nil {
			return nil, fmt.Errorf("close exact existing library tracks: %w", err)
		}
	}
	return matches, nil
}

func compareSimilarTrack(selected SimilarTrackQuery, existing similarTrackCandidate) (float64, string, bool) {
	selectedTitle := normalizeName(selected.Title)
	existingTitle := normalizeName(existing.Title)
	titleScore := textSimilarity(selectedTitle, existingTitle)
	if titleScore < 0.55 {
		return 0, "", false
	}

	selectedArtist := normalizeName(selected.MainArtist)
	if selectedArtist == "" {
		selectedArtist = normalizeName(selected.Artist)
	}
	existingMainArtist := normalizeName(existing.MainArtist)
	existingCredit := normalizeName(existing.Artist)
	artistScore := 0.0
	if selectedArtist != "" && (selectedArtist == existingMainArtist || selectedArtist == existingCredit) {
		artistScore = 1
	} else if selectedArtist != "" && (strings.Contains(existingCredit, selectedArtist) || (existingMainArtist != "" && strings.Contains(selectedArtist, existingMainArtist))) {
		artistScore = 0.85
	} else {
		for _, name := range selected.Artists {
			normalized := normalizeName(name)
			if normalized != "" && (normalized == existingMainArtist || strings.Contains(existingCredit, normalized)) {
				artistScore = 0.85
				break
			}
		}
	}
	if artistScore < 0.6 && titleScore < 0.9 {
		return 0, "", false
	}

	durationScore := 0.5
	durationReason := "duration unavailable"
	if selected.DurationMS > 0 && existing.DurationMS > 0 {
		difference := selected.DurationMS - existing.DurationMS
		if difference < 0 {
			difference = -difference
		}
		ratio := float64(difference) / float64(max(selected.DurationMS, existing.DurationMS))
		switch {
		case ratio <= 0.03:
			durationScore, durationReason = 1, "duration nearly identical"
		case ratio <= 0.10:
			durationScore, durationReason = 0.8, "duration very close"
		case ratio <= 0.20:
			durationScore, durationReason = 0.5, "duration broadly similar"
		default:
			durationScore, durationReason = 0, "duration differs"
		}
	}
	score := titleScore*0.6 + artistScore*0.3 + durationScore*0.1
	titleReason := "similar title"
	if titleScore >= 0.99 {
		titleReason = "matching title"
	} else if strings.Contains(selectedTitle, existingTitle) || strings.Contains(existingTitle, selectedTitle) {
		titleReason = "one title contains the other"
	}
	artistReason := "artist credit differs"
	if artistScore >= 0.99 {
		artistReason = "matching artist"
	} else if artistScore > 0 {
		artistReason = "artist credit overlaps"
	}
	reason := titleReason + "; " + artistReason + "; " + durationReason
	return score, reason, score >= 0.68
}

func textSimilarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	shorter, longer := a, b
	if len([]rune(shorter)) > len([]rune(longer)) {
		shorter, longer = longer, shorter
	}
	if len([]rune(shorter)) >= 5 && strings.Contains(longer, shorter) {
		return 0.78 + 0.2*float64(len([]rune(shorter)))/float64(len([]rune(longer)))
	}
	ar, br := []rune(a), []rune(b)
	previous := make([]int, len(br)+1)
	for j := range previous {
		previous[j] = j
	}
	for i, ra := range ar {
		current := make([]int, len(br)+1)
		current[0] = i + 1
		for j, rb := range br {
			cost := 1
			if ra == rb {
				cost = 0
			}
			current[j+1] = min(current[j]+1, previous[j+1]+1, previous[j]+cost)
		}
		previous = current
	}
	distance := previous[len(br)]
	longest := max(len(ar), len(br))
	return 1 - float64(distance)/float64(longest)
}

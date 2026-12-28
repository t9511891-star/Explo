package catalog

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

type SimilarTrackQuery struct {
	Title          string
	AlternateTitles []string
	Artist         string
	MainArtist     string
	Artists        []string
	Album          string
	DurationMS     int64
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
	MatchedByAlternateTitle bool `json:"matchedByAlternateTitle,omitempty"`
	MatchedByKanaRomanization bool `json:"-"`
	MatchedByStrongArtist bool `json:"-"`
}

type similarTrackCandidate struct {
	ID         int64
	Title           string
	TitleOriginal   string
	TitleTranslated string
	TitleRomanized  string
	Artist          string
	MainArtist      string
	Album           string
	DurationMS      int64
	Path            string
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
		selectedTitles := normalizedTitleVariants(track.Title, track.AlternateTitles)
		if len(selectedTitles) == 0 {
			continue
		}
		rawSelectedTitles := rawTitleVariants(track.Title, track.AlternateTitles)
		artist := strings.TrimSpace(track.MainArtist)
		if artist == "" {
			artist = strings.TrimSpace(track.Artist)
		}
		// Numeric suffixes such as the YouTube Music channel qualifier in
		// "tuki.(17)" are not part of the artist identity. Strip them before
		// candidate retrieval as well as similarity scoring; otherwise a
		// kana/romanised title candidate can be filtered out by SQL before the
		// comparison code ever sees it (especially when duration is absent).
		artist = normalizeName(stripNumericArtistQualifier(artist))
		artistLike := "%" + artist + "%"

		// Search the indexed display title and all embedded title variants.
		// The YouTube full title is an additional candidate string, not a
		// replacement for the track title supplied by the playlist parser.
		titleExpressions := []string{
			"t.normalized_title",
			"LOWER(COALESCE(t.title,''))",
			"LOWER(COALESCE(t.title_original,''))",
			"LOWER(COALESCE(t.title_translated,''))",
			"LOWER(COALESCE(t.title_romanized,''))",
		}
		titleConditions := make([]string, 0, len(selectedTitles)*len(titleExpressions)*2)
		args := make([]any, 0, len(selectedTitles)*len(titleExpressions)*2+8)
		for _, title := range selectedTitles {
			for _, expression := range titleExpressions {
				titleConditions = append(titleConditions, expression+" LIKE ?")
				args = append(args, "%"+title+"%")
				titleConditions = append(titleConditions, expression+" <> '' AND ? LIKE CONCAT('%', "+expression+", '%')")
				args = append(args, title)
			}
		}
		// Raw variants preserve punctuation and spacing for direct lookups in
		// the embedded tags, while the normalized comparisons above handle
		// ordinary punctuation/case differences.
		for _, title := range rawSelectedTitles {
			for _, expression := range titleExpressions[1:] {
				titleConditions = append(titleConditions, expression+" LIKE ?")
				args = append(args, "%"+title+"%")
				titleConditions = append(titleConditions, expression+" <> '' AND ? LIKE CONCAT('%', "+expression+", '%')")
				args = append(args, title)
			}
		}
		minimum, maximum := int64(0), int64(0)
		if track.DurationMS > 0 {
			minimum = track.DurationMS * 80 / 100
			maximum = track.DurationMS * 120 / 100
		}
		query := `SELECT t.track_id, t.title, t.artist_credit, COALESCE(ma.name, ''),
			COALESCE(al.title, ''), t.duration_ms, t.relative_path,
			COALESCE(t.title_original,''), COALESCE(t.title_translated,''), COALESCE(t.title_romanized,'')
			FROM music_tracks t
			LEFT JOIN music_artists ma ON ma.artist_id = t.main_artist_id
			LEFT JOIN music_albums al ON al.album_id = t.album_id
			WHERE t.is_missing = 0
			  AND ((` + strings.Join(titleConditions, " OR ") + `)
			       OR (? <> '' AND (LOWER(COALESCE(ma.name, '')) LIKE ? OR LOWER(t.artist_credit) LIKE ?))
			       OR (? > 0 AND t.duration_ms BETWEEN ? AND ?))`
		args = append(args, artist, artistLike, artistLike, track.DurationMS, minimum, maximum)
		if track.DurationMS > 0 {
			exactConditions := make([]string, 0, len(selectedTitles)*len(titleExpressions))
			for _, title := range selectedTitles {
				exactConditions = append(exactConditions, "t.normalized_title = ?")
				args = append(args, title)
			}
			for _, title := range rawSelectedTitles {
				for _, expression := range titleExpressions[1:] {
					exactConditions = append(exactConditions, expression+" = ?")
					args = append(args, title)
				}
			}
			query += " AND (t.duration_ms = 0 OR t.duration_ms BETWEEN ? AND ? OR (" + strings.Join(exactConditions, " OR ") + "))"
			// Duration bounds precede exact-title fallback arguments in SQL.
			prefix := len(args) - len(exactConditions)
			args = append(args[:prefix], append([]any{minimum, maximum}, args[prefix:]...)...)
		}
		query += " ORDER BY CASE WHEN t.normalized_title = ? THEN 0 ELSE 1 END, CASE WHEN ? > 0 THEN ABS(CAST(t.duration_ms AS SIGNED) - CAST(? AS SIGNED)) ELSE 0 END, t.track_id DESC LIMIT 500"
		args = append(args, selectedTitles[0], track.DurationMS, track.DurationMS)

		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("query possible library matches: %w", err)
		}
		candidates := make([]PotentialTrackMatch, 0)
		for rows.Next() {
			var candidate similarTrackCandidate
			if err := rows.Scan(&candidate.ID, &candidate.Title, &candidate.Artist, &candidate.MainArtist, &candidate.Album, &candidate.DurationMS, &candidate.Path, &candidate.TitleOriginal, &candidate.TitleTranslated, &candidate.TitleRomanized); err != nil {
				if closeErr := rows.Close(); closeErr != nil {
					return nil, fmt.Errorf("read possible library match: %w (also failed to close rows: %v)", err, closeErr)
				}
				return nil, fmt.Errorf("read possible library match: %w", err)
			}
			similarity, reason, relevant, alternateTitleMatch, kanaRomanizationMatch, strongArtistMatch := compareSimilarTrackDetails(track, candidate)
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
				Confidence: confidence, Reason: reason, MatchedByAlternateTitle: alternateTitleMatch, MatchedByKanaRomanization: kanaRomanizationMatch, MatchedByStrongArtist: strongArtistMatch,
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

func normalizedTitleVariants(primary string, alternates []string) []string {
	seen := make(map[string]struct{})
	result := make([]string, 0, len(alternates)+1)
	for _, value := range append([]string{primary}, alternates...) {
		normalized := normalizeName(value)
		if normalized == "" {
			continue
		}
		if _, exists := seen[normalized]; !exists {
			seen[normalized] = struct{}{}
			result = append(result, normalized)
		}
		for _, romanized := range kanaRomanizedVariants(value) {
			if _, exists := seen[romanized]; exists {
				continue
			}
			seen[romanized] = struct{}{}
			result = append(result, romanized)
		}
		for _, segment := range kanaTextSegments(value) {
			for _, romanized := range kanaRomanizedVariants(segment) {
				if _, exists := seen[romanized]; exists {
					continue
				}
				seen[romanized] = struct{}{}
				result = append(result, romanized)
			}
		}
	}
	return result
}

func rawTitleVariants(primary string, alternates []string) []string {
	seen := make(map[string]struct{})
	result := make([]string, 0, len(alternates)+1)
	for _, value := range append([]string{primary}, alternates...) {
		raw := strings.ToLower(strings.TrimSpace(value))
		if raw == "" {
			continue
		}
		if _, exists := seen[raw]; exists {
			continue
		}
		seen[raw] = struct{}{}
		result = append(result, raw)
	}
	return result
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

func compactName(value string) string {
	return strings.Join(strings.Fields(normalizeName(value)), "")
}

func isKanaRomanizationPair(a, b string) bool {
	matches := func(source, target string) bool {
		target = compactName(target)
		for _, variant := range kanaRomanizedVariants(source) {
			if variant == target || (len(variant) >= 5 && strings.Contains(target, variant)) { return true }
		}
		for _, segment := range kanaTextSegments(source) {
			for _, variant := range kanaRomanizedVariants(segment) {
				if variant == target || (len(variant) >= 5 && strings.Contains(target, variant)) { return true }
			}
		}
		return false
	}
	return matches(a, b) || matches(b, a)
}

func stripNumericArtistQualifier(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasSuffix(value, ")") {
		if open := strings.LastIndex(value, "("); open >= 0 {
			qualifier := strings.TrimSpace(value[open+1 : len(value)-1])
			if qualifier != "" {
				numeric := true
				for _, r := range qualifier {
					if r < '0' || r > '9' {
						numeric = false
						break
					}
				}
				if numeric {
					value = strings.TrimSpace(value[:open])
				}
			}
		}
	}
	return value
}

func bestNameSimilarity(selected string, existingMain string, existingCredit string) float64 {
	selected = stripNumericArtistQualifier(selected)
	existingMain = stripNumericArtistQualifier(existingMain)
	existingCredit = stripNumericArtistQualifier(existingCredit)
	if isKanaRomanizationPair(selected, existingMain) || isKanaRomanizationPair(selected, existingCredit) {
		return 1
	}
	selectedVariants := normalizedTitleVariants(selected, nil)
	existingVariants := normalizedTitleVariants(existingMain, []string{existingCredit})
	best := 0.0
	for _, a := range selectedVariants {
		a = compactName(a)
		for _, b := range existingVariants {
			b = compactName(b)
			if a == b && a != "" {
				return 1
			}
			if a != "" && b != "" && (strings.Contains(a, b) || strings.Contains(b, a)) {
				best = max(best, 0.85)
				continue
			}
			best = max(best, textSimilarity(a, b))
		}
	}
	if best >= 0.85 {
		return 0.85
	}
	return best
}

func compareSimilarTrack(selected SimilarTrackQuery, existing similarTrackCandidate) (float64, string, bool) {
	score, reason, relevant, _, _, _ := compareSimilarTrackDetails(selected, existing)
	return score, reason, relevant
}

func compareSimilarTrackDetails(selected SimilarTrackQuery, existing similarTrackCandidate) (float64, string, bool, bool, bool, bool) {
	selectedTitles := normalizedTitleVariants(selected.Title, selected.AlternateTitles)
	existingTitles := normalizedTitleVariants(existing.Title, []string{existing.TitleOriginal, existing.TitleTranslated, existing.TitleRomanized})
	bestTitleScore := 0.0
	selectedTitleIndex, existingTitleIndex := 0, 0
	kanaRomanizationMatch := false
	selectedRawTitles := append([]string{selected.Title}, selected.AlternateTitles...)
	existingRawTitles := []string{existing.Title, existing.TitleOriginal, existing.TitleTranslated, existing.TitleRomanized}
	for _, selectedRaw := range selectedRawTitles {
		for _, existingRaw := range existingRawTitles {
			if isKanaRomanizationPair(selectedRaw, existingRaw) {
				kanaRomanizationMatch = true
			}
		}
	}
	for selectedIndex, selectedTitle := range selectedTitles {
		for existingIndex, existingTitle := range existingTitles {
			score := textSimilarity(selectedTitle, existingTitle)
			if score > bestTitleScore {
				bestTitleScore = score
				selectedTitleIndex = selectedIndex
				existingTitleIndex = existingIndex
			}
		}
	}
	// A deterministic kana/romanisation pair is a title identity even when
	// neither file has a romanised/original title tag. Keep it marked as an
	// alternate comparison so the playlist path applies the stricter
	// artist-identity and version-marker checks before auto-skipping.
	if kanaRomanizationMatch {
		bestTitleScore = 1
	}
	titleScore := bestTitleScore
	if titleScore < 0.55 {
		return 0, "", false, false, false, false
	}
	alternateTitleMatch := selectedTitleIndex > 0 || existingTitleIndex > 0 || kanaRomanizationMatch

	selectedArtist := strings.TrimSpace(selected.MainArtist)
	if selectedArtist == "" {
		selectedArtist = strings.TrimSpace(selected.Artist)
	}
	existingMainArtist := strings.TrimSpace(existing.MainArtist)
	existingCredit := strings.TrimSpace(existing.Artist)
	artistScore := bestNameSimilarity(selectedArtist, existingMainArtist, existingCredit)
	if artistScore < 0.6 {
		for _, name := range selected.Artists {
			if score := bestNameSimilarity(name, existingMainArtist, existingCredit); score > artistScore {
				artistScore = score
			}
		}
	}
	strongArtistMatch := artistScore >= 0.99
	if artistScore < 0.6 && titleScore < 0.9 {
		return 0, "", false, alternateTitleMatch, kanaRomanizationMatch, strongArtistMatch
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
	if alternateTitleMatch {
		titleReason = "matching translated, romanised, original or full YouTube title"
	} else if titleScore >= 0.99 {
		titleReason = "matching title"
	} else if len(selectedTitles) > 0 && len(existingTitles) > 0 && (strings.Contains(selectedTitles[0], existingTitles[0]) || strings.Contains(existingTitles[0], selectedTitles[0])) {
		titleReason = "one title contains the other"
	}
	artistReason := "artist credit differs"
	if artistScore >= 0.99 {
		artistReason = "matching artist"
	} else if artistScore > 0 {
		artistReason = "artist credit overlaps"
	}
	reason := titleReason + "; " + artistReason + "; " + durationReason
	return score, reason, score >= 0.68, alternateTitleMatch, kanaRomanizationMatch, strongArtistMatch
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

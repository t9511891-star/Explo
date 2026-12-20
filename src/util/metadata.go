package util

import (
	"explo/src/models"
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"

	ffmpeg "github.com/u2takey/ffmpeg-go"
)


type metadataTags struct {
	Title             string
	OriginalTitle     string
	TitleRomanized    string
	TitleTranslated   string
	TitleAlternative  string
	OriginalArtist    string
	ArtistRomanized   string
	ArtistTranslated  string
	ArtistAlternative string
	Album             string
	Artist            string
	ArtistCredit      string
	AlbumArtistCredit string
	AlbumArtist       string
	ArtistSort        string
	Date              string
	Media             string
	ReleaseType       string
	ReleaseStatus     string
	ReleaseGroupID    string
	AlbumArtistID     string
	TrackID           string
	AlbumID            string
	ReleaseTrackID    string
	ArtistID           string
	OriginalYear      string
	TrackNumber       string
	TrackTotal        string
	DiscNumber        string
	DiscTotal         string
	BPM               string
}

// Return absolute difference between tracks
func Abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func addStringTag(metadata []string, key string, value string) []string {
	if value != "" {
		metadata = append(metadata, key+"="+value)
	}
	return metadata
}

func addIntTag(metadata []string, key string, value int) []string {
	if value != 0 {
		metadata = append(metadata, fmt.Sprintf("%s=%d", key, value))
	}
	return metadata
}

func buildMetadata(track models.Track, tags metadataTags) []string {
	metadata := []string{}

	artist := track.Artist
	if len(track.Artists) > 0 {
		artist = strings.Join(track.Artists, "; ")
	}

	metadata = addStringTag(metadata, tags.Artist, artist)
	artistCredit := track.Artist
	if artistCredit == "" { artistCredit = artist }
	metadata = addStringTag(metadata, tags.ArtistCredit, artistCredit)
	metadata = addStringTag(metadata, tags.AlbumArtistCredit, track.AlbumArtist)
	metadata = addStringTag(metadata, tags.Title, track.Title)
	metadata = addStringTag(metadata, tags.OriginalTitle, track.OriginalTitle)
	metadata = addStringTag(metadata, tags.TitleRomanized, track.TitleRomanized)
	metadata = addStringTag(metadata, tags.TitleTranslated, track.TitleTranslated)
	metadata = addStringTag(metadata, tags.TitleAlternative, track.TitleAlternative)
	metadata = addStringTag(metadata, tags.OriginalArtist, track.OriginalArtist)
	metadata = addStringTag(metadata, tags.ArtistRomanized, track.ArtistRomanized)
	metadata = addStringTag(metadata, tags.ArtistTranslated, track.ArtistTranslated)
	metadata = addStringTag(metadata, tags.ArtistAlternative, track.ArtistAlternative)
	metadata = addStringTag(metadata, tags.Album, track.Album)
	metadata = addStringTag(metadata, tags.AlbumArtist, track.AlbumArtist)
	metadata = addStringTag(metadata, tags.ArtistSort, track.ArtistSort)
	metadata = addStringTag(metadata, tags.Date, track.OriginalDate)
	metadata = addStringTag(metadata, "genre", track.Genres)
	metadata = addStringTag(metadata, tags.Media, track.Media)

	metadata = addStringTag(metadata, tags.ReleaseType, track.ReleaseType)
	metadata = addStringTag(metadata, tags.ReleaseStatus, track.ReleaseStatus)
	metadata = addStringTag(metadata, tags.ReleaseGroupID, track.MusicBrainzReleaseGroupID)
	metadata = addStringTag(metadata, tags.AlbumArtistID, track.MusicBrainzAlbumArtistID)
	metadata = addStringTag(metadata, tags.TrackID, track.MusicBrainzTrackID)
	metadata = addStringTag(metadata, tags.AlbumID, track.MusicBrainzAlbumID)
	metadata = addStringTag(metadata, tags.ReleaseTrackID, track.MusicBrainzReleaseTrackID)
	metadata = addStringTag(metadata, tags.ArtistID, track.MusicBrainzArtistID)

	metadata = addIntTag(metadata, tags.OriginalYear, track.OriginalYear)
	metadata = addIntTag(metadata, tags.TrackNumber, track.TrackNumber)
	metadata = addIntTag(metadata, tags.TrackTotal, track.TrackTotal)
	metadata = addIntTag(metadata, tags.DiscNumber, track.DiscNumber)
	metadata = addIntTag(metadata, tags.DiscTotal, track.DiscTotal)
	metadata = addIntTag(metadata, tags.BPM, track.BPM)

	for _, isrc := range track.ISRCs {
		metadata = addStringTag(metadata, "ISRC", isrc)
	}

	return metadata
}


func basicTags() metadataTags {
	return metadataTags{
		Title: "title", OriginalTitle: "ORIGINALTITLE", TitleRomanized: "TITLEROMANIZED",
		TitleTranslated: "TITLETRANSLATED", TitleAlternative: "TITLEALTERNATIVE",
		OriginalArtist: "ORIGINALARTIST", ArtistRomanized: "ARTISTROMANIZED",
		ArtistTranslated: "ARTISTTRANSLATED", ArtistAlternative: "ARTISTALTERNATIVE",
		Album: "album", Artist: "artist", ArtistCredit: "ARTIST_CREDIT",
		AlbumArtist: "album_artist", AlbumArtistCredit: "ALBUM_ARTIST_CREDIT",
		ArtistSort: "artist-sort", Date: "date", TrackNumber: "track",
		DiscNumber: "disc", BPM: "BPM",
	}
}
func id3Tags() metadataTags {
	return metadataTags{
		Title: "title", OriginalTitle: "ORIGINALTITLE", TitleRomanized: "TITLEROMANIZED",
		TitleTranslated: "TITLETRANSLATED", TitleAlternative: "TITLEALTERNATIVE",
		OriginalArtist: "ORIGINALARTIST", ArtistRomanized: "ARTISTROMANIZED",
		ArtistTranslated: "ARTISTTRANSLATED", ArtistAlternative: "ARTISTALTERNATIVE",
		Album: "album", Artist: "artist", ArtistCredit: "ARTIST_CREDIT",
		AlbumArtist: "album_artist", AlbumArtistCredit: "ALBUM_ARTIST_CREDIT",
		ArtistSort: "artist-sort", Date: "date", Media: "TMED",
		ReleaseType: "MusicBrainz Album Type", ReleaseStatus: "MusicBrainz Album Status",
		ReleaseGroupID: "MusicBrainz Release Group Id", AlbumArtistID: "MusicBrainz Album Artist Id",
		TrackID: "MusicBrainz Track Id", AlbumID: "MusicBrainz Album Id",
		ReleaseTrackID: "MusicBrainz Release Track Id", ArtistID: "MusicBrainz Artist Id",
		OriginalYear: "originalyear", TrackNumber: "track", TrackTotal: "Tracktotal",
		DiscNumber: "disc", DiscTotal: "Disctotal", BPM: "TBPM",
	}
}
func vorbisTags() metadataTags {
	return metadataTags{
		Title: "title", OriginalTitle: "ORIGINALTITLE", TitleRomanized: "TITLE_ROMANIZED",
		TitleTranslated: "TITLE_TRANSLATED", TitleAlternative: "TITLE_ALTERNATIVE",
		OriginalArtist: "ORIGINALARTIST", ArtistRomanized: "ARTIST_ROMANIZED",
		ArtistTranslated: "ARTIST_TRANSLATED", ArtistAlternative: "ARTIST_ALTERNATIVE",
		Album: "album", Artist: "artist", ArtistCredit: "ARTIST_CREDIT",
		AlbumArtist: "albumartist", AlbumArtistCredit: "ALBUMARTIST_CREDIT",
		ArtistSort: "artistsort", Date: "date", Media: "Media",
		ReleaseType: "ReleaseType", ReleaseStatus: "ReleaseStatus",
		ReleaseGroupID: "MusicBrainz_ReleaseGroupId", AlbumArtistID: "MusicBrainz_AlbumArtistId",
		TrackID: "MusicBrainz_TrackId", AlbumID: "MusicBrainz_AlbumId",
		ReleaseTrackID: "MusicBrainz_ReleaseTrackId", ArtistID: "MusicBrainz_ArtistId",
		OriginalYear: "originalyear", TrackNumber: "track", TrackTotal: "Tracktotal",
		DiscNumber: "discnumber", DiscTotal: "Disctotal", BPM: "BPM",
	}
}
func apeTags() metadataTags {
	return metadataTags{
		Title: "title", OriginalTitle: "ORIGINALTITLE", TitleRomanized: "TITLE_ROMANIZED",
		TitleTranslated: "TITLE_TRANSLATED", TitleAlternative: "TITLE_ALTERNATIVE",
		OriginalArtist: "ORIGINALARTIST", ArtistRomanized: "ARTIST_ROMANIZED",
		ArtistTranslated: "ARTIST_TRANSLATED", ArtistAlternative: "ARTIST_ALTERNATIVE",
		Album: "album", Artist: "artist", ArtistCredit: "ARTIST_CREDIT",
		AlbumArtist: "albumartist", AlbumArtistCredit: "ALBUMARTIST_CREDIT",
		ArtistSort: "artistsort", Date: "Year", Media: "Media",
		ReleaseType: "MusicBrainz_AlbumType", ReleaseStatus: "MusicBrainz_AlbumStatus",
		ReleaseGroupID: "MusicBrainz_ReleaseGroupId", AlbumArtistID: "MusicBrainz_AlbumArtistId",
		TrackID: "MusicBrainz_TrackId", AlbumID: "MusicBrainz_AlbumId",
		ReleaseTrackID: "MusicBrainz_ReleaseTrackId", ArtistID: "MusicBrainz_ArtistId",
		OriginalYear: "originalyear", TrackNumber: "track", DiscNumber: "disc", BPM: "BPM",
	}
}
func manualMetadataTag(field, extension string) string {
	switch field {
	case "artist_credit": return "ARTIST_CREDIT"
	case "album_artist_credit":
		if strings.EqualFold(extension, ".mp3") { return "ALBUM_ARTIST_CREDIT" }
		return "ALBUMARTIST_CREDIT"
	case "release_country": return "MusicBrainz Album Release Country"
	case "musicbrainz_release_track_id":
		if strings.EqualFold(extension, ".mp3") { return "MusicBrainz Release Track Id" }
		return "MusicBrainz_ReleaseTrackId"
	case "isrc": return ""
	case "original_title": return "ORIGINALTITLE"
	case "title_romanized": return "TITLE_ROMANIZED"
	case "title_translated": return "TITLE_TRANSLATED"
	case "title_alternative": return "TITLE_ALTERNATIVE"
	case "original_artist": return "ORIGINALARTIST"
	case "artist_romanized": return "ARTIST_ROMANIZED"
	case "artist_translated": return "ARTIST_TRANSLATED"
	case "artist_alternative": return "ARTIST_ALTERNATIVE"
	case "album_artist_sort": return "albumartistsort"
	case "language", "composer", "performer", "conductor", "lyricist", "arranger", "remixer", "producer", "engineer", "writer", "orchestra", "ensemble", "soloist", "comment":
		return field
	default:
		return ""
	}
}

func appendManualMetadataOverrides(metadata []string, track models.Track) []string {
	fields := make([]string, 0, len(track.MetadataOverrides))
	for field := range track.MetadataOverrides { fields = append(fields, field) }
	sort.Strings(fields)
	for _, field := range fields {
		tag := manualMetadataTag(field, filepath.Ext(track.File))
		value := strings.TrimSpace(track.MetadataOverrides[field])
		if tag != "" && value != "" { metadata = addStringTag(metadata, tag, value) }
	}
	return metadata
}

func BuildffmpegMetadata(track models.Track) []string {
	extension := strings.TrimPrefix(strings.ToLower(filepath.Ext(track.File)), ".")
	switch strings.ToLower(extension) {
	case "mp3":
		return appendManualMetadataOverrides(buildMetadata(track, id3Tags()), track)

	case "flac", "opus":
		return appendManualMetadataOverrides(buildMetadata(track, vorbisTags()), track)

	case "ape", "wv", "mpc":
		return appendManualMetadataOverrides(buildMetadata(track, apeTags()), track)

	default:
		slog.Debug("using basic metadata mapping", "ext", extension)
		return appendManualMetadataOverrides(buildMetadata(track, basicTags()), track)

	}
}

func WriteMetadata(streams []*ffmpeg.Stream, ffmpegPath, filePath string, opts ffmpeg.KwArgs) error {

	cmd := ffmpeg.Output(streams, filePath, opts).OverWriteOutput().ErrorToStdOut()

	if ffmpegPath != "" {
		cmd.SetFfmpegPath(ffmpegPath)
	}

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to write metadata: %w", err)
	}
	return nil
}
package models

// for structs used across the project

type Track struct {
	Album                     string
	AlbumID                   string  // Used by Lidarr
	AlbumArtist               string
	ID                        string
	YoutubeID                 string // YouTube Music video ID supplied by discovery
	Artist                    string // All artists as returned by LB
	Artists                   []string
	MainArtist                string
	MainArtistID              string
	ArtistSort                string
	ReleaseCountry            string
	ReleaseStatus             string
	ReleaseType               string
	CleanTitle                string // Title as returned by LB
	Title                     string // Title as built in listenbrainz.go
	TitleManualOverride       string // Explicit complete title supplied during a manual download
	FilenameManualOverride      string
	MetadataOverrides          map[string]string
	OriginalTitle             string // Original-script title retained when a readable suffix is selected
	TitleRomanized            string
	TitleTranslated           string
	TitleAlternative          string
	TitleDisplaySuffix        string
	OriginalArtist            string
	ArtistRomanized           string
	ArtistTranslated          string
	ArtistAlternative         string
	ArtistDisplaySuffix       string
	File                      string // File name
	Size                      int    // File size
	Present                   bool   // is track present in the system or not
	StrictMatch               bool   `json:"-"` // require version-safe identity evidence before treating a library result as present
	Duration                  int    // Track duration in milliseconds (not available for every track)
	BPM                       int    // Detected tempo in beats per minute
	Downloaded                bool   `json:"-"` // True only when this run successfully wrote a new managed file
	CoverURL                  string // External cover art URL (Cover Art Archive), used at run-time to download art
	CoverPath                 string // full Filesystem path to cover
	OriginalDate              string
	OriginalYear              int
	Genres                    string
	ISRCs                     []string
	Media                     string // Media format (e.g., CD, Digital Media)
	TrackNumber               int    // Track position in media
	TrackTotal                int    // Total tracks in media
	DiscNumber                int    // Disc/media position
	DiscTotal                 int    // Total discs/media
	MusicBrainzReleaseGroupID string
	MusicBrainzAlbumArtistID  string
	MusicBrainzTrackID        string
	MusicBrainzAlbumID        string
	MusicBrainzReleaseTrackID string
	MusicBrainzArtistID       string
	ArtistCreditNeedsReview bool
	ArtistCreditReviewReason string
}

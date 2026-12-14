import unittest
from unittest.mock import Mock

from recommendations_ytmusic import (
    is_christmas_related,
    is_dutch_artist_description,
    is_dutch_filtered,
    is_dutch_language_lyrics,
    duration_milliseconds,
    high_resolution_thumbnail_url,
)


DUTCH_LYRICS = """
Ik wandel door de straten als de avond langzaam valt
De lichten gaan weer branden en de stad wordt stil
Ik denk aan alle dagen en de mensen om me heen
En vraag me af waar morgen ons uiteindelijk brengt
""" * 5

ENGLISH_LYRICS = """
I walk along the streets while the evening slowly falls
The lights are shining brightly and the city becomes still
I think about the people and the places I have known
And wonder where tomorrow will take us all
""" * 5


class ThumbnailTests(unittest.TestCase):
    def test_google_thumbnail_requests_high_resolution(self):
        url = "https://lh3.googleusercontent.com/cover=w120-h120-l90-rj"
        self.assertEqual(
            high_resolution_thumbnail_url(url),
            "https://lh3.googleusercontent.com/cover=w1480-h1480-l90-rj",
        )


class DurationTests(unittest.TestCase):
    def test_uses_duration_from_home_recommendation(self):
        self.assertEqual(duration_milliseconds({"duration": "3:25"}), 205000)
        self.assertEqual(duration_milliseconds({"duration_seconds": 90}), 90000)

    def test_falls_back_to_song_details_when_home_duration_missing(self):
        music = Mock()
        music.get_song.return_value = {
            "videoDetails": {"lengthSeconds": "247"}
        }
        self.assertEqual(
            duration_milliseconds({"videoId": "video-1"}, music), 247000
        )
        music.get_song.assert_called_once_with("video-1")

    def test_missing_song_details_leave_duration_unknown(self):
        music = Mock()
        music.get_song.return_value = {"videoDetails": {}}
        self.assertEqual(
            duration_milliseconds({"videoId": "video-1"}, music), 0
        )


class DutchFilterTests(unittest.TestCase):
    def test_detects_substantial_dutch_lyrics(self):
        self.assertTrue(is_dutch_language_lyrics(DUTCH_LYRICS))

    def test_does_not_classify_english_lyrics_as_dutch(self):
        self.assertFalse(is_dutch_language_lyrics(ENGLISH_LYRICS))

    def test_short_or_missing_lyrics_are_unknown(self):
        self.assertFalse(is_dutch_language_lyrics("Ik hou van jou"))
        self.assertFalse(is_dutch_language_lyrics(None))

    def test_artist_bio_requires_explicit_dutch_origin(self):
        self.assertTrue(
            is_dutch_artist_description("A Dutch singer and songwriter from Amsterdam.")
        )
        self.assertTrue(
            is_dutch_artist_description("Nederlandse zanger, geboren in Utrecht.")
        )
        self.assertFalse(
            is_dutch_artist_description("A singer and songwriter based in Belgium.")
        )
        self.assertFalse(is_dutch_artist_description(""))

    def test_language_mode_filters_only_when_lyrics_confirm_dutch(self):
        music = Mock()
        music.get_watch_playlist.return_value = {"lyrics": {"browseId": "lyrics-1"}}
        music.get_lyrics.return_value = {"lyrics": DUTCH_LYRICS}
        item = {"videoId": "video-1", "artists": []}
        self.assertTrue(is_dutch_filtered(music, item, "language", {}))

    def test_missing_lyrics_do_not_filter(self):
        music = Mock()
        music.get_watch_playlist.return_value = {"lyrics": None}
        item = {"videoId": "video-1", "artists": []}
        self.assertFalse(is_dutch_filtered(music, item, "language", {}))

    def test_artist_mode_caches_artist_lookup(self):
        music = Mock()
        music.get_artist.return_value = {
            "description": "Dutch electronic music producer from Rotterdam."
        }
        artist = {"name": "Example", "id": "UC-example"}
        item = {"videoId": "video-1", "artists": [artist]}
        cache = {}
        self.assertTrue(is_dutch_filtered(music, item, "artists", cache))
        self.assertTrue(is_dutch_filtered(music, item, "artists", cache))
        music.get_artist.assert_called_once_with("UC-example")

    def test_unknown_artist_bio_does_not_filter(self):
        music = Mock()
        music.get_artist.return_value = {"description": "An independent musician."}
        item = {
            "videoId": "video-1",
            "artists": [{"name": "Example", "id": "UC-example"}],
        }
        self.assertFalse(is_dutch_filtered(music, item, "artists", {}))

    def test_christmas_filter_still_applies(self):
        self.assertTrue(is_christmas_related("Merry Christmas", "Holiday Album"))
        self.assertFalse(is_christmas_related("Natalie", "Debut Album"))


if __name__ == "__main__":
    unittest.main()

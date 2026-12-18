import unittest
from unittest.mock import patch

from search_ytmusic import best_thumbnail, duration_milliseconds, high_resolution_thumbnail_url, normalize_result, romanize_text, split_title_romanization


class SearchYouTubeMusicTests(unittest.TestCase):
    def test_duration_milliseconds(self):
        self.assertEqual(duration_milliseconds("3:42"), 222000)
        self.assertEqual(duration_milliseconds("1:02:03"), 3723000)
        self.assertEqual(duration_milliseconds(""), 0)
        self.assertEqual(duration_milliseconds("unknown"), 0)

    def test_best_thumbnail_uses_largest_image(self):
        item = {"thumbnails": [
            {"url": "https://example.test/small", "width": 120, "height": 120},
            {"url": "https://example.test/wider", "width": 600, "height": 300},
            {"url": "https://example.test/large", "width": 500, "height": 500},
        ]}
        self.assertEqual(best_thumbnail(item), "https://example.test/large")

    def test_google_thumbnail_requests_higher_resolution(self):
        url = "https://lh3.googleusercontent.com/cover=w120-h120-l90-rj"
        self.assertEqual(
            high_resolution_thumbnail_url(url),
            "https://lh3.googleusercontent.com/cover=w1480-h1480-l90-rj",
        )

    def test_non_google_thumbnail_url_is_unchanged(self):
        url = "https://example.test/cover.jpg"
        self.assertEqual(high_resolution_thumbnail_url(url), url)

    def test_romanize_text_handles_japanese_and_chinese(self):
        self.assertEqual(romanize_text("最低界隈"), "Saitei Kaiwai")
        self.assertEqual(romanize_text("你好世界"), "Ni Hao Shi Jie")
        self.assertEqual(romanize_text("Radiohead"), "")

    def test_hangul_is_not_given_a_generic_unverified_romanization(self):
        self.assertEqual(romanize_text("안녕하세요"), "")

    def test_japanese_han_only_title_survives_chinese_language_misclassification(self):
        # Short Han-only titles are difficult for statistical language
        # detection. A complete Japanese dictionary reading is stronger
        # evidence than a low-context language guess.
        with patch("langdetect.detect", return_value="zh-cn"):
            self.assertEqual(romanize_text("最低界隈"), "Saitei Kaiwai")

    def test_mixed_script_title_does_not_generate_duplicate_romanization(self):
        self.assertEqual(romanize_text("オトノケ - Otonoke"), "")
        self.assertEqual(romanize_text("よふかしのうた - Yofukashino Uta"), "")

    def test_japanese_only_title_generates_romanization(self):
        self.assertEqual(romanize_text("オトノケ"), "Otonoke")

    def test_repeated_romanization_variants_are_removed_once(self):
        title, romanized = split_title_romanization(
            "オトノケ - Otonoke - Otono ke - Oto noke"
        )
        self.assertEqual(title, "オトノケ")
        self.assertEqual(romanized, "Otonoke")

    def test_unrelated_translation_is_preserved_alongside_romanization(self):
        title, romanized = split_title_romanization(
            "オトノケ - Otonoke - Official Video"
        )
        self.assertEqual(title, "オトノケ - Official Video")
        self.assertEqual(romanized, "Otonoke")

    def test_provider_romanization_is_separated_without_being_applied(self):
        title, romanized = split_title_romanization("オトノケ - Otonoke")
        self.assertEqual(title, "オトノケ")
        self.assertEqual(romanized, "Otonoke")

        title, romanized = split_title_romanization("よふかしのうた - Yofukashino Uta")
        self.assertEqual(title, "よふかしのうた")
        self.assertEqual(romanized.replace(" ", "").casefold(), "yofukashinouta")

        normalized = normalize_result({
            "videoId": "abcdefghijk",
            "title": "オトノケ - Otonoke",
            "artists": [{"name": "Creepy Nuts"}],
        })
        self.assertEqual(normalized["title"], "オトノケ")
        self.assertEqual(normalized["titleRomanized"], "Otonoke")

    def test_provider_translation_or_unmatched_suffix_is_preserved(self):
        source = "青のすみか - Where Our Blue Is"
        title, romanized = split_title_romanization(source)
        self.assertEqual(title, source)
        self.assertEqual(romanized, "")

    def test_normalize_result_preserves_artist_album_and_video_id(self):
        result = normalize_result({
            "videoId": "abcdefghijk",
            "title": "Example Song",
            "artists": [{"name": "Artist One"}, {"name": "Artist Two"}],
            "album": {"name": "Example Album", "id": "MPREb_example"},
            "year": "2024",
            "isExplicit": True,
            "duration": "4:01",
            "thumbnails": [{"url": "https://example.test/cover", "width": 300, "height": 300}],
            "resultType": "song",
        })
        self.assertEqual(result["videoId"], "abcdefghijk")
        self.assertEqual(result["artist"], "Artist One & Artist Two")
        self.assertEqual(result["mainArtist"], "Artist One")
        self.assertEqual(result["album"], "Example Album")
        self.assertEqual(result["albumId"], "MPREb_example")
        self.assertEqual(result["year"], "2024")
        self.assertTrue(result["isExplicit"])
        self.assertEqual(result["durationMs"], 241000)
        self.assertEqual(result["coverUrl"], "https://example.test/cover")
        self.assertIn("titleRomanized", result)
        self.assertIn("artistRomanized", result)


if __name__ == "__main__":
    unittest.main()

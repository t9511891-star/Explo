#!/usr/bin/env python3
"""Fetch authenticated YouTube Music home recommendations as individual songs."""

import json
import os
import re
import sys
import unicodedata

from ytmusicapi import YTMusic
from langdetect import DetectorFactory, LangDetectException, detect_langs

DetectorFactory.seed = 0


# Match seasonal wording in track and album titles, across several languages.
# Deliberately do not inspect artist names: an artist may have ordinary music
# alongside Christmas releases.
CHRISTMAS_TERMS = (
    "christmas",
    "xmas",
    "kerst",
    "noel",
    "navidad",
    "weihnacht",
    "natale",
    "natal",
    "jingle",
    "mistletoe",
    "rudolph",
    "reindeer",
    "sleigh",
    "santa baby",
    "santa claus",
    "santa tell me",
    "here comes santa",
    "frosty the snowman",
    "snowman",
    "deck the halls",
    "silent night",
    "winter wonderland",
    "white christmas",
    "let it snow",
    "yuletide",
    "рождеств",
    "クリスマス",
    "圣诞",
    "聖誕",
)

# These are stems or scripts that normally do not use spaces between words.
# Keep substring matching for them; use whole-word/phrase matching otherwise.
CHRISTMAS_SUBSTRING_TERMS = {
    "christmas",
    "xmas",
    "kerst",
    "weihnacht",
    "рождеств",
    "クリスマス",
    "圣诞",
    "聖誕",
}


def normalized_text(value):
    """Normalize accents and punctuation for reliable seasonal matching."""
    value = unicodedata.normalize("NFKD", str(value or "").casefold())
    value = "".join(char for char in value if not unicodedata.combining(char))
    value = re.sub(r"[^\w]+", " ", value, flags=re.UNICODE)
    return f" {value.strip()} "


def is_christmas_related(title, album):
    """Return True when the track or its album is clearly Christmas-related."""
    text = normalized_text(f"{title or ''} {album or ''}")
    for term in CHRISTMAS_TERMS:
        normalized_term = normalized_text(term).strip()
        if term in CHRISTMAS_SUBSTRING_TERMS:
            if normalized_term in text:
                return True
        elif normalized_text(term) in text:
            return True
    return False


def is_dutch_language_lyrics(lyrics):
    """Only classify substantial lyrics with a high-confidence Dutch result."""
    if not isinstance(lyrics, str):
        return False
    letters = [char for char in lyrics if char.isalpha()]
    if len(letters) < 250:
        return False
    try:
        return any(
            result.lang == "nl" and result.prob >= 0.95
            for result in detect_langs(lyrics)
        )
    except LangDetectException:
        return False


def is_dutch_artist_description(description):
    """Recognize explicit Dutch/NL origin wording; unknown bios are not filtered."""
    text = unicodedata.normalize("NFKD", str(description or "")).casefold()
    patterns = (
        r"\bdutch(?:\s+[\w-]+){0,3}\s+(?:singer|songwriter|musician|rapper|dj|producer|band|artist|composer)\b",
        r"\bfrom (?:the )?netherlands\b",
        r"\bbased in (?:the )?netherlands\b",
        r"\bborn in (?:the )?netherlands\b",
        r"\bnetherlands[- ]born\b",
        r"\bnederlandse? (?:zanger|zangeres|artiest|rapper|dj|producer|muzikant|band)\b",
        r"\buit nederland afkomstig\b",
    )
    return any(re.search(pattern, text) for pattern in patterns)


def artist_is_dutch(music, artist, cache):
    artist_id = artist.get("id") if isinstance(artist, dict) else None
    if not artist_id:
        return False
    if artist_id not in cache:
        try:
            details = music.get_artist(artist_id)
            cache[artist_id] = is_dutch_artist_description(
                details.get("description", "") if isinstance(details, dict) else ""
            )
        except Exception as error:
            print(
                f"Could not check country information for artist {artist.get('name', 'unknown')}: {error}",
                file=sys.stderr,
            )
            cache[artist_id] = False
    return cache[artist_id]


def track_has_dutch_lyrics(music, video_id):
    """Use YouTube Music lyrics when available; missing lyrics mean unknown, not Dutch."""
    try:
        watch = music.get_watch_playlist(videoId=video_id)
        lyrics_info = watch.get("lyrics") if isinstance(watch, dict) else None
        if isinstance(lyrics_info, dict):
            lyrics_browse_id = lyrics_info.get("browseId")
        elif isinstance(lyrics_info, str):
            lyrics_browse_id = lyrics_info
        else:
            lyrics_browse_id = None
        if not lyrics_browse_id:
            return False

        result = music.get_lyrics(lyrics_browse_id)
        if isinstance(result, dict):
            lyrics = result.get("lyrics", "")
        else:
            lyrics = getattr(result, "lyrics", "")
        if isinstance(lyrics, list):
            lyrics = "\n".join(
                getattr(line, "text", str(line)) for line in lyrics
            )
        return is_dutch_language_lyrics(lyrics)
    except Exception as error:
        print(
            f"Could not check lyric language for video {video_id}: {error}",
            file=sys.stderr,
        )
        return False


def is_dutch_filtered(music, item, mode, artist_cache):
    if mode in ("language", "both") and track_has_dutch_lyrics(
        music, item.get("videoId", "")
    ):
        return True
    if mode in ("artists", "both"):
        for artist in item.get("artists") or []:
            if artist_is_dutch(music, artist, artist_cache):
                return True
    return False


def high_resolution_thumbnail_url(url, size=1480):
    """Ask Google's image CDN for a larger square image when it supports resizing."""
    if not isinstance(url, str) or not url:
        return url or ""
    if not any(host in url.lower() for host in ("googleusercontent.com", "ggpht.com")):
        return url

    match = re.search(r"=w\\d+-h\\d+([^?]*)", url)
    if match:
        return url[:match.start()] + f"=w{size}-h{size}" + match.group(1)

    match = re.search(r"=s\\d+", url)
    if match:
        return url[:match.start()] + f"=s{size}" + url[match.end():]

    return url + f"=s{size}"


def best_thumbnail(item):
    thumbnails = item.get("thumbnails") or []
    if not thumbnails:
        return ""
    thumbnail = max(
        thumbnails,
        key=lambda value: (value.get("width", 0), value.get("height", 0)),
    )
    return high_resolution_thumbnail_url(thumbnail.get("url", ""))


def duration_milliseconds(item, music=None):
    """Return duration from the home response, falling back to song details."""
    seconds = item.get("duration_seconds")
    if seconds is not None:
        try:
            duration_ms = max(0, int(float(seconds) * 1000))
            if duration_ms:
                return duration_ms
        except (TypeError, ValueError):
            pass

    duration = item.get("duration")
    if isinstance(duration, str) and duration.strip():
        try:
            parts = [int(part) for part in duration.split(":")]
            if 1 <= len(parts) <= 3 and all(part >= 0 for part in parts):
                total_seconds = 0
                for part in parts:
                    total_seconds = total_seconds * 60 + part
                if total_seconds:
                    return total_seconds * 1000
        except ValueError:
            pass

    video_id = item.get("videoId")
    if music is not None and video_id:
        try:
            song = music.get_song(video_id)
            video_details = song.get("videoDetails", {}) if isinstance(song, dict) else {}
            detailed_seconds = video_details.get("lengthSeconds")
            if detailed_seconds is not None:
                return max(0, int(float(detailed_seconds) * 1000))
        except Exception as error:
            print(
                f"Could not retrieve duration for video {video_id}: {error}",
                file=sys.stderr,
            )

    return 0


def create_client(auth_file):
    auth_type = os.environ.get("YTMUSIC_AUTH_TYPE", "browser").strip().lower()
    if auth_type != "browser":
        raise ValueError(
            f"Unsupported YTMUSIC_AUTH_TYPE {auth_type!r}; use 'browser'."
        )
    return YTMusic(auth_file)


def main():
    if len(sys.argv) < 2:
        raise SystemExit(
            "Usage: recommendations_ytmusic.py <auth-file> [home-rows]"
        )

    auth_file = os.path.abspath(sys.argv[1])
    rows = int(sys.argv[2]) if len(sys.argv) > 2 else 5
    if rows < 1:
        rows = 5

    if not os.path.isfile(auth_file):
        raise FileNotFoundError(
            "YouTube Music browser authentication is not configured. Complete the YouTube Music Setup guide to connect your account."
        )

    music = create_client(auth_file)
    home = music.get_home(limit=rows)

    recommendations = []
    seen = set()
    dutch_filter = os.environ.get("YTMUSIC_DUTCH_FILTER", "off").strip().lower()
    if dutch_filter not in ("off", "language", "artists", "both"):
        raise ValueError(
            "Unsupported YTMUSIC_DUTCH_FILTER; use off, language, artists, or both."
        )
    artist_cache = {}

    for section in home:
        for item in section.get("contents", []):
            video_id = item.get("videoId")
            title = item.get("title")
            if not video_id or not title or video_id in seen:
                continue

            # YouTube Music home can mix music with podcast episodes and
            # other video content. Explicit podcast entries are never tracks.
            video_type = (item.get("videoType") or "").upper()
            if "PODCAST" in video_type:
                continue

            album = item.get("album") or {}
            album_title = album.get("name", "")
            if is_christmas_related(title, album_title):
                continue
            if dutch_filter != "off" and is_dutch_filtered(
                music, item, dutch_filter, artist_cache
            ):
                continue

            artists = item.get("artists") or []
            artist_names = [
                artist.get("name", "").strip()
                for artist in artists
                if isinstance(artist, dict) and artist.get("name", "").strip()
            ]
            if not artist_names:
                continue

            recommendations.append(
                {
                    "video_id": video_id,
                    "title": title,
                    "artists": artist_names,
                    "album": album_title,
                    "duration_ms": duration_milliseconds(item, music),
                    "cover_url": best_thumbnail(item),
                }
            )
            seen.add(video_id)

    print(json.dumps(recommendations, ensure_ascii=False))


if __name__ == "__main__":
    main()

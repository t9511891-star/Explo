#!/usr/bin/env python3
"""Fetch authenticated YouTube Music home recommendations as individual songs."""

import json
import os
import re
import sys
import unicodedata

from ytmusicapi import OAuthCredentials, YTMusic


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


def best_thumbnail(item):
    thumbnails = item.get("thumbnails") or []
    if not thumbnails:
        return ""
    thumbnail = max(
        thumbnails,
        key=lambda value: (value.get("width", 0), value.get("height", 0)),
    )
    return thumbnail.get("url", "")


def duration_milliseconds(item):
    """Return duration in milliseconds when the home response provides it."""
    seconds = item.get("duration_seconds")
    if seconds is not None:
        try:
            return max(0, int(float(seconds) * 1000))
        except (TypeError, ValueError):
            pass

    duration = item.get("duration")
    if not isinstance(duration, str) or not duration.strip():
        return 0

    try:
        parts = [int(part) for part in duration.split(":")]
    except ValueError:
        return 0

    if not 1 <= len(parts) <= 3 or any(part < 0 for part in parts):
        return 0

    total_seconds = 0
    for part in parts:
        total_seconds = total_seconds * 60 + part
    return total_seconds * 1000


def create_client(auth_file):
    auth_type = os.environ.get("YTMUSIC_AUTH_TYPE", "oauth").strip().lower()

    if auth_type == "browser":
        return YTMusic(auth_file)

    if auth_type == "oauth":
        client_id = os.environ.get("YTMUSIC_CLIENT_ID", "").strip()
        client_secret = os.environ.get("YTMUSIC_CLIENT_SECRET", "").strip()
        if not client_id or not client_secret:
            raise RuntimeError(
                "YouTube Music OAuth credentials are missing. Set "
                "YTMUSIC_CLIENT_ID and YTMUSIC_CLIENT_SECRET."
            )
        credentials = OAuthCredentials(
            client_id=client_id,
            client_secret=client_secret,
        )
        return YTMusic(auth_file, oauth_credentials=credentials)

    raise ValueError(
        f"Unsupported YTMUSIC_AUTH_TYPE {auth_type!r}; use 'browser' or 'oauth'."
    )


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
            f"YouTube Music authentication file not found: {auth_file}"
        )

    music = create_client(auth_file)
    home = music.get_home(limit=rows)

    recommendations = []
    seen = set()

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
                    "duration_ms": duration_milliseconds(item),
                    "cover_url": best_thumbnail(item),
                }
            )
            seen.add(video_id)

    print(json.dumps(recommendations, ensure_ascii=False))


if __name__ == "__main__":
    main()

#!/usr/bin/env python3
"""Fetch authenticated YouTube Music home recommendations as individual songs."""

import json
import os
import sys

from ytmusicapi import OAuthCredentials, YTMusic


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
    skipped_podcasts = 0
    skipped_uncredited = 0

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
                skipped_podcasts += 1
                continue

            artists = item.get("artists") or []
            artist_names = [
                artist.get("name", "").strip()
                for artist in artists
                if isinstance(artist, dict) and artist.get("name", "").strip()
            ]
            if not artist_names:
                skipped_uncredited += 1
                continue

            album = item.get("album") or {}
            recommendations.append(
                {
                    "video_id": video_id,
                    "title": title,
                    "artists": artist_names,
                    "album": album.get("name", ""),
                    "duration_ms": duration_milliseconds(item),
                    "cover_url": best_thumbnail(item),
                }
            )
            seen.add(video_id)

    print(
        f"Filtered YouTube Music home: {len(recommendations)} tracks, "
        f"{skipped_podcasts} podcast episodes and "
        f"{skipped_uncredited} uncredited entries skipped",
        file=sys.stderr,
    )
    print(json.dumps(recommendations, ensure_ascii=False))


if __name__ == "__main__":
    main()

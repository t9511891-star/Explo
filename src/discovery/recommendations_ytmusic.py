#!/usr/bin/env python3
"""Fetch authenticated YouTube Music home recommendations as individual songs."""

import json
import os
import sys

from ytmusicapi import YTMusic


def best_thumbnail(item):
    thumbnails = item.get("thumbnails") or []
    if not thumbnails:
        return ""
    thumbnail = max(
        thumbnails,
        key=lambda value: (value.get("width", 0), value.get("height", 0)),
    )
    return thumbnail.get("url", "")


def main():
    if len(sys.argv) < 2:
        raise SystemExit("Usage: recommendations_ytmusic.py <auth-file> [home-rows]")

    auth_file = os.path.abspath(sys.argv[1])
    rows = int(sys.argv[2]) if len(sys.argv) > 2 else 5
    if rows < 1:
        rows = 5

    if not os.path.isfile(auth_file):
        raise FileNotFoundError(
            "YouTube Music authentication file not found: "
            f"{auth_file}. Generate it with 'ytmusicapi browser' and set "
            "YTMUSIC_AUTH_FILE to its container path."
        )

    music = YTMusic(auth_file)
    home = music.get_home(limit=rows)

    recommendations = []
    seen = set()
    for section in home:
        for item in section.get("contents", []):
            video_id = item.get("videoId")
            title = item.get("title")
            album = item.get("album") or {}
            artists = item.get("artists") or []

            # Home rows mix songs, albums, artists, playlists and videos.
            # A song entry has a video ID, artist credits and album metadata.
            if not video_id or not title or not isinstance(album, dict):
                continue
            if video_id in seen:
                continue

            artist_names = [
                artist.get("name", "").strip()
                for artist in artists
                if isinstance(artist, dict) and artist.get("name", "").strip()
            ]
            if not artist_names:
                continue

            duration_seconds = item.get("duration_seconds") or 0
            try:
                duration_ms = int(float(duration_seconds) * 1000)
            except (TypeError, ValueError):
                duration_ms = 0

            recommendations.append(
                {
                    "video_id": video_id,
                    "title": title,
                    "artists": artist_names,
                    "album": album.get("name", ""),
                    "duration_ms": duration_ms,
                    "cover_url": best_thumbnail(item),
                }
            )
            seen.add(video_id)

    print(json.dumps(recommendations, ensure_ascii=False))


if __name__ == "__main__":
    main()

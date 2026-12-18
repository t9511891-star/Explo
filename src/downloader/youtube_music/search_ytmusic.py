#!/usr/bin/env python3
"""Search YouTube Music and emit a small, stable JSON result format.

The videoId/title keys remain compatible with the downloader's internal
fallback search. The additional fields power Explo's user-facing search UI.
"""

import json
import re
import sys
from ytmusicapi import YTMusic

_japanese_tokenizer = None
_japanese_converter = None


def romanize_text(value):
    """Return a Latin-script suggestion only for text that is entirely non-Latin.

    YouTube Music often supplies titles containing both the original script and
    an existing Latin rendering (for example, "オトノケ - Otonoke"). Treating
    that whole provider title as input to romanization duplicated the Latin
    portion, which the UI then appended to the title a second time.
    """
    value = (value or "").strip()
    if not value or value.isascii():
        return ""

    # A provider title that already mixes scripts is authoritative source text,
    # not a request to generate another suffix. Preserve it and offer no extra
    # romanization candidate.
    if any(char.isascii() and char.isalpha() for char in value):
        return ""

    has_kana = any("\u3040" <= char <= "\u30ff" for char in value)
    has_hangul = any("\uac00" <= char <= "\ud7af" for char in value)
    has_cjk = any("\u4e00" <= char <= "\u9fff" for char in value)
    language = ""
    han_only = has_cjk and not has_kana
    if han_only:
        try:
            # langdetect uses a randomized seed by default. A fixed seed keeps
            # short-title classification reproducible across runs and hosts.
            from langdetect import DetectorFactory, detect
            DetectorFactory.seed = 0
            language = detect(value)
        except Exception:
            language = ""

    # Han-only titles can be Japanese even when langdetect labels a very
    # short sample as Chinese (or another language). Prefer a complete set of
    # Japanese dictionary readings when Janome can substantiate every token;
    # otherwise retain the language detector's Chinese -> pinyin fallback.
    if has_kana or han_only:
        try:
            global _japanese_tokenizer, _japanese_converter
            if _japanese_tokenizer is None:
                from janome.tokenizer import Tokenizer
                _japanese_tokenizer = Tokenizer()
            if _japanese_converter is None:
                from pykakasi import kakasi
                _japanese_converter = kakasi()
            words = []
            complete_dictionary_readings = True
            for token in _japanese_tokenizer.tokenize(value):
                reading = token.reading if token.reading and token.reading != "*" else ""
                if han_only and not reading:
                    complete_dictionary_readings = False
                    break
                if not reading:
                    reading = token.surface
                romanized = "".join(part["hepburn"] for part in _japanese_converter.convert(reading)).strip()
                if romanized:
                    words.append(romanized)
            converted = " ".join(words)
            if converted and (not han_only or complete_dictionary_readings):
                return converted.title()
        except ImportError:
            # Kana still has a safe pykakasi-only fallback. Han-only text
            # requires Janome's lexical readings to avoid guessing.
            if not han_only:
                try:
                    from pykakasi import kakasi
                    converted = " ".join(part["hepburn"] for part in kakasi().convert(value))
                    if converted.strip():
                        return converted.strip().title()
                except ImportError:
                    return ""

    if has_cjk and language.startswith("zh"):
        try:
            from pypinyin import lazy_pinyin
            converted = " ".join(lazy_pinyin(value, errors=lambda chars: chars))
            if converted.strip():
                return converted.strip().title()
        except ImportError:
            return ""

    # Han-only text without a confident language or complete Japanese
    # dictionary reading is left unchanged rather than assigned a false reading.
    if has_cjk or has_hangul:
        return ""

    try:
        from unidecode import unidecode
        converted = unidecode(value).strip()
        return converted if converted and converted.lower() != value.lower() else ""
    except ImportError:
        return ""


def split_title_romanization(value):
    """Separate an exact provider-supplied romanization from the source title.

    Only remove a suffix when it exactly matches the romanization generated
    from the original-script portion. Translations and unrelated title
    qualifiers remain untouched.
    """
    title = (value or "").strip()
    parts = re.split(r"\s+[-–—]\s+", title)
    if len(parts) < 2:
        return title, romanize_text(title)

    candidate = romanize_text(parts[0])
    if not candidate:
        return title, ""

    # Compare canonical alphanumeric forms, not token boundaries. This strips
    # repeated provider spellings such as "Otonoke", "Otono ke" and "Oto noke"
    # without splitting the source title or removing unrelated translations.
    normalized_candidate = re.sub(r"[^a-z0-9]", "", candidate.casefold())
    retained = [parts[0]]
    separated = False
    for part in parts[1:]:
        normalized_part = re.sub(r"[^a-z0-9]", "", part.casefold())
        if normalized_part and normalized_part == normalized_candidate:
            separated = True
            continue
        retained.append(part)

    if separated:
        return " - ".join(retained).strip(), candidate
    return title, ""


def high_resolution_thumbnail_url(url, size=1480):
    """Request a larger square image from Google image CDN when supported."""
    if not isinstance(url, str) or not url:
        return url or ""
    if not any(host in url.lower() for host in ("googleusercontent.com", "ggpht.com")):
        return url
    match = re.search(r"=w\d+-h\d+([^?]*)", url)
    if match:
        return url[:match.start()] + f"=w{size}-h{size}" + match.group(1)
    match = re.search(r"=s\\d+", url)
    if match:
        return url[:match.start()] + f"=s{size}" + url[match.end():]
    return url + f"=s{size}"

def duration_milliseconds(value):
    """Convert YouTube Music's H:MM:SS / M:SS duration into milliseconds."""
    if not isinstance(value, str) or not value.strip():
        return 0
    try:
        parts = [int(part) for part in value.strip().split(":")]
        if not 1 <= len(parts) <= 3 or any(part < 0 for part in parts):
            return 0
        seconds = 0
        for part in parts:
            seconds = seconds * 60 + part
        return seconds * 1000
    except (TypeError, ValueError):
        return 0


def best_thumbnail(item):
    thumbnails = item.get("thumbnails") or []
    if not thumbnails:
        return ""
    thumbnail = max(
        thumbnails,
        key=lambda value: (value.get("width", 0) * value.get("height", 0), value.get("width", 0), value.get("height", 0)),
    )
    return high_resolution_thumbnail_url(thumbnail.get("url", ""))


def normalize_result(item):
    artists = [
        artist.get("name", "").strip()
        for artist in item.get("artists") or []
        if isinstance(artist, dict) and artist.get("name", "").strip()
    ]
    album = item.get("album")
    title, title_romanized = split_title_romanization(item.get("title", ""))
    return {
        "videoId": item.get("videoId", ""),
        "title": title,
        "artist": " & ".join(artists),
        "artists": artists,
        "mainArtist": artists[0] if artists else "",
        "album": album.get("name", "") if isinstance(album, dict) else "",
        "albumId": album.get("id", "") if isinstance(album, dict) else "",
        "year": item.get("year", ""),
        "isExplicit": bool(item.get("isExplicit", False)),
        "durationMs": duration_milliseconds(item.get("duration")),
        "coverUrl": best_thumbnail(item),
        "titleRomanized": title_romanized,
        "artistRomanized": romanize_text(" & ".join(artists)),
        "resultType": item.get("resultType", ""),
    }


def search_tracks(music, query, limit=10):
    """Return song matches only, excluding artist/album/playlist search rows."""
    results = music.search(query, filter="songs", limit=limit)
    normalized = []
    seen = set()
    for item in results:
        if not isinstance(item, dict):
            continue
        result = normalize_result(item)
        video_id = result["videoId"]
        if not video_id or not result["title"] or video_id in seen:
            continue
        seen.add(video_id)
        normalized.append(result)
    return normalized


def main():
    if len(sys.argv) < 2:
        print("Usage: search_ytmusic.py <query> [limit] [auth-file]", file=sys.stderr)
        raise SystemExit(1)

    query = sys.argv[1].strip()
    if not query:
        raise SystemExit("Search query cannot be empty")
    limit = int(sys.argv[2]) if len(sys.argv) > 2 else 10
    limit = max(1, min(limit, 20))
    auth_file = sys.argv[3] if len(sys.argv) > 3 else ""

    music = YTMusic(auth=auth_file) if auth_file else YTMusic()
    print(json.dumps(search_tracks(music, query, limit), ensure_ascii=False))


if __name__ == "__main__":
    main()

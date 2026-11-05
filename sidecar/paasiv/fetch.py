import os
import sys

from paasiv.tts import FETCHERS, PROVIDERS


def main() -> int:
    provider = (os.getenv("TTS_PROVIDER") or "kokoro").strip().lower()
    if provider not in PROVIDERS:
        print(f"paasiv-fetch: unknown TTS_PROVIDER {provider!r}", file=sys.stderr)
        return 1
    fetcher = FETCHERS.get(provider)
    if fetcher is None:
        print(f"paasiv-fetch: {provider} downloads on first start; nothing to fetch")
        return 0
    try:
        fetched = fetcher()
    except Exception as exc:
        print(f"paasiv-fetch: {provider}: {type(exc).__name__}: {exc}", file=sys.stderr)
        return 1
    if fetched:
        print(f"paasiv-fetch: {provider}: downloaded {len(fetched)} files")
    else:
        print(f"paasiv-fetch: {provider}: all files already cached")
    return 0


if __name__ == "__main__":
    sys.exit(main())

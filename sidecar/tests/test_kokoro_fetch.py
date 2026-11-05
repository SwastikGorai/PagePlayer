import pytest

from paasiv.tts.providers.kokoro import fetch


def test_required_files_lists_weights_and_each_voice():
    assert fetch.required_files(["af_heart", "bm_george"]) == [
        "config.json",
        "kokoro-v1_0.pth",
        "voices/af_heart.pt",
        "voices/bm_george.pt",
    ]


def test_fully_cached_never_downloads(monkeypatch):
    monkeypatch.setattr(fetch, "try_to_load_from_cache", lambda repo, f: "/cache/" + f)
    monkeypatch.setattr(fetch, "snapshot_download", lambda *a, **k: 1 / 0)
    assert fetch.fetch(["af_heart"]) == []


def test_partial_cache_downloads_only_listed_files(monkeypatch):
    cached = {"config.json"}
    monkeypatch.setattr(
        fetch, "try_to_load_from_cache", lambda repo, f: f if f in cached else None
    )
    calls = []

    def download(repo, allow_patterns):
        calls.append(allow_patterns)
        cached.update(allow_patterns)

    monkeypatch.setattr(fetch, "snapshot_download", download)
    assert fetch.fetch(["af_heart"]) == ["kokoro-v1_0.pth", "voices/af_heart.pt"]
    assert calls == [["config.json", "kokoro-v1_0.pth", "voices/af_heart.pt"]]


def test_file_still_missing_after_download_raises(monkeypatch):
    monkeypatch.setattr(fetch, "try_to_load_from_cache", lambda repo, f: None)
    monkeypatch.setattr(fetch, "snapshot_download", lambda *a, **k: None)
    with pytest.raises(RuntimeError, match="still missing"):
        fetch.fetch(["af_heart"])

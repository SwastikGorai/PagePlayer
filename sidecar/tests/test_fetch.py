import pytest

from paasiv import fetch
from paasiv.config import DEFAULT_KOKORO_VOICES
from paasiv.tts.providers.kokoro import fetch as kokoro_fetch


@pytest.fixture(autouse=True)
def _clean_env(monkeypatch):
    monkeypatch.delenv("TTS_PROVIDER", raising=False)
    monkeypatch.delenv("KOKORO_VOICES", raising=False)


def test_kokoro_gets_the_voices_from_env(monkeypatch):
    seen = []
    monkeypatch.setattr(kokoro_fetch, "fetch", lambda voices: seen.append(voices) or [])
    monkeypatch.setenv("KOKORO_VOICES", "af_heart, bm_george")
    assert fetch.main() == 0
    monkeypatch.setenv("KOKORO_VOICES", "")
    assert fetch.main() == 0
    assert seen == [["af_heart", "bm_george"], list(DEFAULT_KOKORO_VOICES)]


def test_fetcher_failure_exits_non_zero(monkeypatch):
    monkeypatch.setattr(kokoro_fetch, "fetch", lambda voices: 1 / 0)
    assert fetch.main() == 1


def test_provider_without_fetcher_is_a_no_op(monkeypatch):
    monkeypatch.setenv("TTS_PROVIDER", "chatterbox")
    assert fetch.main() == 0


def test_unknown_provider_fails(monkeypatch):
    monkeypatch.setenv("TTS_PROVIDER", "espeak")
    assert fetch.main() == 1

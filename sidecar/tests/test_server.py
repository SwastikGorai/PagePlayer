import io
import socket
import time
from concurrent.futures import ThreadPoolExecutor

import pytest
import soundfile as sf

from paasiv.config import DEFAULT_KOKORO_VOICES, Settings
from paasiv.errors import ErrorCode
from paasiv.server import fingerprint
from tests.conftest import FakeTTS


def sentences(n: int) -> str:
    return " ".join(f"Sentence number {i} is here." for i in range(n))


def speech(client, text="Hello there.", **extra):
    return client.post("/v1/audio/speech", json={"input": text, **extra})


def test_startup_without_omp_num_threads_fails(monkeypatch):
    monkeypatch.delenv("OMP_NUM_THREADS", raising=False)
    with pytest.raises(SystemExit, match="OMP_NUM_THREADS"):
        Settings.from_env()


def test_invalid_env_int_names_the_variable(monkeypatch):
    monkeypatch.setenv("OMP_NUM_THREADS", "2")
    monkeypatch.setenv("TTS_QUEUE_SIZE", "lots")
    with pytest.raises(SystemExit, match="TTS_QUEUE_SIZE"):
        Settings.from_env()


def test_unknown_provider_and_non_english_voice_fail(monkeypatch):
    monkeypatch.setenv("OMP_NUM_THREADS", "2")
    monkeypatch.setenv("TTS_PROVIDER", "espeak")
    with pytest.raises(SystemExit, match="TTS_PROVIDER"):
        Settings.from_env()
    monkeypatch.setenv("TTS_PROVIDER", "kokoro")
    monkeypatch.setenv("KOKORO_VOICES", "af_heart,jf_alpha")
    with pytest.raises(SystemExit, match="KOKORO_VOICES"):
        Settings.from_env()


def test_speech_returns_24k_mono_pcm16_wav(start_server):
    srv = start_server()
    with srv.client() as c:
        r = speech(c, "Hello there. How are you?", voice="fake_b", speed=1.5)
    assert r.status_code == 200, r.text
    info = sf.info(io.BytesIO(r.content))
    assert (info.samplerate, info.channels, info.subtype) == (24000, 1, "PCM_16")


def test_health_and_voices_when_ready(start_server):
    srv = start_server()
    with srv.client() as c:
        h = c.get("/health").json()
        voices = c.get("/v1/voices").json()
    assert (h["status"], h["engine"], h["in_flight"], h["queue_depth"]) == (
        "ready",
        "fake",
        0,
        0,
    )
    assert [v["name"] for v in voices] == ["fake_a", "fake_b"]
    assert voices[0]["fingerprint"] != voices[1]["fingerprint"]


def test_health_reports_limits_and_peak_rss(start_server):
    srv = start_server()
    with srv.client() as c:
        h = c.get("/health").json()
    assert h["max_concurrency"] == 1 and h["queue_size"] == 2
    assert h["peak_rss_mb"] is None or h["peak_rss_mb"] > 0

    srv = start_server(max_concurrency=2, queue_size=0)
    with srv.client() as c:
        h = c.get("/health").json()
    assert (h["max_concurrency"], h["queue_size"]) == (2, 0)


@pytest.mark.parametrize(
    "body, param",
    [
        ({"input": "Hi.", "voice": "nope"}, "voice"),
        ({"input": "   "}, "input"),
        ({"input": "x" * 1001}, "input"),
        ({"input": "Hi.", "response_format": "mp3"}, "response_format"),
        ({"input": "Hi.", "speed": 9}, "speed"),
        ({"input": "Hi.", "model": "tts-1"}, "model"),
        ({"input": "Hi.", "stream": True}, "stream"),
    ],
)
def test_bad_requests_are_400(start_server, body, param):
    srv = start_server()
    with srv.client() as c:
        r = c.post("/v1/audio/speech", json=body)
    assert r.status_code == 400, r.text
    assert r.json()["error"]["param"] == param


def test_errors_name_the_voice_and_the_limit(start_server):
    srv = start_server(max_chars=20)
    with srv.client() as c:
        assert "nope" in speech(c, voice="nope").json()["error"]["message"]
        assert "limit is 20" in speech(c, "x" * 21).json()["error"]["message"]


def test_not_ready_until_load_and_warmup_finish(start_server):
    srv = start_server(load_delay=1.5, wait_ready=False)
    with srv.client() as c:
        assert c.get("/health").json()["status"] == "loading"
        r = speech(c)
        assert r.status_code == 503 and "Retry-After" in r.headers
        assert r.json()["error"]["code"] == "not_ready"
        v = c.get("/v1/voices")
        assert v.status_code == 503 and v.json()["error"]["code"] == "not_ready"
    srv.wait_until(lambda: srv.client().get("/health").status_code == 200, timeout=10)
    assert srv.model.chunks_emitted >= 1


def test_flood_gets_503_with_retry_after_not_a_hang(start_server):
    srv = start_server(chunk_delay=0.3, max_concurrency=1, queue_size=2)
    with srv.client() as c, ThreadPoolExecutor(8) as pool:
        results = list(pool.map(lambda _: speech(c, sentences(3)), range(8)))
    codes = [r.status_code for r in results]
    assert codes.count(200) == 3 and codes.count(503) == 5, (
        codes
    )
    assert all(r.headers["Retry-After"] for r in results if r.status_code == 503)


def test_health_stays_responsive_during_synthesis(start_server):
    srv = start_server(chunk_delay=0.4)
    with srv.client() as c, ThreadPoolExecutor(1) as pool:
        fut = pool.submit(speech, c, sentences(5))
        srv.wait_until(lambda: srv.in_flight() == 1)
        t0 = time.monotonic()
        srv.in_flight()
        assert time.monotonic() - t0 < 0.5
        assert fut.result().status_code == 200


def test_client_disconnect_stops_synthesis_and_frees_slot(start_server):
    srv = start_server(chunk_delay=0.2)
    body = ('{"input": "%s"}' % sentences(30)).encode()
    sock = socket.create_connection(("127.0.0.1", srv.port))
    sock.sendall(
        b"POST /v1/audio/speech HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\n"
        + f"Content-Length: {len(body)}\r\n\r\n".encode()
        + body
    )
    srv.wait_until(lambda: srv.in_flight() == 1)
    before = srv.model.chunks_emitted
    sock.close()
    srv.wait_until(lambda: srv.in_flight() == 0, timeout=2)
    assert srv.model.chunks_emitted - before < 15, (
        "synthesis kept running after the disconnect"
    )
    with srv.client() as c:
        assert speech(c).status_code == 200


def test_request_abandoned_in_the_queue_is_never_synthesized(start_server):
    srv = start_server(chunk_delay=0.3)
    body = ('{"input": "%s"}' % sentences(5)).encode()
    before = srv.model.chunks_emitted
    with srv.client() as c, ThreadPoolExecutor(1) as pool:
        fut = pool.submit(speech, c, sentences(3))
        srv.wait_until(lambda: srv.in_flight() == 1)
        sock = socket.create_connection(("127.0.0.1", srv.port))
        sock.sendall(
            b"POST /v1/audio/speech HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\n"
            + f"Content-Length: {len(body)}\r\n\r\n".encode()
            + body
        )
        srv.wait_until(lambda: c.get("/health").json()["queue_depth"] == 1)
        sock.close()
        assert fut.result().status_code == 200
    srv.wait_until(lambda: srv.in_flight() == 0)
    time.sleep(0.5)
    assert srv.model.chunks_emitted - before == 3


def test_drain_seconds_comes_from_env(monkeypatch):
    monkeypatch.setenv("OMP_NUM_THREADS", "2")
    assert Settings.from_env().drain_seconds == 110
    monkeypatch.setenv("TTS_DRAIN_SECONDS", "300")
    assert Settings.from_env().drain_seconds == 300


def test_sigterm_finishes_in_flight_then_exits(start_server):
    srv = start_server(chunk_delay=0.3)
    with srv.client() as c, ThreadPoolExecutor(1) as pool:
        fut = pool.submit(speech, c, sentences(4))
        srv.wait_until(lambda: srv.in_flight() == 1)
        srv.server.handle_exit(15, None)
        assert fut.result(timeout=10).status_code == 200
    srv.thread.join(timeout=10)
    assert not srv.thread.is_alive()
    with pytest.raises(OSError):
        socket.create_connection(("127.0.0.1", srv.port), timeout=1).close()


def test_empty_kokoro_voices_means_default_list(monkeypatch):
    monkeypatch.setenv("OMP_NUM_THREADS", "2")
    monkeypatch.setenv("KOKORO_VOICES", "")
    monkeypatch.delenv("TTS_PROVIDER", raising=False)
    s = Settings.from_env()
    assert (s.provider, s.kokoro_voices) == ("kokoro", DEFAULT_KOKORO_VOICES)


def test_only_listed_voices_are_served(start_server):
    srv = start_server(voices=["fake_c"])
    with srv.client() as c:
        assert [v["name"] for v in c.get("/v1/voices").json()] == ["fake_c"]
        r = speech(c, voice="fake_a")
    assert r.status_code == 400 and r.json()["error"]["code"] == "voice_not_found"


def test_load_failure_reports_failed_with_message(start_server):
    srv = start_server(
        fail_load=RuntimeError("no cached voices; run paasiv-fetch"), wait_ready=False
    )
    srv.wait_until(lambda: srv.client().get("/health").json()["status"] == "failed")
    with srv.client() as c:
        r = c.get("/health")
    assert r.status_code == 503
    assert "no cached voices; run paasiv-fetch" in r.json()["error"]


def test_fingerprint_changes_with_voice_digest(monkeypatch):
    model = FakeTTS()
    before = fingerprint(model, "fake_a")
    monkeypatch.setattr(model, "voice_digest", lambda v: "changed")
    assert fingerprint(model, "fake_a") != before


def test_error_codes_on_the_wire():
    assert {c.name: str(c) for c in ErrorCode} == {
        "NOT_READY": "not_ready",
        "OVERLOADED": "overloaded",
        "VOICE_NOT_FOUND": "voice_not_found",
        "INPUT_TOO_LONG": "input_too_long",
    }

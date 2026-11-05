import hashlib
import re
import socket
import threading
import time

import httpx
import numpy as np
import pytest
import uvicorn

from paasiv.config import Settings
from paasiv.server import SpeechServer
from paasiv.tts.base import TTSModel


class FakeTTS(TTSModel):
    engine = "fake"
    sample_rate = 24000
    max_chars_per_request = 1000
    weights_commit = "fake"

    def __init__(
        self, load_delay: float = 0.0, chunk_delay: float = 0.0, voices=None
    ) -> None:
        time.sleep(load_delay)
        self._voices = voices or ["fake_a", "fake_b"]
        self.chunk_delay = chunk_delay
        self.chunks_emitted = 0

    @property
    def name(self) -> str:
        return "fake-tone"

    def voices(self) -> list[str]:
        return self._voices

    def voice_digest(self, voice: str) -> str:
        return hashlib.sha256(voice.encode()).hexdigest()

    def iter_synthesize(self, text, voice, speed):
        for _ in re.findall(r"[^.!?]+[.!?]*", text):
            time.sleep(self.chunk_delay)
            self.chunks_emitted += 1
            t = (
                np.arange(int(0.2 * self.sample_rate / speed), dtype=np.float32)
                / self.sample_rate
            )
            yield 0.1 * np.sin(2 * np.pi * 220.0 * t)


class Running:
    def __init__(
        self, server: uvicorn.Server, thread: threading.Thread, port: int, holder: dict
    ) -> None:
        self.server, self.thread, self.port, self._holder = server, thread, port, holder
        self.base_url = f"http://127.0.0.1:{port}"

    @property
    def model(self) -> FakeTTS:
        return self._holder["model"]

    def client(self) -> httpx.Client:
        return httpx.Client(base_url=self.base_url, timeout=30)

    def in_flight(self) -> int:
        with self.client() as c:
            return c.get("/health").json()["in_flight"]

    def wait_until(self, check, timeout: float = 5.0) -> None:
        deadline = time.monotonic() + timeout
        while not check():
            assert time.monotonic() < deadline, "condition not reached in time"
            time.sleep(0.05)


@pytest.fixture
def start_server():
    started = []

    def _start(
        load_delay=0.0,
        chunk_delay=0.0,
        wait_ready=True,
        voices=None,
        fail_load=None,
        **limits,
    ) -> Running:
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            port = s.getsockname()[1]
        holder = {}

        def factory():
            if fail_load is not None:
                raise fail_load
            holder["model"] = FakeTTS(load_delay, chunk_delay, voices)
            return holder["model"]

        app = SpeechServer(Settings(threads=1, **limits), factory).app
        server = uvicorn.Server(
            uvicorn.Config(
                app,
                host="127.0.0.1",
                port=port,
                timeout_graceful_shutdown=5,
                log_level="warning",
            )
        )
        thread = threading.Thread(target=server.run, daemon=True)
        thread.start()
        running = Running(server, thread, port, holder)
        running.wait_until(lambda: server.started, timeout=15)
        started.append(running)
        if wait_ready:
            running.wait_until(
                lambda: httpx.get(running.base_url + "/health").status_code == 200,
                timeout=30,
            )
        return running

    yield _start
    for r in started:
        r.server.should_exit = True
        r.thread.join(timeout=30)

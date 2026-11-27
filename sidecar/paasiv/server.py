import asyncio
import contextlib
import hashlib
import io
import logging
import threading
from collections.abc import Callable
from contextlib import asynccontextmanager
from typing import Literal

import numpy as np
import soundfile as sf
import uvicorn
from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse, Response
from pydantic import BaseModel, ConfigDict, Field

from paasiv.config import Settings
from paasiv.errors import ErrorCode, ErrorType
from paasiv.tts import TTSFactory, TTSModel

log = logging.getLogger("paasiv.server")

RETRY_AFTER_SECONDS = "5"
DISCONNECT_POLL_SECONDS = 0.25
CLIENT_CLOSED = 499


class SpeechRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    input: str
    model: str | None = None
    voice: str | None = None
    response_format: Literal["wav"] = "wav"
    speed: float = Field(default=1.0, ge=0.25, le=4.0)


class _Cancelled(Exception):
    pass


def error(
    status: int, message: str, param: str | None = None, code: ErrorCode | None = None
) -> JSONResponse:
    return JSONResponse(
        {
            "error": {
                "message": message,
                "type": ErrorType.INVALID_REQUEST if status < 500 else ErrorType.SERVER,
                "param": param,
                "code": code,
            }
        },
        status_code=status,
        headers={"Retry-After": RETRY_AFTER_SECONDS} if status == 503 else None,
    )


def fingerprint(model: TTSModel, voice: str) -> str:
    key = f"{model.engine}:{model.name}:{model.weights_commit}:{model.voice_digest(voice)}"
    return hashlib.sha256(key.encode()).hexdigest()


def synthesize_until_cancelled(
    model: TTSModel, text: str, voice: str, speed: float, cancel: threading.Event
) -> np.ndarray:
    chunks = []
    for chunk in model.iter_synthesize(text, voice, speed):
        chunks.append(chunk)
        if cancel.is_set():
            raise _Cancelled
    if not chunks:
        raise ValueError(f"{model.name} produced no audio")
    return np.concatenate(chunks)


def _peak_rss_mb() -> float | None:
    try:
        import resource
    except ImportError:
        return None
    return resource.getrusage(resource.RUSAGE_SELF).ru_maxrss / 1024


class SpeechServer:
    def __init__(
        self, settings: Settings, model_factory: Callable[[], TTSModel] | None = None
    ) -> None:
        self.settings = settings
        self._factory = model_factory or (lambda: TTSFactory.create(settings))
        self._sem = asyncio.Semaphore(settings.max_concurrency)
        self.model: TTSModel | None = None
        self.status, self.error = "loading", None
        self.in_flight = self.waiting = 0

        self.app = FastAPI(
            title="paasiv TTS sidecar", lifespan=self._lifespan, openapi_url=None
        )
        self.app.add_exception_handler(RequestValidationError, self._bad_body)
        self.app.get("/health")(self.health)
        self.app.get("/v1/voices")(self.voices)
        self.app.post("/v1/audio/speech")(self.speech)

    def run(self) -> None:
        uvicorn.run(
            self.app,
            host="0.0.0.0",
            port=8000,
            workers=1,
            timeout_graceful_shutdown=self.settings.drain_seconds,
        )

    @asynccontextmanager
    async def _lifespan(self, _: FastAPI):
        task = asyncio.create_task(self._load())
        yield
        task.cancel()

    async def _load(self) -> None:
        try:
            try:
                import torch
            except ImportError:
                pass
            else:
                torch.set_num_threads(self.settings.threads)
                log.info("torch threads: %d", torch.get_num_threads())
            model = await asyncio.to_thread(self._factory)
            await asyncio.to_thread(model.synthesize, "Warming up the speech engine.")
            self.model, self.status = model, "ready"
            log.info("ready: %s", model.name)
        except Exception as exc:
            log.exception("model load or warmup failed")
            self.status, self.error = "failed", f"{type(exc).__name__}: {exc}"

    def _limit(self, model: TTSModel) -> int:
        return self.settings.max_chars or model.max_chars_per_request

    async def _bad_body(self, _: Request, exc: RequestValidationError) -> JSONResponse:
        first = exc.errors()[0]
        param = ".".join(str(p) for p in first["loc"] if p != "body") or None
        return error(400, f"invalid request: {first['msg']}", param=param)

    async def health(self) -> JSONResponse:
        model = self.model
        return JSONResponse(
            {
                "status": self.status,
                "engine": model and model.engine,
                "model": model and model.name,
                "in_flight": self.in_flight,
                "queue_depth": self.waiting,
                "threads": self.settings.threads,
                "max_concurrency": self.settings.max_concurrency,
                "queue_size": self.settings.queue_size,
                "peak_rss_mb": _peak_rss_mb(),
                "max_chars_per_request": model and self._limit(model),
                "sample_rate": model and model.sample_rate,
                "error": self.error,
            },
            status_code=200 if self.status == "ready" else 503,
        )

    async def voices(self) -> JSONResponse:
        model = self.model
        if model is None:
            return error(503, f"model is {self.status}", code=ErrorCode.NOT_READY)
        return JSONResponse(
            [
                {"name": v, "fingerprint": fingerprint(model, v)}
                for v in model.voices()
            ]
        )

    async def speech(self, body: SpeechRequest, request: Request) -> Response:
        model = self.model
        if model is None:
            return error(503, f"model is {self.status}", code=ErrorCode.NOT_READY)
        if body.model is not None and body.model not in (model.engine, model.name):
            return error(
                400,
                f"model {body.model!r} is not served here; use {model.name!r}",
                "model",
            )
        voice = body.voice or model.default_voice
        if voice not in model.voices():
            return error(
                400,
                f"unknown voice {voice!r}; available: {model.voices()}",
                "voice",
                ErrorCode.VOICE_NOT_FOUND,
            )
        if not body.input.strip():
            return error(400, "input is empty", "input")
        if len(body.input) > self._limit(model):
            return error(
                400,
                f"input is {len(body.input)} characters; the limit is {self._limit(model)}",
                "input",
                ErrorCode.INPUT_TOO_LONG,
            )
        if body.speed != 1.0 and not model.supports_speed:
            return error(400, f"{model.engine} does not support speed != 1.0", "speed")

        if (
            self.in_flight + self.waiting
            >= self.settings.max_concurrency + self.settings.queue_size
        ):
            return error(
                503,
                "all synthesis slots and the wait queue are full",
                code=ErrorCode.OVERLOADED,
            )
        self.waiting += 1
        try:
            await self._sem.acquire()
        finally:
            self.waiting -= 1
        self.in_flight += 1
        cancel = threading.Event()
        try:
            if await request.is_disconnected():
                return Response(status_code=CLIENT_CLOSED)
            task = asyncio.create_task(
                asyncio.to_thread(
                    synthesize_until_cancelled,
                    model,
                    body.input,
                    voice,
                    body.speed,
                    cancel,
                )
            )
            while not (await asyncio.wait({task}, timeout=DISCONNECT_POLL_SECONDS))[0]:
                if await request.is_disconnected():
                    cancel.set()
                    with contextlib.suppress(_Cancelled):
                        await task
                    return Response(status_code=CLIENT_CLOSED)
            audio = task.result()
        except Exception as exc:
            log.exception("synthesis failed")
            return error(500, f"synthesis failed: {type(exc).__name__}: {exc}")
        finally:
            cancel.set()
            self.in_flight -= 1
            self._sem.release()

        buf = io.BytesIO()
        sf.write(
            buf,
            np.clip(audio, -1.0, 1.0),
            model.sample_rate,
            format="WAV",
            subtype="PCM_16",
        )
        return Response(buf.getvalue(), media_type="audio/wav")

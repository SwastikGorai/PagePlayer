# paasiv TTS sidecar

One Python image, one engine per process. The engine is selected with
`TTS_PROVIDER=kokoro` (default) or `TTS_PROVIDER=chatterbox`. Model weights
live in a mounted Hugging Face cache volume, never in the image. Kokoro's
weights and voices are fetched up front by `paasiv-fetch`, so the server itself
runs with `HF_HUB_OFFLINE=1`; Chatterbox still downloads on its first start. The Go core talks to this sidecar over HTTP.

## Pinned dependencies

| Dependency | Version |
| --- | --- |
| Python | 3.12 |
| torch | 2.6.0+cpu (PyTorch CPU index) |
| kokoro | 0.9.4 |
| chatterbox-tts | git rev `5de7a54aa4e5e2baadb0182dde554908b48b85c2` |
| uv | 0.9.15 |

`uv.lock` is the source of truth; `uv sync` and `docker build` both run with
`--frozen` so the environment always matches the lock.

## Local development

```bash
uv sync --frozen

# kokoro (small, CPU-friendly); fetch weights and voices once first
uv run paasiv-fetch
OMP_NUM_THREADS=4 TTS_PROVIDER=kokoro uv run python main.py

# chatterbox (larger, voice cloning)
OMP_NUM_THREADS=4 TTS_PROVIDER=chatterbox uv run python main.py
```

Both write `output.wav` next to the script.

## Docker

```bash
docker build -t paasiv-sidecar .
docker run --rm -v paasiv-hf:/data/hf paasiv-sidecar .venv/bin/paasiv-fetch
docker run --rm -p 8000:8000 -v paasiv-hf:/data/hf -e TTS_PROVIDER=kokoro -e OMP_NUM_THREADS=4 -e HF_HUB_OFFLINE=1 paasiv-sidecar
```

`HF_HOME` points at `/data/hf`, declared as a `VOLUME`, so engine weights
download once into the volume and are reused across container runs. In
Compose, the one-shot `tts-fetch` service runs `paasiv-fetch` and `tts` starts
only after it exits 0. `paasiv-fetch` reads only `TTS_PROVIDER` and
`KOKORO_VOICES`, downloads `config.json`, `kokoro-v1_0.pth` and
`voices/<v>.pt` for each listed voice, and makes no network call when all of
them are already cached. The spaCy model misaki needs (`en_core_web_sm`) is a
locked dependency, so nothing is installed at runtime.

## Server

`paasiv` (the image `CMD`) runs an OpenAI-compatible speech
server with exactly one uvicorn worker on port 8000. `main.py` remains a
one-shot synthesis demo.

```bash
uv run paasiv-fetch
OMP_NUM_THREADS=4 TTS_PROVIDER=kokoro uv run paasiv
curl -s localhost:8000/health
curl -s localhost:8000/v1/audio/speech -H 'content-type: application/json' \
  -d '{"input": "Hello there.", "voice": "af_heart"}' -o hello.wav
```

| Endpoint | Behaviour |
| --- | --- |
| `GET /health` | `200` only after the model is loaded **and** one warmup synthesis finished; `503` while `loading` or `failed`. Body: `status, engine, model, in_flight, queue_depth, threads, max_chars_per_request, sample_rate, error`. |
| `GET /v1/voices` | `[{name, fingerprint}]`, listing only allowlisted voices whose file is cached. The fingerprint is sha256 over `engine:model:weights_commit:voice_digest`: the Hugging Face commit of the weights, and the sha256 of the voice file (Kokoro) or `default` (Chatterbox). New weights or voice files change it. Speed is not part of it. |
| `POST /v1/audio/speech` | Body subset: `input` (required), `model`, `voice`, `response_format` (`wav` only), `speed` (0.25–4.0). Any other field is a `400`. Returns 16-bit PCM WAV, mono, at the engine's rate (24 kHz). |

Errors use OpenAI's shape `{"error": {message, type, param, code}}`: unknown
voice, empty input, input over the limit (the message names the limit), an
unsupported field or value, or `speed != 1.0` on Chatterbox are all `400`.
When every slot and the wait queue are full, or the model is not ready, the
answer is `503` with `Retry-After: 5`.

Environment:

| Variable | Default | Meaning |
| --- | --- | --- |
| `OMP_NUM_THREADS` | **required** | torch threads; startup fails if unset. Keep replicas × threads ≤ physical cores. |
| `TTS_PROVIDER` | `kokoro` | `kokoro` or `chatterbox` |
| `TTS_MAX_CONCURRENCY` | `1` | syntheses running at once in this process |
| `TTS_QUEUE_SIZE` | `2` | requests allowed to wait; a small safety buffer, since the Go pool is the real concurrency authority |
| `TTS_MAX_CHARS` | engine default (Kokoro 1000, Chatterbox 300) | per-request input limit |
| `KOKORO_VOICES` | `af_heart,af_bella,am_michael,bf_emma,bm_george` | allowlist; empty means unset. The first cached voice is the default. English prefixes `a`/`b` only. With no cached voice, `/health` reports `failed` with `no cached voices; run paasiv-fetch`. |

Behaviour notes:

- Synthesis runs in a worker thread, so `/health` answers during a long request.
- A client disconnect is checked every 0.25 s; Kokoro stops at its next pipeline
  chunk (per newline or phoneme-length split, not strictly per sentence).
  Chatterbox's `generate()` cannot be interrupted, so it runs to completion.
- Voice and speed are per request. Kokoro keeps one G2P pipeline per language
  code over one shared model. Chatterbox serves only its built-in `default`
  voice and rejects `speed != 1.0`.
- SIGTERM (uvicorn's graceful shutdown) stops accepting connections and waits
  up to 110 s for in-flight syntheses before exiting; keep the container's
  `stop_grace_period` above that (compose uses 120 s).

Tests use a fake engine (`tests/conftest.py`) and need no model download:

```bash
uv run pytest -q
```

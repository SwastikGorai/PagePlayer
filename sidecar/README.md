# paasiv TTS sidecar

One engine per process, selected with `TTS_PROVIDER=kokoro` (default),
`TTS_PROVIDER=kokoro-onnx` or `TTS_PROVIDER=chatterbox`. The Dockerfile has two
targets: `onnx` (default; kokoro-onnx only, no torch, about 1/4 of the peak RAM)
and `torch` (kokoro, chatterbox, and the ONNX exporter). The `onnx` image bakes
in the exported `front.onnx`, `decoder.onnx` and voices at `/opt/kokoro-onnx`;
the voice list is the `KOKORO_VOICES` build arg (default list when empty), and
runtime `KOKORO_VOICES` may only narrow it. Start it with `.venv/bin/paasiv`;
no fetch step. Outside Docker, `paasiv-export` (torch extra) writes the files
to `$HF_HOME/kokoro-onnx`, or `KOKORO_ONNX_DIR`. Model weights
live in a mounted Hugging Face cache volume, never in the image. Kokoro's
weights and voices are fetched up front by `paasiv-fetch`, so the server itself
runs with `HF_HUB_OFFLINE=1`; Chatterbox still downloads on its first start. The Go core talks to this sidecar over HTTP.

## Quick start

From a clean machine with Docker, at the repository root:

```bash
cp .env.example .env          # set POSTGRES_PASSWORD
docker compose up -d tts      # builds the image (downloads and exports Kokoro), then serves
docker compose exec tts python -c "import urllib.request as u; print(u.urlopen('http://localhost:8000/health').read().decode())"
```

The sidecar is not published on a host port in Compose; the Go service reaches
it at `http://tts:8000`. For Chatterbox, start it with
`docker compose --profile chatterbox up -d chatterbox` and add
`http://chatterbox:8000|chatterbox|1` to `TTS_ENDPOINTS`.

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
uv sync --frozen --extra torch --extra onnx

# kokoro (small, CPU-friendly); fetch weights and voices once first
uv run paasiv-fetch
OMP_NUM_THREADS=4 TTS_PROVIDER=kokoro uv run python main.py

# chatterbox (larger, voice cloning)
OMP_NUM_THREADS=4 TTS_PROVIDER=chatterbox uv run python main.py
```

Both write `output.wav` next to the script.

## Docker

```bash
docker build -t paasiv-sidecar-onnx .                 # kokoro-onnx, model baked in
docker build --target torch -t paasiv-sidecar .       # torch engines
docker run --rm -v paasiv-hf:/data/hf paasiv-sidecar .venv/bin/paasiv-fetch
docker run --rm -p 8000:8000 -v paasiv-hf:/data/hf -e TTS_PROVIDER=kokoro -e OMP_NUM_THREADS=4 -e HF_HUB_OFFLINE=1 paasiv-sidecar
```

`HF_HOME` points at `/data/hf`, declared as a `VOLUME`, so engine weights
download once into the volume and are reused across container runs. In
Compose, `tts` runs the `onnx` image with the model baked in, so it needs no
fetch step; the volume is for the `torch` image. `paasiv-fetch` reads only `TTS_PROVIDER` and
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
| `GET /health` | `200` only after the model is loaded **and** one warmup synthesis finished; `503` while `loading` or `failed`. Body: `status, engine, model, in_flight, queue_depth, threads, max_concurrency, queue_size, peak_rss_mb, max_chars_per_request, sample_rate, error`. |
| `GET /v1/voices` | `[{name, fingerprint}]`, listing only allowlisted voices whose file is cached. The fingerprint is sha256 over `engine:model:weights_commit:voice_digest`: the Hugging Face commit of the weights, and the sha256 of the voice file (Kokoro) or `default` (Chatterbox). New weights or voice files change it. Speed is not part of it. |
| `POST /v1/audio/speech` | Body subset: `input` (required), `model`, `voice`, `response_format` (`wav` only), `speed` (0.25–4.0). Any other field is a `400`. Returns 16-bit PCM WAV, mono, at the engine's rate (24 kHz). |

Errors use OpenAI's shape `{"error": {message, type, param, code}}`: unknown
voice, empty input, input over the limit (the message names the limit), an
unsupported field or value, or `speed != 1.0` on Chatterbox are all `400`.
When every slot and the wait queue are full, or the model is not ready, the
answer is `503` with `Retry-After: 5`.

| Status | `code` | When |
| --- | --- | --- |
| `400` | `voice_not_found` | the voice is not in `/v1/voices` |
| `400` | `input_too_long` | `input` is over `max_chars_per_request` |
| `400` | `null` | any other bad request; `param` names the field |
| `503` | `not_ready` | the model is still loading, or failed to load |
| `503` | `overloaded` | every slot and the wait queue are full |
| `500` | `null` | synthesis raised; the message carries the exception |
| `499` | (no body) | the client disconnected first |

Environment:

| Variable | Default | Meaning |
| --- | --- | --- |
| `OMP_NUM_THREADS` | **required** | torch threads; startup fails if unset. Keep replicas × threads ≤ physical cores. |
| `TTS_PROVIDER` | `kokoro` | `kokoro` or `chatterbox` |
| `TTS_MAX_CONCURRENCY` | `1` | syntheses running at once in this process |
| `TTS_QUEUE_SIZE` | `2` | requests allowed to wait; a small safety buffer, since the Go pool is the real concurrency authority |
| `TTS_MAX_CHARS` | engine default (Kokoro 1000, Chatterbox 300) | per-request input limit |
| `TTS_DRAIN_SECONDS` | `110` | how long SIGTERM waits for in-flight syntheses. Keep the container's `stop_grace_period` about 10 s above it. |
| `KOKORO_VOICES` | `af_heart,af_bella,am_michael,bf_emma,bm_george` | allowlist; empty means unset. The first cached voice is the default. English prefixes `a`/`b` only. With no cached voice, `/health` reports `failed` with `no cached voices; run paasiv-fetch`. |

Behaviour notes:

- Synthesis runs in a worker thread, so `/health` answers during a long request.
- A client disconnect is checked every 0.25 s; Kokoro stops at its next pipeline
  chunk (per newline or phoneme-length split, not strictly per sentence).
  Chatterbox's `generate()` cannot be interrupted, so it runs to completion.
  A request whose client left while it was still waiting for a slot is never
  synthesized.
- Voice and speed are per request. Kokoro keeps one G2P pipeline per language
  code over one shared model. Chatterbox serves only its built-in `default`
  voice and rejects `speed != 1.0`.
- SIGTERM (uvicorn's graceful shutdown) stops accepting connections and waits
  up to `TTS_DRAIN_SECONDS` for in-flight syntheses before exiting (compose
  uses 110 s with a 120 s `stop_grace_period`).

## Benchmark

`podcastd benchmark` measures a running sidecar: real-time factor (synthesis
time divided by audio time), time to the first segment, peak memory and the
playback mode that speed supports. `--cores` is the number of cores on the
sidecar's machine.

```bash
docker compose run --rm app benchmark --endpoint http://tts:8000 --cores 4
```

Sample output (Kokoro, 4 threads, `--repeat 1`, on a Windows development machine under
Docker Desktop with other work running, so read it for the format, not the numbers):

```
engine  model       rtf    first_segment_s  wall_s  peak_rss_mb  max_concurrency  queue_size  threads  articles_per_hour_per_slot  articles_per_hour_per_core  recommended mode
kokoro  kokoro-82m  0.735  2.440            387.81  5102         1                2           4        9                           2                           background
two concurrent requests: wall 22.173 s and 41.816 s, 1.59 audio-seconds per wall-second (max_concurrency 1)
note: the two-request run is only meaningful with the sidecar concurrency raised to 2
```

The bar for progressive playback is a first segment within 3 s and RTF below 0.7 with
one job; above that the recommended mode is `background`.

## Troubleshooting

| Symptom | Cause and fix |
| --- | --- |
| `503 not_ready` for more than a few minutes | Read `error` in `/health`. `loading` is normal for up to a minute (Kokoro) or several (Chatterbox, which downloads on first start). |
| `/health` says `failed: no cached voices; run paasiv-fetch` | `torch` image: the weights volume is empty; run `paasiv-fetch` once with network access. |
| `/health` says `failed: no exported voices` | `onnx` image: no `KOKORO_VOICES` voice was baked in; rebuild with the voice in the `KOKORO_VOICES` build arg. |
| Start hangs or fails with a Hugging Face connection error | `HF_HUB_OFFLINE=1` is missing and the machine is offline, or a voice in `KOKORO_VOICES` was never fetched. Run `paasiv-fetch` again after changing the list (`torch` image), or rebuild (`onnx` image). |
| `503 overloaded` | More requests arrived than `TTS_MAX_CONCURRENCY` + `TTS_QUEUE_SIZE`. Lower the concurrency number in `TTS_ENDPOINTS` to match the sidecar, or wait `Retry-After` seconds. |
| Startup exits with `OMP_NUM_THREADS must be set` | Set it (Compose uses `TTS_THREADS`). |
| Synthesis is slower than the benchmark said | Replicas x threads is above the physical core count, or another process is using the cores. |
| The container is killed on stop | `stop_grace_period` is below `TTS_DRAIN_SECONDS`. |

Tests use a fake engine (`tests/conftest.py`) and need no model download:

```bash
uv run pytest -q
```

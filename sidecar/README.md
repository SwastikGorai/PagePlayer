# paasiv TTS sidecar

One Python image, one engine per process. The engine is selected with
`TTS_PROVIDER=kokoro` or `TTS_PROVIDER=chatterbox`; model weights are pulled
from the Hugging Face Hub on first run into a mounted volume, never baked into
the image. The Go core talks to this sidecar over HTTP.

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

# kokoro (small, CPU-friendly)
TTS_PROVIDER=kokoro uv run python main.py

# chatterbox (larger, voice cloning)
TTS_PROVIDER=chatterbox uv run python main.py
```

Both write `output.wav` next to the script.

## Docker

```bash
docker build -t paasiv-sidecar .
docker run --rm -v paasiv-hf:/data/hf -e TTS_PROVIDER=kokoro paasiv-sidecar
```

`HF_HOME` points at `/data/hf`, declared as a `VOLUME`, so engine weights
download once into the volume and are reused across container runs.

## Server

The OpenAI-compatible HTTP server arrives in P1.1; `main.py` is currently a
one-shot synthesis demo and the image `CMD` runs it as a placeholder.

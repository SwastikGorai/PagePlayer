# TTS sidecar: one Python image, engine selected per process via TTS_PROVIDER.
# Base images are pinned by digest (resolved 2026-11-03) so a rebuild is reproducible.
FROM python:3.12-slim@sha256:b18b261e1b4974b4f321451ad5251ded85abb22c2b8b262da527dda1d031ab30

# git is required at build time: uv.lock has git-sourced dependencies
# (chatterbox-tts, resemble-perth) that uv clones during `uv sync`.
RUN apt-get update \
    && apt-get install -y --no-install-recommends git \
    && rm -rf /var/lib/apt/lists/*

# uv, pinned to the same version that generated uv.lock.
COPY --from=ghcr.io/astral-sh/uv:0.9.15@sha256:4c1ad814fe658851f50ff95ecd6948673fffddb0d7994bdb019dcb58227abd52 /uv /usr/local/bin/uv

WORKDIR /app

# Dependency layers first: Docker cache keeps installed wheels across code-only changes.
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project

# Project source, README (declared in pyproject metadata, required by hatchling
# when uv sync builds the project), and the demo entrypoint.
COPY README.md .
COPY paasiv ./paasiv
COPY main.py .
RUN uv sync --frozen --no-dev

# Model weights are fetched from the HF Hub on first run into a mounted volume,
# never baked into the image.
ENV HF_HOME=/data/hf
VOLUME ["/data/hf"]

# OpenAI-compatible speech server, one uvicorn worker.
# OMP_NUM_THREADS is required by the server; 4 is only a default, and compose
# should set it so replicas x threads <= physical cores.
ENV OMP_NUM_THREADS=4 \
    PYTHONUNBUFFERED=1
EXPOSE 8000
STOPSIGNAL SIGTERM
CMD [".venv/bin/paasiv"]

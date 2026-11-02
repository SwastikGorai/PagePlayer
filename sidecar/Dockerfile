# TTS sidecar: one Python image, engine selected per process via TTS_PROVIDER.
# TODO(P0.3): pin the base image by digest once the build is verified with Docker running.
FROM python:3.12-slim

# git is required at build time: uv.lock has git-sourced dependencies
# (chatterbox-tts, resemble-perth) that uv clones during `uv sync`.
RUN apt-get update \
    && apt-get install -y --no-install-recommends git \
    && rm -rf /var/lib/apt/lists/*

# uv, pinned to the same version that generated uv.lock.
COPY --from=ghcr.io/astral-sh/uv:0.9.15 /uv /usr/local/bin/uv

WORKDIR /app

# Dependency layers first: Docker cache keeps installed wheels across code-only changes.
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project

# Project source, README (declared in pyproject metadata, required by hatchling
# when uv sync builds the project), and the demo entrypoint.
COPY README.md .
COPY src ./src
COPY main.py .
RUN uv sync --frozen --no-dev

# Model weights are fetched from the HF Hub on first run into a mounted volume,
# never baked into the image.
ENV HF_HOME=/data/hf
VOLUME ["/data/hf"]

# Placeholder entrypoint: runs the one-shot demo synthesis.
# The real OpenAI-compatible server arrives in P1.1.
CMD [".venv/bin/python", "main.py"]

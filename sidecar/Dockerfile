FROM python:3.12-slim@sha256:b18b261e1b4974b4f321451ad5251ded85abb22c2b8b262da527dda1d031ab30 AS base

RUN apt-get update \
    && apt-get install -y --no-install-recommends git \
    && rm -rf /var/lib/apt/lists/*

COPY --from=ghcr.io/astral-sh/uv:0.9.15@sha256:4c1ad814fe658851f50ff95ecd6948673fffddb0d7994bdb019dcb58227abd52 /uv /usr/local/bin/uv

WORKDIR /app

COPY pyproject.toml uv.lock ./
ENV HF_HOME=/data/hf
ENV PYTHONUNBUFFERED=1
EXPOSE 8000
STOPSIGNAL SIGTERM
CMD [".venv/bin/paasiv"]

FROM base AS torch
RUN uv sync --frozen --no-dev --no-install-project --extra torch
COPY README.md .
COPY paasiv ./paasiv
COPY main.py .
RUN uv sync --frozen --no-dev --extra torch

FROM torch AS export
ARG KOKORO_VOICES=
RUN KOKORO_VOICES="$KOKORO_VOICES" .venv/bin/paasiv-export /opt/kokoro-onnx

FROM base AS onnx
RUN uv sync --frozen --no-dev --no-install-project --extra onnx
COPY README.md .
COPY paasiv ./paasiv
COPY main.py .
RUN uv sync --frozen --no-dev --extra onnx
COPY --from=export /opt/kokoro-onnx /opt/kokoro-onnx
ENV TTS_PROVIDER=kokoro-onnx
ENV KOKORO_ONNX_DIR=/opt/kokoro-onnx

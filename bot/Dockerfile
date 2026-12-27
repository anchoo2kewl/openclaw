# syntax=docker/dockerfile:1.6

# openclaw — Go binary + Claude Code CLI in one container.

# ---- Stage 1: build the static Go binary ---------------------------------
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build

WORKDIR /src

# Cache-friendly: fetch modules first, then copy sources.
COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./

ARG TARGETARCH
ENV GOARCH=$TARGETARCH CGO_ENABLED=0 GOFLAGS="-trimpath"
RUN go build -ldflags="-s -w" -o /openclaw .

# ---- Stage 2: runtime (Node for claude CLI + our binary) -----------------
FROM node:24-trixie-slim

ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates git curl ripgrep jq tini \
    && rm -rf /var/lib/apt/lists/* \
    && npm install -g npm@12.2.3 && npm install -g --allow-scripts=@anthropic-ai/claude-code @anthropic-ai/claude-code@2.1.358 \
    && claude --version

# GitHub CLI for PR creation from /pr command.
RUN curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg \
        -o /usr/share/keyrings/githubcli-archive-keyring.gpg \
    && echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" \
        > /etc/apt/sources.list.d/github-cli.list \
    && apt-get update \
    && apt-get install -y --no-install-recommends gh \
    && rm -rf /var/lib/apt/lists/* \
    && gh --version

# Non-root user so Claude Code's sandbox checks are happier.
RUN useradd --create-home --shell /bin/bash --uid 10001 claw

COPY --from=build /openclaw /usr/local/bin/openclaw

RUN mkdir -p /workspace /home/claw/.claude \
    && chown -R claw:claw /workspace /home/claw

# The native CLI does not require the npm installer at runtime.
RUN rm /usr/local/bin/npm /usr/local/bin/npx \
    && rm -r /usr/local/lib/node_modules/npm \
    && claude --version

USER claw
ENV HOME=/home/claw
WORKDIR /workspace

VOLUME ["/workspace", "/home/claw/.claude"]

EXPOSE 8080

ENTRYPOINT ["/usr/bin/tini", "--"]
CMD ["/usr/local/bin/openclaw"]

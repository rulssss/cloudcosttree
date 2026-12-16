# CloudCostTree MCP server in a container, built from this repository's
# source (the open-source core in cli/). For MCP directories and for MCP
# clients that run servers in containers.
#
#   docker build -t cloudcosttree-mcp .
#   docker run -i --rm -v "$PWD:/workspace" cloudcosttree-mcp
#
# Mount the infrastructure you want priced at /workspace (writable: a .tf
# directory needs terraform init to write .terraform/); tool paths are
# relative to it. The image is the open-source build: every MCP tool works
# from your own files, with the price catalog in data/prices.json.

FROM golang:1.26-bookworm AS build
ARG CLOUDCOSTTREE_VERSION=dev
WORKDIR /src
COPY cli/ cli/
RUN cd cli && CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X github.com/rulssss/cloudcosttree/cli/internal/buildinfo.Version=${CLOUDCOSTTREE_VERSION}" \
      -o /out/cloudcosttree ./cmd/cloudcosttree

FROM debian:bookworm-slim

# Pricing a .tf directory runs `terraform plan`, so the image carries
# Terraform too (same default version as the GitHub Action), verified
# against HashiCorp's SHA256SUMS. For OpenTofu, build FROM this image, add
# the tofu binary, and set CLOUDCOSTTREE_TF_BINARY=tofu (see the README's
# OpenTofu section).
ARG TERRAFORM_VERSION=1.9.8

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl unzip \
 && rm -rf /var/lib/apt/lists/*

RUN set -eu; \
    arch="$(dpkg --print-architecture)"; \
    zip="terraform_${TERRAFORM_VERSION}_linux_${arch}.zip"; \
    base="https://releases.hashicorp.com/terraform/${TERRAFORM_VERSION}"; \
    mkdir /tmp/tf && cd /tmp/tf; \
    curl -fsSLO "${base}/${zip}"; \
    curl -fsSLO "${base}/terraform_${TERRAFORM_VERSION}_SHA256SUMS"; \
    grep " ${zip}\$" "terraform_${TERRAFORM_VERSION}_SHA256SUMS" | sha256sum -c -; \
    unzip -q "$zip" terraform -d /usr/local/bin; \
    cd / && rm -rf /tmp/tf

COPY --from=build /out/cloudcosttree /usr/local/bin/cloudcosttree
COPY data/prices.json /opt/cloudcosttree/prices.json

# Unprivileged user. It owns the price catalog so the server's automatic
# refresh (when the catalog is more than 15 days old) can update it in place.
RUN useradd --create-home --uid 10001 cloudcosttree \
 && chown -R cloudcosttree /opt/cloudcosttree
USER cloudcosttree
WORKDIR /workspace

ENTRYPOINT ["cloudcosttree", "mcp", "-prices", "/opt/cloudcosttree/prices.json"]

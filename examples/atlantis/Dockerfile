# The Atlantis image with CloudCostTree added. The binary and the price
# catalog come from a CloudCostTree release, checked against its
# checksums.txt.
#
#   docker build --build-arg CLOUDCOSTTREE_VERSION=v0.2.45 -t atlantis-cct .
#
# Not built in CloudCostTree's own tests (they run Atlantis from its release
# binary); the steps are the ones those tests ran.
FROM ghcr.io/runatlantis/atlantis:v0.50.0

ARG CLOUDCOSTTREE_VERSION
ARG TARGETARCH=amd64

# The price catalog goes where the atlantis user can write
# (~/.cloudcosttree/prices.json is one of the places CloudCostTree looks),
# so it can refresh it itself when it is more than 15 days old.
USER root
RUN set -eu; \
    test -n "${CLOUDCOSTTREE_VERSION}" || { echo "set --build-arg CLOUDCOSTTREE_VERSION=vX.Y.Z"; exit 1; }; \
    base="https://github.com/rulssss/cloudcosttree/releases/download/${CLOUDCOSTTREE_VERSION}"; \
    bin="cloudcosttree-linux-${TARGETARCH}"; \
    cd /tmp; \
    curl -fsSLO "${base}/${bin}"; \
    curl -fsSLO "${base}/prices.json"; \
    curl -fsSLO "${base}/checksums.txt"; \
    grep -E " (${bin}|prices\.json)\$" checksums.txt | sha256sum -c -; \
    install -m 0755 "${bin}" /usr/local/bin/cloudcosttree; \
    install -d -o atlantis -g atlantis /home/atlantis/.cloudcosttree; \
    install -m 0644 -o atlantis -g atlantis prices.json /home/atlantis/.cloudcosttree/prices.json; \
    rm -f "${bin}" prices.json checksums.txt
USER atlantis

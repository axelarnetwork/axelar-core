# syntax=docker/dockerfile:experimental

FROM alpine:3.18 as build

ARG GO_VERSION=1.26.10
ARG ARCH=x86_64
ARG WASM=true
ARG IBC_WASM_HOOKS=false

# Install necessary packages
RUN apk add --no-cache --update \
    curl \
    git \
    make \
    tar \
    build-base \
    ca-certificates \
    linux-headers

# Download and install Go
RUN curl -fsSL https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz -o golang.tar.gz \
    && tar -C /usr/local -xzf golang.tar.gz \
    && rm golang.tar.gz

# Set Go paths
ENV GOROOT=/usr/local/go
ENV GOPATH=/go
ENV PATH=$GOPATH/bin:$GOROOT/bin:$PATH

WORKDIR axelar

COPY ./go.mod .
COPY ./go.sum .
# wasmd, wasmvm, cometbft and cosmos-sdk are replaced by private security fix modules that the image cannot fetch:
# they are staged into .modcache/ before the build (make stage-private-modules)
COPY .modcache/ /modcache/
ENV GOPRIVATE=github.com/axelarnetwork/wasmd-private,github.com/axelarnetwork/wasmvm-private,github.com/axelarnetwork/cometbft-private,github.com/axelarnetwork/cosmos-sdk-private
ENV GOPROXY=file:///modcache,https://proxy.golang.org,direct
ENV GONOPROXY=none
RUN go mod download

# Use a compatible libwasmvm
# Alpine Linux requires static linking against muslc: https://github.com/CosmWasm/wasmd/blob/v0.34.1/INTEGRATION.md#prerequisites
# The hotfix wasmvm has no public release asset: take the static library from the private module
# and check it against the checksums published with the hotfix (wasmvm v2.3.7-rc.4)
RUN if [[ "${WASM}" == "true" ]]; then \
    apk add --no-cache xz && \
    unxz -c "$(go list -mod=readonly -m -f '{{.Dir}}' github.com/CosmWasm/wasmvm/v2)/internal/api/libwasmvm_muslc.${ARCH}.a.xz" \
        > /lib/libwasmvm_muslc.${ARCH}.a && \
    if [[ "${ARCH}" == "aarch64" ]]; then \
        WASMVM_SHA256=96d9f70308186f19edcc7833e36973f5c291c973e0d18514cd21e2364bec73b0; \
    else \
        WASMVM_SHA256=31534059d50f28a6b8514193478dbae4a8b9c47fbaefae262c825e0aec015932; \
    fi && \
    echo "${WASMVM_SHA256}  /lib/libwasmvm_muslc.${ARCH}.a" | sha256sum -c; \
    fi

COPY . .

RUN make ARCH="${ARCH}" MUSLC="${WASM}" WASM="${WASM}" IBC_WASM_HOOKS="${IBC_WASM_HOOKS}" build

FROM alpine:3.18

ARG USER_ID=1000
ARG GROUP_ID=1001
RUN apk add --no-cache jq bash
COPY --from=build /axelar/bin/* /usr/local/bin/
RUN addgroup -S -g ${GROUP_ID} axelard && adduser -S -u ${USER_ID} axelard -G axelard
USER axelard
COPY ./entrypoint.sh /entrypoint.sh

# The home directory of axelar-core where configuration/genesis/data are stored
ENV HOME_DIR /home/axelard
# Host name for tss daemon (only necessary for validator nodes)
ENV TOFND_HOST ""
# The keyring backend type https://docs.cosmos.network/master/run-node/keyring.html
ENV AXELARD_KEYRING_BACKEND file
# The chain ID
ENV AXELARD_CHAIN_ID axelar-testnet-lisbon-3
# The file with the peer list to connect to the network
ENV PEERS_FILE ""
# Path of an existing configuration file to use (optional)
ENV CONFIG_PATH ""
# A script that runs before launching the container's process (optional)
ENV PRESTART_SCRIPT ""
# The Axelar node's moniker
ENV NODE_MONIKER ""

# Create these folders so that when they are mounted the permissions flow down
RUN mkdir /home/axelard/.axelar && chown axelard /home/axelard/.axelar
RUN mkdir /home/axelard/shared && chown axelard /home/axelard/shared
RUN mkdir /home/axelard/genesis && chown axelard /home/axelard/genesis
RUN mkdir /home/axelard/scripts && chown axelard /home/axelard/scripts
RUN mkdir /home/axelard/conf && chown axelard /home/axelard/conf

ENTRYPOINT ["/entrypoint.sh"]

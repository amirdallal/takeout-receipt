# Builds docs/demo.gif from synthetic data. From the repository root:
#
#   docker build -f docs/demo/Dockerfile --output docs .
#
# Stage 1 builds the command and writes the synthetic export (docs/demo/makedemo). Stage 2
# records it with VHS and turns it into one GIF. Stage 3 holds only the GIF, which --output
# copies to docs/demo.gif.

FROM golang:1.27.4-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /bin/takeout-receipt ./cmd/takeout-receipt \
 && go run ./docs/demo/makedemo -out /demo

FROM ghcr.io/charmbracelet/vhs:v0.10.0 AS record
COPY --from=build /bin/takeout-receipt /usr/local/bin/takeout-receipt
COPY --from=build /demo /demo
COPY docs/demo/demo.tape docs/demo/record.sh /src/
RUN sh /src/record.sh

FROM scratch
COPY --from=record /out/demo.gif /demo.gif

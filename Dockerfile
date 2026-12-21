FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS costruzione
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY internal internal
COPY web web
COPY cmd/centralina cmd/centralina
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o /centralina ./cmd/centralina \
 && mkdir /dati

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=costruzione /centralina /centralina
COPY LICENSE THIRD_PARTY_NOTICES.txt /licenze/
COPY --from=costruzione --chown=nonroot:nonroot /dati /dati
VOLUME /dati
ENTRYPOINT ["/centralina"]

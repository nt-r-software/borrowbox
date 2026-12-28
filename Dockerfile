FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/borrowbox ./cmd/borrowbox \
 && mkdir /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/borrowbox /borrowbox
# A new volume inherits this ownership, so the unprivileged user can write to it.
COPY --from=build --chown=nonroot:nonroot /out/data /data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/borrowbox", "-addr", "0.0.0.0:8080", "-db", "/data/borrowbox.db"]

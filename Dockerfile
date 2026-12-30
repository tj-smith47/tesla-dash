FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags=-s -o /tesla-dash . && mkdir /empty

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /tesla-dash /tesla-dash
# Empty and owned by the image's user, so a fresh volume mounted at either
# is writable without running as root.
COPY --from=build --chown=nonroot:nonroot /empty /tiles
COPY --from=build --chown=nonroot:nonroot /empty /state
EXPOSE 8080
ENTRYPOINT ["/tesla-dash"]

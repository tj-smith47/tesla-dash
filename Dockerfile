FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags=-s -o /tesla-dash .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /tesla-dash /tesla-dash
EXPOSE 8080
ENTRYPOINT ["/tesla-dash"]

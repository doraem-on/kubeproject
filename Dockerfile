FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/kubeproject ./cmd/kubeproject

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /out/kubeproject ./kubeproject
COPY web ./web
COPY config.example.yaml ./config.yaml
EXPOSE 8080
ENTRYPOINT ["./kubeproject"]
CMD ["--config", "config.yaml"]

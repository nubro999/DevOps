# --- 빌드 스테이지: Go 컴파일러가 들어간 풀 이미지
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/reverse-proxy .

# --- 런타임 스테이지: 거의 비어있는 base
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/reverse-proxy /reverse-proxy
EXPOSE 8080 9100
USER nonroot:nonroot
ENTRYPOINT ["/reverse-proxy"]
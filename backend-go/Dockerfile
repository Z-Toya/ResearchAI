FROM golang:1.24.10-bookworm AS build
WORKDIR /src
COPY contracts ./contracts
COPY backend-go ./backend-go
WORKDIR /src/backend-go
ARG GOPROXY=https://proxy.golang.org,direct
ENV CGO_ENABLED=0
RUN if [ -d vendor ]; then mode=vendor; else mode=readonly; fi && go build -mod=$mode -trimpath -o /out/server ./cmd/server && go build -mod=$mode -trimpath -o /out/migrate ./cmd/migrate
RUN mkdir -p /runtime-tmp && chmod 1777 /runtime-tmp

FROM scratch
COPY --from=build --chmod=1777 /runtime-tmp /tmp
ENV TMPDIR=/tmp
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/ /app/
COPY backend-go/config.yaml /app/config.yaml
COPY contracts/fixtures/recommendations /contracts/fixtures/recommendations
WORKDIR /app
USER 1000:1000
ENTRYPOINT ["/app/server"]

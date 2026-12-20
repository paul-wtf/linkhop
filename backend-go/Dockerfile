FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /linkhop .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /linkhop /linkhop
EXPOSE 8080
# distroless has no shell or curl, so the binary checks itself.
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD ["/linkhop", "healthcheck"]
ENTRYPOINT ["/linkhop"]
CMD ["serve"]

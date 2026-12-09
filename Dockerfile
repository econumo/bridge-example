FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bridge .

FROM gcr.io/distroless/static
COPY --from=build /bridge /bridge
EXPOSE 8192
USER nonroot:nonroot
ENTRYPOINT ["/bridge"]
